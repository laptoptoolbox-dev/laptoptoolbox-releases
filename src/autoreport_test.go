package main

import (
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sampleFacts() autoFacts {
	return autoFacts{
		At:    time.Date(2026, 12, 8, 21, 50, 0, 0, time.UTC),
		Disks: []autoDisk{{Letter: "C:", Total: 237.0, Free: 19.0}, {Letter: "D:", Total: 465.0, Free: 200.4}},
		Probes: []autoProbe{
			{Name: "بيئة التشغيل", OK: true},
			{Name: "قايمة الأقراص", OK: true},
			{Name: "الحماية", OK: false, Why: `مش قادر أقرا C:\Users\DevUser\AppData\Local\Temp\probe.ps1`},
		},
	}
}

// التقرير لازم يشمل الأقراص وأحجامها، ومفيش أي مسار أو اسم ملف جوّاه.
func TestBuildAutoReportHasDisksAndNoPaths(t *testing.T) {
	s := buildAutoReport(sampleFacts())
	for _, want := range []string{"C: 237.0 جيجابايت، فاضي 19.0", "D: 465.0 جيجابايت، فاضي 200.4", "نجح 2، فشل 1"} {
		if !strings.Contains(s, want) {
			t.Fatalf("ناقص في التقرير: %q\n---\n%s", want, s)
		}
	}
	for _, bad := range []string{"DevUser", `C:\Users`, "AppData", "probe.ps1", "\\Temp", "BitLocker", "Secure Boot", "SMBv1"} {
		if strings.Contains(s, bad) {
			t.Fatalf("التقرير فيه بيانات ممنوعة %q\n---\n%s", bad, s)
		}
	}
}

// أي قيمة مش مقروءة لازم تتقال «غير معروف» مش تختفي.
func TestBuildAutoReportSaysUnknown(t *testing.T) {
	f := sampleFacts()
	f.Disks = nil
	s := buildAutoReport(f)
	if !strings.Contains(s, "مش قادر أقرا قايمة الأقراص") {
		t.Fatalf("لازم يقول إنه مش قادر يقرا الأقراص: %s", s)
	}
}

// 1.4.39: أول تشغيل = مقفول وغير مقترن، والملف بيتكتب صريح. والتشغيل بمحاولة
// المستخدم الصريحة بيفضل شغال، والقفل بيفضل ماسك.
func TestAutoReportFirstRunAndOffPersists(t *testing.T) {
	withDataDir(t)
	on, paired, broken := autoState()
	if on || paired || broken {
		t.Fatalf("أول تشغيل لازم يكون مقفول: on=%v paired=%v broken=%v", on, paired, broken)
	}
	if _, err := os.Stat(autoSettingsPath()); err != nil {
		t.Fatalf("الملف ما اتكتبش صريح أول تشغيل: %v", err)
	}
	if err := setAutoReportEnabled(false); err != nil {
		t.Fatal(err)
	}
	if on, _, _ := autoState(); on {
		t.Fatal("القفل ماسكش")
	}
	if err := os.WriteFile(autoSettingsPath(), []byte("{تالف"), 0o600); err != nil {
		t.Fatal(err)
	}
	on, _, broken = autoState()
	if on || !broken {
		t.Fatalf("ملف تالف لازم يقفل ويعلّم: on=%v broken=%v", on, broken)
	}
}

// الإرسال بيقف لما المستخدم يقفل التقرير، ويرجع لما يشغّله.
func TestAutoReportOffStopsSending(t *testing.T) {
	withDataDir(t)
	if err := setAutoReportEnabled(false); err != nil {
		t.Fatal(err)
	}
	if _, ok, why := autoReadyToSend(); ok || why == "" {
		t.Fatalf("الإرسال اشتغل والتقرير مقفول (%s)", why)
	}
	if err := setAutoReportEnabled(true); err != nil {
		t.Fatal(err)
	}
	if _, ok, why := autoReadyToSend(); !ok {
		t.Fatalf("الإرسال ما اشتغلش والتقرير مفتوح: %s", why)
	}
}

// الموضوع مشتق من سر الاقتران: ثابت طول ما السر ثابت، وبيتغير لما السر يتغير.
func TestAutoTopicFromSecret(t *testing.T) {
	withDataDir(t)
	a, err := autoTopicNow()
	if err != nil || !isHexToken(a, 32) {
		t.Fatalf("موضوع غير صالح: %q %v", a, err)
	}
	b, _ := autoTopicNow()
	if a != b {
		t.Fatalf("الموضوع اتغير بين قراءتين: %q != %q", a, b)
	}
	st, err := os.Stat(autoSecretPath())
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("صلاحية ملف السر على لينكس %v والمفروض 0600 (على ويندوز الحماية بصلاحيات البروفايل)", st.Mode().Perm())
	}
	if _, err := newAutoSecret(); err != nil {
		t.Fatal(err)
	}
	c, _ := autoTopicNow()
	if c == a {
		t.Fatal("إعادة الاقتران ما غيّرتش الموضوع")
	}
}

