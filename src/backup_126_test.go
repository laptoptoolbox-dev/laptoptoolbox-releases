package main

// 1.4.26: D: بقى مسموح كهدف نسخة احتياطية بقرار صريح من صاحب البرنامج
// (14 ديسمبر 2026)، والتحذير بقى بيقول إن النسخة على نفس الهارد بتحمي من
// خطر الترقية مش من عطل الهارد. وأوامر القناة للنسخة: backup-start و backup-progress.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// D: مسموح دلوقتي، والآلية نفسها (أي قرص يتحط في القايمة يتمنع) لسه شغالة.
func TestBackupDVolumeAllowedForbiddenMechanismKept(t *testing.T) {
	for _, dst := range []string{`D:\Backups`, `d:\`, `D:`} {
		if why := backupVolumeForbidden(dst); why != "" {
			t.Fatalf("%q لازم يكون مسموح دلوقتي: %q", dst, why)
		}
	}
	old := backupForbiddenVolumes
	backupForbiddenVolumes = []string{"Z:"}
	defer func() { backupForbiddenVolumes = old }()
	if why := backupVolumeForbidden(`Z:\x`); why == "" || !strings.Contains(why, "مستثنى") {
		t.Fatalf("الآلية اتكسرت: قرص في القايمة مااتمنعش: %q", why)
	}
}

// التحذير: نفس الهارد / قرص تاني / مش مقروء.
func TestBackupSameDiskWarning(t *testing.T) {
	same := backupSameDiskWarning(&BackupPlan{SameDisk: true, SameDiskKnown: true})
	if !strings.Contains(same, "نفس هارد") || !strings.Contains(same, "مش من عطل") {
		t.Fatalf("تحذير نفس الهارد ناقص: %q", same)
	}
	if w := backupSameDiskWarning(&BackupPlan{SameDisk: false, SameDiskKnown: true}); w != "" {
		t.Fatalf("قرص تاني مالوش تحذير: %q", w)
	}
	unk := backupSameDiskWarning(&BackupPlan{})
	if !strings.Contains(unk, "مش مقروء") {
		t.Fatalf("حالة مش مقروء لازم تتقال: %q", unk)
	}
	if w := backupSameDiskWarning(nil); w != "" {
		t.Fatalf("خطة فاضية مالهاش تحذير: %q", w)
	}
}

// planBackup بيحسب «نفس القرص» من القياس، ولو مش مقروء بيقول مش مقروء.
func TestBackupSameDiskState(t *testing.T) {
	old := samePhysicalDiskFn
	defer func() { samePhysicalDiskFn = old }()

	samePhysicalDiskFn = func(a, b string) (bool, bool) { return true, true }
	if same, known := sameDiskState("C:", "D:"); !same || !known {
		t.Fatalf("نفس القرص مااتسجلش: same=%v known=%v", same, known)
	}

	samePhysicalDiskFn = func(a, b string) (bool, bool) { return false, true }
	if same, known := sameDiskState("C:", "E:"); same || !known {
		t.Fatalf("قرص تاني مااتسجلش: same=%v known=%v", same, known)
	}

	samePhysicalDiskFn = func(a, b string) (bool, bool) { return false, false }
	if _, known := sameDiskState("C:", "D:"); known {
		t.Fatal("قياس مش مقروء اتحوّل إلى «مقروء»")
	}
	// حرف ناقص أو نفس الحرف = مفيش قياس أصلًا، ومش بننده القياس.
	samePhysicalDiskFn = func(a, b string) (bool, bool) {
		t.Fatal("نده القياس من غير لازمة")
		return false, false
	}
	if _, known := sameDiskState("", "D:"); known {
		t.Fatal("حرف ناقص اتحسب قياس")
	}
	if _, known := sameDiskState("C:", "C:"); known {
		t.Fatal("نفس الحرف اتحسب قياس")
	}
}

// النسخة من القناة: مفيش مكان = رفض بسببه، ومفيش كتابة.
func TestBackupStartCmdRefusesWithoutDest(t *testing.T) {
	oldSrc := backupSourcesFn
	defer func() { backupSourcesFn = oldSrc }()
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	mkTree(t, src, map[string]string{"a.txt": "hello"})
	backupSourcesFn = func() []string { return []string{src} }

	out, err := backupStartCmd("", time.Now())
	if err != nil {
		t.Fatalf("خطأ غير متوقع: %v", err)
	}
	if ok, _ := out["ok"].(bool); ok {
		t.Fatal("نسخة من غير مكان مااترفضتش")
	}
	why, _ := out["why"].(string)
	if !strings.Contains(why, "اختار مكان") {
		t.Fatalf("سبب الرفض مش واضح: %q", why)
	}
	if n := len(lsDir(t, base)); n != 1 {
		t.Fatalf("اتكتب حاجة في المجلد الأب: %d", n)
	}
}

// lsDir: أسماء الملفات/المجلدات في مجلد (مساعد للاختبارات).
func lsDir(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(ents))
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

// النسخة من القناة: بتكتب، بتتحقق بالبصمة، وبترجع أرقام من غير أي مسار.
func TestBackupStartCmdWritesAndVerifies(t *testing.T) {
	oldSrc, oldFree, oldSame := backupSourcesFn, freeBytesFn, samePhysicalDiskFn
	defer func() {
		backupSourcesFn, freeBytesFn, samePhysicalDiskFn = oldSrc, oldFree, oldSame
		bkMu.Lock()
		bkLastRun, bkLastVerified = nil, nil
		bkMu.Unlock()
	}()
	freeBytesFn = func(string) (int64, int64, bool) { return 1 << 40, 1 << 40, true }
	samePhysicalDiskFn = func(a, b string) (bool, bool) { return true, true }

	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	dst := filepath.Join(base, "Backups")
	mkTree(t, src, map[string]string{"a.txt": "hello", "sub/b.txt": "world"})
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	backupSourcesFn = func() []string { return []string{src} }

	out, err := backupStartCmd("dest="+dst, time.Now())
	if err != nil {
		t.Fatalf("خطأ غير متوقع: %v", err)
	}
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("النسخة مااتعملتش: %v", out)
	}
	if v, _ := out["verified"].(bool); !v {
		t.Fatalf("النسخة ماتحقتش بالبصمة: %v", out)
	}
	if n, ok := out["files"].(int); !ok || n != 2 {
		t.Fatalf("عدد الملفات غلط: %v", out["files"])
	}
	// مفيش مسار في أي حقل بيروح للقناة.
	for k, v := range out {
		if s, ok := v.(string); ok && (strings.Contains(s, base) || strings.Contains(s, `\`) || strings.Contains(s, "/tmp")) {
			t.Fatalf("الحقل %q فيه مسار: %q", k, s)
		}
	}
	// والملفات فعلًا موجودة في مجلد النسخة.
	entries, err := os.ReadDir(dst)
	if err != nil || len(entries) != 1 {
		t.Fatalf("مجلد النسخة مش موجود: %v %d", err, len(entries))
	}
}

// نتيجة آخر نسخة بتوصل من غير مسار، وبتقول متحققة ولا لأ.
func TestBackupProgressPayloadNoPaths(t *testing.T) {
	old := bkLastRun
	defer func() {
		bkMu.Lock()
		bkLastRun = old
		bkMu.Unlock()
	}()
	bkMu.Lock()
	bkLastRun = &BackupReport{OK: true, Verified: true, Files: 7, Bytes: 1234, DstDir: `D:\Backups\LaptopToolbox-backup-2026-12-14-0200`}
	bkMu.Unlock()
	out := backupProgressPayload()
	if v, _ := out["verified"].(bool); !v {
		t.Fatalf("التحقق ضاع: %v", out)
	}
	for k, v := range out {
		if s, ok := v.(string); ok && strings.Contains(s, `D:\`) {
			t.Fatalf("الحقل %q فيه مسار: %q", k, s)
		}
	}
	if why, _ := out["why"].(string); why != "" {
		t.Fatalf("سبب غير متوقع: %q", why)
	}
}

// أوامر القناة الجديدة مصنّفة صح، والنسخة الاحتياطية بموافقة.
func TestBackupChannelCommandsClassified(t *testing.T) {
	if !readOnly["backup-progress"] || cmdNeedsApproval("backup-progress") {
		t.Fatal("backup-progress لازم يكون قراءة فقط")
	}
	if !approvalCmds["backup-start"] || !cmdNeedsApproval("backup-start") {
		t.Fatal("backup-start لازم يقف على موافقة")
	}
	for _, c := range []string{"backup-start", "backup-progress"} {
		if _, ok := allowedCmds[c]; !ok {
			t.Fatalf("الأمر %q مش في الأوامر المسموحة", c)
		}
		if cmdTitle(c) == "أمر" {
			t.Fatalf("الأمر %q مالوش اسم عربي", c)
		}
	}
}

// كارت الموافقة لازم يقول المكان اللي هيتكتب عليه بالحرف.
func TestBackupPendingContentShowsDest(t *testing.T) {
	c := &command{Cmd: "backup-start", Arg: `dest=D:\Backups`}
	content := pendingContent(c)
	if !strings.Contains(content, `D:\Backups`) {
		t.Fatalf("المكان مش ظاهر في كارت الموافقة: %q", content)
	}
	if !strings.Contains(content, "مابيمسحش") {
		t.Fatalf("الكارت مش بيقول إن النسخ مابيمسحش: %q", content)
	}
	if p := pendingPreview(c); !strings.Contains(p, "نسخة احتياطية") {
		t.Fatalf("معاينة الكارت مش واضحة: %q", p)
	}
}

// مكان النسخة من الأمر: «dest=...» أو مسار صريح، وأي مفتاح تاني = مفيش مكان.
func TestBackupDestArg(t *testing.T) {
	cases := map[string]string{
		`dest=D:\Backups`:         `D:\Backups`,
		`D:\Backups`:              `D:\Backups`,
		`  dest= D:\My Backups  `: `D:\My Backups`,
		`dest=`:                   "",
		`dest=D:\Backups lang=ar`: `D:\Backups lang=ar`,
		`win=10`:                  "",
	}
	for in, want := range cases {
		if got := backupDestArg(in); got != want {
			t.Errorf("backupDestArg(%q) = %q، المتوقع %q", in, got, want)
		}
	}
}

// الواجهة لازم تعرض تحذير «نفس الهارد» اللي جاي من الخطة — في الشات وفي لوحة النسخ.
func TestBackupWarningShownInUI(t *testing.T) {
	for _, f := range []string{"ui/app.js", "ui/extra.js"} {
		b, err := uiFS.ReadFile(f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if !strings.Contains(string(b), ".warn") {
			t.Fatalf("%s مش بيعرض تحذير النسخة الاحتياطية", f)
		}
	}
}

// المكان اللي المستخدم حدده بيتعمل هو بالظبط، ومفيش أي مجلد تاني.
func TestEnsureBackupDest(t *testing.T) {
	base := t.TempDir()
	// موجود خلاص: مفيش سبب.
	if why := ensureBackupDest(base); why != "" {
		t.Fatalf("مكان موجود اترفض: %q", why)
	}
	// مسار نسبي: مرفوض.
	if why := ensureBackupDest("Backups"); why == "" {
		t.Fatal("المسار النسبي مااترفضش")
	}
	// قرص مش موجود (أو مسار مش كامل على غير ويندوز): مرفوض بسببه.
	if why := ensureBackupDest(`Q:\Backups`); why == "" {
		t.Fatal("قرص مش موجود مااترفضش")
	}
	// فاضي: مفيش عمل، والرفض بييجي من الخطة نفسها.
	if why := ensureBackupDest(""); why != "" {
		t.Fatalf("الفاضي مش المفروض يتعمل هنا: %q", why)
	}
}
