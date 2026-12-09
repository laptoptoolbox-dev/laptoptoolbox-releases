package main

// اختبارات بنود مراجعة أنيسة على 1.3.1: س١ (فصل المفاتيح)، س٥ (قائمة المضيفين)،
// الـanti-rollback، وس٦ (تدوير اللوج).

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testManifest(t *testing.T, ver string) *Manifest {
	t.Helper()
	now := time.Now().UTC()
	m := &Manifest{
		Version: ver,
		Notes:   "اختبار",
		URL:     "https://github.com/laptoptoolbox-dev/laptoptoolbox/releases/download/v" + ver + "/LaptopToolbox.exe",
		SHA256:  strings.Repeat("a", 64),
		Size:    1024,
		Issued:  now.Add(-time.Hour).Format(time.RFC3339),
		Expires: now.Add(48 * time.Hour).Format(time.RFC3339),
	}
	signM(m, useTestKey(t))
	return m
}

// س١: أمر موقّع بمفتاح التحديث مبيتنفّذش، وأمر موقّع بمفتاح الأوامر بيتنفّذ.
func TestCommandKeySeparateFromUpdateKey(t *testing.T) {
	resetChannelState(t)
	c := signedCmd(t, "ping", "", "", "", 0)
	c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useTestKey(t), []byte(c.canonical())))
	if err := verifyCommand(c, time.Now()); err == nil {
		t.Fatal("أمر موقّع بمفتاح التحديث اتعمل — المفاتيح مش منفصلة")
	}
	ok := signedCmd(t, "ping", "", "", "", 0)
	if err := verifyCommand(ok, time.Now()); err != nil {
		t.Fatalf("أمر موقّع بمفتاح الأوامر اترفض: %v", err)
	}
}

// س١: والعكس — مانيفست موقّع بمفتاح الأوامر بيترفض.
func TestManifestSignedWithCommandKeyRejected(t *testing.T) {
	withDataDir(t)
	m := testManifest(t, "1.3.9")
	m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(m.canonical())))
	if err := verifyManifest(m, time.Now(), "1.3.1"); err == nil {
		t.Fatal("مانيفست موقّع بمفتاح الأوامر اتقبل")
	}
}

// س٥: مضيفين التحديث قائمة ثابتة في الكود.
func TestManifestHostAllowlist(t *testing.T) {
	good := []string{
		"https://github.com/laptoptoolbox-dev/laptoptoolbox/releases/download/v1.3.2/a.exe",
		"https://raw.githubusercontent.com/x/y/main/m.json",
	}
	for _, u := range good {
		if err := manifestHostAllowed(u); err != nil {
			t.Errorf("مضيف مسموح اترفض %s: %v", u, err)
		}
	}
	bad := []string{
		"http://github.com/x/y",
		"https://evil.example/m.json",
		"https://github.com.evil.example/m.json",
		"https://raw.githubusercontent.com.evil.example/m.json",
		"https://198.51.100.7/m.json",
		"",
	}
	for _, u := range bad {
		if err := manifestHostAllowed(u); err == nil {
			t.Errorf("مضيف غير مسموح اتقبل %q", u)
		}
	}
}

// س٥: المانيفست نفسه برضه بيتحقق من مضيف ملف التحديث.
func TestVerifyManifestRefusesForeignHost(t *testing.T) {
	withDataDir(t)
	m := testManifest(t, "1.3.9")
	m.URL = "https://evil.example/a.exe"
	signM(m, useTestKey(t))
	if err := verifyManifest(m, time.Now(), "1.3.1"); err == nil {
		t.Fatal("مانيفست من مضيف غريب اتقبل")
	}
}

// anti-rollback: رقم أعلى إصدار بيتحفظ على الجهاز، والأقدم بيترفض حتى لو توقيعه صح.
func TestAntiRollbackRefusesOlderManifest(t *testing.T) {
	dir := withDataDir(t)
	if err := verifyManifest(testManifest(t, "1.3.5"), time.Now(), "1.3.1"); err != nil {
		t.Fatalf("مانيفست أحدث اترفض: %v", err)
	}
	// 1.3.3: الفحص نفسه مابيحركش الأرضية. الأرضية بتتحرك بعد تثبيت مؤكد فقط،
	// عشان مانيفست بإصدار عالي بالغلط ما يقفلش كل الإصدارات الأقل.
	if got := updateFloor(); got != "" {
		t.Fatalf("الفحص حرّك الأرضية لـ%q، والمفروض مايحركهاش", got)
	}
	// نحاكي تثبيتًا ناجحًا: الأرضية تتحرك هنا.
	setUpdateFloor("1.3.5")
	if got := updateFloor(); got != "1.3.5" {
		t.Fatalf("رقم أعلى إصدار محفوظ = %q، المفروض 1.3.5", got)
	}
	if fi, err := os.Stat(filepath.Join(dir, "update-floor.txt")); err != nil {
		t.Fatal("ملف أعلى إصدار مش موجود")
	} else {
		requirePrivateFile(t, fi, "ملف أعلى إصدار")
	}
	err := verifyManifest(testManifest(t, "1.3.2"), time.Now(), "1.3.0")
	if err == nil {
		t.Fatal("مانيفست أقدم من آخر إصدار اتقبل اشتغل — anti-rollback مش شغال")
	}
	if !strings.Contains(err.Error(), "أقدم") {
		t.Fatalf("الرسالة مش واضحة: %v", err)
	}
	// نفس الإصدار الأخير لسه مسموح (إعادة محاولة تثبيت فاشلة).
	if err := verifyManifest(testManifest(t, "1.3.5"), time.Now(), "1.3.1"); err != nil {
		t.Fatalf("إعادة محاولة نفس الإصدار اترفضت: %v", err)
	}
}