// التنضيف نفسه: المسارات وأسماء الملفات بتتشال، وحرف القرص لوحده بيفضل.
func TestScrubOutRemovesPaths(t *testing.T) {
	cases := map[string]string{
		`C:\Users\DevUser\AppData\Local\Temp\probe.ps1`: "مسار",
		`/home/user/Documents/file.txt`:                 "مسار",
		`C: 237.0 جيجابايت`:                             "C: 237.0 جيجابايت",
	}
	for in, want := range cases {
		got := scrubOut(in)
		if !strings.Contains(got, want) {
			t.Fatalf("تنضيف %q طلع %q ومفروض يحتوي %q", in, got, want)
		}
		if strings.Contains(got, "DevUser") || strings.Contains(got, "probe.ps1") || strings.Contains(got, "file.txt") {
			t.Fatalf("تنضيف %q سايب تفصيلة: %q", in, got)
		}
	}
}

// قراءة قايمة الأقراص من رد ويندوز (كائن واحد ومصفوفة).
func TestDisksFromProbeBothShapes(t *testing.T) {
	arr := `[{"DeviceID":"C:","Size":254721536000,"FreeSpace":20401094656},{"DeviceID":"D:","Size":499344949248,"FreeSpace":215176429568}]`
	d := disksFromProbe(arr)
	if len(d) != 2 || d[0].Letter != "C:" || d[1].Free < 200 || d[1].Free > 201 {
		t.Fatalf("قايمة الأقراص غلط: %+v", d)
	}
	one := `{"DeviceID":"C:","Size":254721536000,"FreeSpace":20401094656}`
	if d := disksFromProbe(one); len(d) != 1 || d[0].Total < 237 || d[0].Total > 238 {
		t.Fatalf("كائن واحد اتحوّل غلط: %+v", d)
	}
	if d := disksFromProbe(""); len(d) != 0 {
		t.Fatalf("رد فاضي المفروض مفيش أقراص: %+v", d)
	}
}

// حالة الحماية بتتقرا صح، ولو مش مقروءة تقول غير معروف.
func TestSecurityTexts(t *testing.T) {
	raw := `{"secureBoot":true,"smb1":false,"bitlocker":[{"MountPoint":"C:","Status":"1"}]}`
	if got := secureBootText(raw); got != "مفعّل" {
		t.Fatalf("Secure Boot: %q", got)
	}
	if got := smb1Text(raw); got != "مغلق" {
		t.Fatalf("SMB1: %q", got)
	}
	if got := bitlockerText(raw); got != "C: مفعّل" {
		t.Fatalf("BitLocker: %q", got)
	}
	if got := bitlockerText(`{"bitlocker":null}`); got != "غير معروف" {
		t.Fatalf("BitLocker مش مقروء: %q", got)
	}
}

// الرقم التسلسلي بيتحفظ قبل الإرسال: مفيش رقم بيتكرر، حتى لو الإرسال فشل.
// والسجل مافيهوش أي قيمة مشتقة من السر.
func TestAutoReportSerialNeverReused(t *testing.T) {
	dir := withDataDir(t)
	if err := setAutoReportEnabled(true); err != nil {
		t.Fatal(err)
	}
	rt := &capRT{fail: true}
	oldRT := http.DefaultTransport
	http.DefaultTransport = rt
	defer func() { http.DefaultTransport = oldRT }()
	if _, err := sendAutoReportOnce(time.Now()); err == nil {
		t.Fatal("الإرسال نجح من غير شبكة")
	}
	st, _ := readAutoSettings()
	if st.Serial != 1 {
		t.Fatalf("الرقم بعد محاولة فاشلة = %d والمفروض 1", st.Serial)
	}
	rt.fail = false
	if _, err := sendAutoReportOnce(time.Now()); err != nil {
		t.Fatalf("الإرسال التاني فشل: %v", err)
	}
	st2, _ := readAutoSettings()
	if st2.Serial != 2 {
		t.Fatalf("الرقم التاني = %d والمفروض 2", st2.Serial)
	}
	secret, err := autoSecret()
	if err != nil {
		t.Fatal(err)
	}
	topic, _ := autoTopicOf(secret)
	code := autoCodeOf(secret)
	log, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("مفيش سجل: %v", err)
	}
	low := string(log)
	for _, bad := range []string{topic, code, hex.EncodeToString(secret)} {
		if bad != "" && strings.Contains(low, bad) {
			t.Fatal("السجل فيه قيمة مشتقة من السر")
		}
	}
}
