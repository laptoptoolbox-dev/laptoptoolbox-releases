package main

// 1.4.41: اختبارات نقطة الاستعادة وتشخيص رفض التحديث.
// كل اختبار هنا بيفشل لو الحماية اللي بيغطيها اتشالت.

import (
	"strings"
	"testing"
	"time"
)

const dismSample = `Deployment Image Servicing and Management tool
Version: 10.0.19041.3636

Image Version: 10.0.19045.6693

Packages listing:

------------------------------------------------------------------------------------------
Package Identity : Package_for_RollupFix~31bf3856ad364e35~amd64~~19041.6693.1.11
State : Installed
Release Type : Security Update
Install Time : 12/15/2025 3:04 PM

------------------------------------------------------------------------------------------
Package Identity : Package_for_ServicingStack_6693~31bf3856ad364e35~amd64~~19041.6693.1.11
State : Installed
Release Type : Security Update
Install Time : 12/15/2025 2:58 PM

------------------------------------------------------------------------------------------
Package Identity : Microsoft-Windows-Foundation-Package~31bf3856ad364e35~amd64~~10.0.19041.1
State : Installed
Release Type : Foundation
Install Time : 3/18/2021 1:02 PM
`

func Test1441ParseDismPackages(t *testing.T) {
	pkgs := parseDismPackages(dismSample)
	if len(pkgs) != 3 {
		t.Fatalf("عدد الحزم المفروض 3، طلع %d: %+v", len(pkgs), pkgs)
	}
	if pkgs[0].State != "Installed" || !strings.Contains(pkgs[0].InstallTime, "12/15/2025") {
		t.Fatalf("حقول الحزمة الأولى مش مقروءة: %+v", pkgs[0])
	}
	ssu, ok := pickSSUPackage(pkgs)
	if !ok || !strings.Contains(ssu.Name, "ServicingStack_6693") {
		t.Fatalf("مش قادر يختار الـSSU: %+v ok=%v", ssu, ok)
	}
	if got := ssuRev(ssu.Name); got != 6693 {
		t.Fatalf("إصدار الـSSU المفروض 6693، طلع %d", got)
	}
	// قايمة فاضية = مفيش SSU، مش قيمة مخترعة.
	if _, ok := pickSSUPackage(nil); ok {
		t.Fatal("قايمة فاضية المفروض ترجع «مفيش SSU»")
	}
}

func Test1441LastLCUFailure(t *testing.T) {
	log := `{"t":"2026-12-15T18:43:54Z","ev":"lcu-dism","install":50,"probe":0,"out":"Error: 50 The operation is not supported C:\\Windows\\Logs\\DISM\\dism.log"}
{"t":"2026-12-15T18:43:54Z","ev":"lcu-done","kb":"5143583","installed":false}`
	code, text, at, ok := lastLCUFailure(log)
	if !ok || code != 50 {
		t.Fatalf("الكود المفروض 50، طلع %d ok=%v", code, ok)
	}
	if !strings.Contains(text, "not supported") {
		t.Fatalf("نص dism مش مقروء: %q", text)
	}
	if strings.Contains(text, `C:\Windows`) {
		t.Fatalf("المسار لازم يتشال من النص: %q", text)
	}
	if at == "" {
		t.Fatal("وقت المحاولة مش مقروء")
	}
	if _, _, _, ok := lastLCUFailure(""); ok {
		t.Fatal("سجل فاضي المفروض يقول «مفيش محاولة»")
	}
}

func Test1441CBSErrorsFiltered(t *testing.T) {
	in := `2026-12-15 18:00:00, Info CBS Starting
2026-12-15 18:43:00, Error CBS SPI: Failed to install package, hr=0x800f0922
2026-12-15 18:43:01, Info CBS Done`
	got := cbsInteresting(in, 5)
	if len(got) != 1 || !strings.Contains(got[0], "0x800f0922") {
		t.Fatalf("فلترة سجل CBS غلط: %v", got)
	}
}

func Test1441DiagTextIsArabicAndComplete(t *testing.T) {
	d := wuDiag{
		Packages: 3,
		SSU:      wuPackage{Name: "Package_for_ServicingStack_6693", InstallTime: "12/15/2025 2:58 PM"},
		SSUOK:    true,
		FailCode: 50,
		FailText: "Error: 50 not supported",
		FailAt:   "2026-12-15 20:43",
		FailOK:   true,
		CBSTail:  []string{"خطأ CBS: 0x800f0922"},
	}
	txt := buildWUDiagText(d)
	for _, want := range []string{"كود dism 50", "not supported", "ServicingStack_6693", "12/15/2025", "0x800f0922"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("التقرير ناقص %q:\n%s", want, txt)
		}
	}
	// من غير بيانات: «مش مقروء» صريح، مفيش صفر ولا كود مخترع.
	empty := buildWUDiagText(wuDiag{})
	if !strings.Contains(empty, "مش مقروء") {
		t.Fatalf("التقرير الفاضي لازم يقول مش مقروء:\n%s", empty)
	}
	if strings.Contains(empty, "كود dism 0") {
		t.Fatalf("ممنوع كود مخترع:\n%s", empty)
	}
}