// س٦: اللوج بيدوّر عند ١ ميجا، وبنسيب نسخة واحدة بصلاحية 0600.
func TestLogRotationKeepsOneBackup(t *testing.T) {
	dir := withDataDir(t)
	p := filepath.Join(dir, "app.log")
	if err := os.WriteFile(p, []byte(strings.Repeat("x", (1<<20)+10)), 0o600); err != nil {
		t.Fatal(err)
	}
	logEv("cmd-reject", map[string]any{"why": "اختبار"})
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > 4096 {
		t.Errorf("اللوج مش اتدوّر: %d بايت", fi.Size())
	}
	bak := p + ".1"
	bi, err := os.Stat(bak)
	if err != nil {
		t.Fatal("مفيش نسخة احتياطية app.log.1 — سجل الرفض بيتمسح")
	}
	if bi.Size() < 1<<20 {
		t.Errorf("النسخة الاحتياطية ناقصة: %d", bi.Size())
	}
	requirePrivateFile(t, bi, "النسخة الاحتياطية")
}

// requirePrivateFile: على لينكس وماك الملف لازم يكون 0600. على ويندوز الصلاحيات بتتظبط
// بـACL مش ببتات يونكس (Mode().Perm بيرجع 666 دايمًا)، فالفحص بيتخطى هناك، والكود نفسه
// لسه بيكتب 0600.
func requirePrivateFile(t *testing.T, fi os.FileInfo, what string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("صلاحية %s %o، المفروض 0600", what, fi.Mode().Perm())
	}
}

// (أ) أعداد بالفئة: المفروض يطلع أسماء فئات وأعداد بس، من غير عنوان ولا مسار ولا اسم برنامج.
func TestScanCategoryDigestHasNoDetail(t *testing.T) {
	items := []Item{
		{Sev: "high", Cat: "disk", Title: "القرص C:\\Users\\ahmed فاضي", Why: "powershell.exe رجع خطأ في C:\\Program Files\\x"},
		{Sev: "mid", Cat: "startup", Title: "برنامج AhmedApp بيشتغل مع الويندوز", Why: "C:\\Users\\ahmed\\AppData"},
		{Sev: "info", Cat: "cat-unknown", Title: "عنوان فيه اسم برنامج", Why: "سبب فيه مسار"},
	}
	d := scanCatDigest(items)
	if d == "" {
		t.Fatal("الملخص فاضي")
	}
	for _, bad := range []string{"ahmed", "Ahmed", "powershell", "C:", "Program Files", "AppData", "عنوان", "سبب"} {
		if strings.Contains(d, bad) {
			t.Fatalf("تفصيل طلع في ملخص الفئات: %q في %q", bad, d)
		}
	}
	for _, want := range []string{"القرص 1", "بدء التشغيل 1", "أخرى 1"} {
		if !strings.Contains(d, want) {
			t.Fatalf("ناقص %q في %q", want, d)
		}
	}
}

// الملخص المنشور نفسه: أعداد + فئات، ومفيش أي نص حر.
func TestPublishedScanSummaryHasNoDetail(t *testing.T) {
	sum := map[string]any{
		"issues": 2, "high": 1, "missing": 1,
		"cats": scanCatDigest([]Item{
			{Sev: "high", Cat: "disk", Title: "القرص C:\\Users\\ahmed", Why: "powershell.exe"},
			{Sev: "mid", Cat: "ram", Title: "AhmedApp", Why: "C:\\x"},
		}),
	}
	s := summaryText(&command{Cmd: "scan"}, sum, true, "")
	for _, bad := range []string{"ahmed", "powershell", "C:", "AhmedApp"} {
		if strings.Contains(s, bad) {
			t.Fatalf("تفصيل طلع في الملخص المنشور: %q في %q", bad, s)
		}
	}
	for _, want := range []string{"2 ملاحظة", "1 مهمة", "1 قياس غير مكتمل", "القرص 1", "الذاكرة 1"} {
		if !strings.Contains(s, want) {
			t.Fatalf("ناقص %q في %q", want, s)
		}
	}
}