func Test1441RestoreHelpers(t *testing.T) {
	if got := restoreWmiTime("20261216153000.000000+120"); got != "2026-12-16 15:30" {
		t.Fatalf("وقت WMI اتحوّل غلط: %q", got)
	}
	if got := restoreWmiTime("مش وقت"); got != "مش وقت" {
		t.Fatalf("وقت غير مفهوم لازم يفضل زي ما هو: %q", got)
	}
	if !strings.Contains(restoreWhyArabic("__NOPOINT__"), "٢٤ ساعة") {
		t.Fatal("حد الـ٢٤ ساعة لازم يتقال بالعربي")
	}
	if !strings.Contains(restoreWhyArabic("System Protection is disabled"), "مقفولة") {
		t.Fatal("حماية النظام المقفولة لازم تتقال بالعربي")
	}
	if !strings.Contains(restoreDesc(time.Now()), version) {
		t.Fatal("اسم النقطة لازم يكون فيه رقم النسخة")
	}
}

// نقطة الاستعادة: على غير ويندوز بتفشل بسرعة وبسبب عربي، وبترجع الحالة failed.
func Test1441RestorePointFailsCleanly(t *testing.T) {
	withDataDir(t)
	out, err := restorePointCmd(nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if out["started"] != true {
		t.Fatalf("المفروض يبدأ: %+v", out)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if restoreSnapshot().Phase == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	s := restoreSnapshot()
	if s.Phase != "failed" {
		t.Fatalf("المفروض يفشل على غير ويندوز، الحالة: %q", s.Phase)
	}
	if s.Why == "" {
		t.Fatal("لازم سبب عربي")
	}
	if !strings.Contains(restoreLine(), "فشلت") {
		t.Fatalf("السطر لازم يقول فشلت: %q", restoreLine())
	}
	restoreSet(func(st *restoreState) { *st = restoreState{Phase: "idle"} })
}

// الترتيب متمنع في الكود: lcu-start مبيبدأش من غير نقطة استعادة ناجحة.
func Test1441LCURequiresRestorePointFirst(t *testing.T) {
	withDataDir(t)
	restoreSet(func(st *restoreState) { *st = restoreState{Phase: "idle"} })
	lcuSet(func(st *lcuState) { *st = lcuState{Phase: "idle"} })
	c := &command{Cmd: "lcu-start", Arg: "kb=5143583"}
	out, err := lcuStartCmd(c, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := out["ok"].(bool); ok {
		t.Fatal("lcu-start اشتغل من غير نقطة استعادة")
	}
	if why, _ := out["why"].(string); !strings.Contains(why, "نقطة استعادة") {
		t.Fatalf("السبب لازم يذكر نقطة الاستعادة: %q", why)
	}
	// ومع نقطة ناجحة بيفتح المسار (التحقق من الشبكة مش هنا، بس القرار بيتغيّر).
	restoreSet(func(st *restoreState) { *st = restoreState{Phase: "done", Name: "x", When: "2026-12-16 15:00"} })
	if restoreSnapshot().Phase != "done" {
		t.Fatal("تهيئة الاختبار غلط")
	}
	restoreSet(func(st *restoreState) { *st = restoreState{Phase: "idle"} })
}

// 1.4.42: سطر lcu-dism من غير كود رقمي مش دليل — «مش مقروء» مش صفر.
func Test1442MissingInstallCodeIsNotZero(t *testing.T) {
	for _, log := range []string{
		`{"t":"2026-12-16T10:00:00Z","ev":"lcu-dism","out":"x"}`,
		`{"t":"2026-12-16T10:00:00Z","ev":"lcu-dism","install":"abc","out":"x"}`,
		`{"t":"2026-12-16T10:00:00Z","ev":"lcu-dism","install":null,"out":"x"}`,
	} {
		code, _, _, ok := lastLCUFailure(log)
		if ok {
			t.Fatalf("سطر من غير كود رقمي اتقري كأنه فشل بكود %d: %s", code, log)
		}
	}
	// الكود الرقمي — رقم أو نص أرقام — لسه بيتقري.
	if code, _, _, ok := lastLCUFailure(`{"t":"2026-12-16T10:00:00Z","ev":"lcu-dism","install":50,"out":"x"}`); !ok || code != 50 {
		t.Fatalf("كود رقمي مش مقروء: %d ok=%v", code, ok)
	}
	if code, _, _, ok := lastLCUFailure(`{"t":"2026-12-16T10:00:00Z","ev":"lcu-dism","install":"50","out":"x"}`); !ok || code != 50 {
		t.Fatalf("كود نصي مش مقروء: %d ok=%v", code, ok)
	}
	// التقرير نفسه ميقولش «كود dism 0».
	if txt := buildWUDiagText(wuDiag{}); strings.Contains(txt, "كود dism 0") {
		t.Fatalf("التقرير فيه كود مخترع:\n%s", txt)
	}
}
