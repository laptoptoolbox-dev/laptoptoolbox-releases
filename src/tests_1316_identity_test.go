package main

import (
	"strings"
	"testing"
)

// T1) الصلاحية ثلاثية: «مش قادر أقرأها» مش معناها «مش مسؤول».
func TestElevStateUnknownIsNotFalse(t *testing.T) {
	old := elevState
	defer func() { elevState = old }()

	elevState = func() (bool, bool, string) { return false, true, "" }
	if !elevKnown() || elevBool() {
		t.Fatal("حالة معروفة ومش مرفوعة اتقرأت غلط")
	}

	reason := "مش قادر أقرأ حالة الصلاحية"
	elevState = func() (bool, bool, string) { return false, false, reason }
	if elevKnown() {
		t.Fatal("الحالة المجهولة اتحسبت معروفة — ده اللي بيخلي المستخدم يشوف «مش مسؤول» وهو مسؤول")
	}
	if elevBool() {
		t.Fatal("الحالة المجهولة اتحسبت مرفوعة")
	}
	if _, _, why := elevState(); why != reason {
		t.Fatal("سبب «مش عارف» مش بيوصل للمستخدم")
	}

	// نفس الحالة لازم تبان في رد القناة كمان، ومعاها السبب.
	out, err := runCommand(&command{Cmd: "ping"})
	if err != nil {
		t.Fatalf("ping رجع خطأ: %v", err)
	}
	if out["elevKnown"] != false {
		t.Fatalf("ping مش بيقول إن الصلاحية مجهولة: %v", out["elevKnown"])
	}
	if pid, ok := out["pid"].(int); !ok || pid <= 0 {
		t.Fatalf("ping مش بيقول رقم العملية: %v", out["pid"])
	}
}

// T4-c) اللي بيرد على البورت لازم يثبت إنه هو نفس العملية اللي كتبت ملف النسخة.
func TestResponderIdentity(t *testing.T) {
	alive := func(pid int) bool { return pid == 4242 }
	want := instInfo{Port: 8099, Pid: 4242, Exe: `C:\Apps\LaptopToolbox.exe`}

	if !responderMatches(want, 4242, `C:\Apps\LaptopToolbox.exe`, alive) {
		t.Fatal("النسخة الصح اترفضت")
	}
	if responderMatches(want, 999, `C:\Apps\LaptopToolbox.exe`, alive) {
		t.Fatal("عملية تانية على نفس البورت اتحسبت نسختنا")
	}
	if responderMatches(want, 4242, `C:\Apps\Other.exe`, alive) {
		t.Fatal("برنامج تاني بنفس رقم العملية اتحسب نسختنا")
	}
	dead := func(int) bool { return false }
	if responderMatches(want, 4242, `C:\Apps\LaptopToolbox.exe`, dead) {
		t.Fatal("عملية ميتة اتحسبت نسخة شغالة")
	}
}

// T3) اتجاهي اختلاف الصلاحية + الحالة المجهولة مابتطلعش رسالة اتهام.
func TestPlanStartupBothDirections(t *testing.T) {
	runningNormal := func() (bool, string, bool) { return true, version, false }
	runningElevated := func() (bool, string, bool) { return true, version, true }

	old := elevKnownFn
	defer func() { elevKnownFn = old }()
	elevKnownFn = func() bool { return true }

	// 1.3.19: المرفوعة بتستلم اللوحة (actTakeOver) بدل ما تقفل بديالوج.
	if got := planStartup(false, runningNormal, func() bool { return true }); got != actTakeOver {
		t.Fatalf("شغّلناها كمسؤول والشغالة عادية: النتيجة %v مش actTakeOver", got)
	}
	if got := planStartup(false, runningElevated, func() bool { return false }); got != actExitPrivMismatch {
		t.Fatalf("شغّلناها عادية والشغالة كمسؤول: النتيجة %v مش actExitPrivMismatch", got)
	}
	if got := planStartup(false, runningElevated, func() bool { return true }); got != actExitFocused {
		t.Fatalf("نفس الصلاحية: النتيجة %v مش actExitFocused", got)
	}

	// صلاحية مجهولة: مالناش حق نتهم، والقرار يبقى «اقفل إحنا».
	elevKnownFn = func() bool { return false }
	if got := planStartup(false, runningNormal, func() bool { return true }); got != actExitFocused {
		t.Fatalf("صلاحية مجهولة طلّعت قرار %v بدل actExitFocused", got)
	}
}

// T3-ب) رسالة اختلاف الصلاحية لازم تقول للمستخدم يعمل إيه، في الاتجاهين.
func TestPrivMismatchMessageActionable(t *testing.T) {
	up := privMismatchMsg(true)
	down := privMismatchMsg(false)
	if up == down || up == "" || down == "" {
		t.Fatal("الاتجاهين بيدّوا نفس الرسالة أو رسالة فاضية")
	}
	for _, m := range []string{up, down} {
		if !strings.Contains(m, "اقفل وحدّث") && !strings.Contains(m, "شغّلني كمسؤول") && !strings.Contains(m, "اللوحة المفتوحة") {
			t.Fatalf("الرسالة مش بتقول للمستخدم يعمل إيه: %q", m)
		}
	}
}

// T6) البنود اللي محتاجة صلاحية مدير لسه محتاجة كليك المستخدم حتى لو إحنا مرفوعين.
func TestAdminItemsStillNeedClickWhenElevated(t *testing.T) {
	old := elevState
	defer func() { elevState = old }()
	elevState = func() (bool, bool, string) { return true, true, "" }

	for _, c := range []string{"clean-apply", "speed-apply", "restart", "update"} {
		if !cmdNeedsApproval(c) {
			t.Fatalf("الأمر %s بقى بيتنفّذ من غير موافقة على الشاشة", c)
		}
	}
}

// T7) الحادثة الأصلية: نسخة عادية شغالة، والمستخدم شغّل نسخة كمسؤول،
// فالجديدة كانت بتقفل في صمت.
func TestOriginalIncidentNoSilentExit(t *testing.T) {
	old := elevKnownFn
	defer func() { elevKnownFn = old }()
	elevKnownFn = func() bool { return true }

	running := func() (bool, string, bool) { return true, version, false }
	// 1.3.19: القرار بقى «استلم اللوحة» بدل ديالوج وقفل. نفس الضمان المطلوب
	// (مفيش خروج صامت) بس من غير ما النسخة المرفوعة تقف.
	got := planStartup(false, running, func() bool { return true })
	if got != actTakeOver {
		t.Fatalf("الحادثة الأصلية مش متغطية: القرار %v", got)
	}
	if strings.TrimSpace(takeOverFailedMsg("")) == "" {
		t.Fatal("القرار مالوش رسالة — يعني خروج صامت تاني")
	}
}

// T1-ب) رد القناة نفسه لازم يقول الصلاحية، وإلا المستخدم مش هيعرف يوصل الحقيقة.
func TestPingSummaryCarriesElevation(t *testing.T) {
	mk := func(el, known bool) string {
		return summaryText(&command{Cmd: "ping"}, map[string]any{"elevated": el, "elevKnown": known, "pid": 4321}, true, "")
	}
	if s := mk(true, true); !strings.Contains(s, "مسؤول") || strings.Contains(s, "مش مسؤول") {
		t.Fatalf("رد القناة مش بيقول إنها مرفوعة: %q", s)
	}
	if s := mk(false, true); !strings.Contains(s, "مش مسؤول") {
		t.Fatalf("رد القناة مش بيقول إنها مش مرفوعة: %q", s)
	}
	if s := mk(false, false); !strings.Contains(s, "مش قادر أقراها") {
		t.Fatalf("الصلاحية المجهولة اتدلست كـ«مش مسؤول»: %q", s)
	}
	if s := mk(true, true); !strings.Contains(s, "4321") {
		t.Fatalf("رد القناة مش بيقول رقم العملية: %q", s)
	}
}

// T3-ج) على مسار البرنامج الحقيقي: لو الصلاحية مجهولة، مفيش اتهام باختلاف.
func TestPlanStartupUnknownElevationNoAccusation(t *testing.T) {
	old := elevState
	defer func() { elevState = old }()
	elevState = func() (bool, bool, string) { return false, false, "مش قادر أقرا توكن العملية" }

	// النسخة الشغالة مرفوعة، وصلاحيتنا مجهولة: القراءة الساذجة هتقول «إحنا مش
	// مرفوعين وهو مرفوع» وتطلع رسالة اختلاف. الصح: نسكت عن المقارنة.
	runningElevated := func() (bool, string, bool) { return true, version, true }
	if got := planStartup(false, runningElevated, elevBool); got != actExitFocused {
		t.Fatalf("صلاحية مجهولة + نسخة مرفوعة شغالة طلّعت %v بدل actExitFocused (اتهام على بيانات ناقصة)", got)
	}
}

// البند 2: «احفظ التقرير» قبل أول فحص — رسالة تقول للمستخدم يعمل إيه.
func TestReportBeforeScanMessage(t *testing.T) {
	m := reportNotReadyMsg()
	if strings.TrimSpace(m) == "" {
		t.Fatal("مفيش رسالة قبل أول فحص — يعني صفحة فاضية أو 404")
	}
	if !strings.Contains(m, "افحص الجهاز") || !strings.Contains(m, "احفظ التقرير") {
		t.Fatalf("الرسالة مش بتقول للمستخدم يعمل إيه: %q", m)
	}
}

// قرار 2: بند محتاج مدير + صلاحية مجهولة = رفض، مش محاولة على أمل.
func TestAdminRefusedWhenElevationUnknown(t *testing.T) {
	old := elevState
	defer func() { elevState = old }()
	elevState = func() (bool, bool, string) { return false, false, "مش قادر أقرا التوكن" }
	if !adminRefuseUnknown() {
		t.Fatal("صلاحية مجهولة عدّت بند إداري — المفروض رفض")
	}
	elevState = func() (bool, bool, string) { return false, true, "" }
	if adminRefuseUnknown() {
		t.Fatal("صلاحية معروفة (مش مرفوعة) اتحسبت مجهولة")
	}
	elevState = func() (bool, bool, string) { return true, true, "" }
	if adminRefuseUnknown() {
		t.Fatal("صلاحية مرفوعة اتحسبت مجهولة")
	}
}

// قرار 3: إعادة التشغيل ما تقولش «تم» غير لما النسخة الجديدة ترد فعلاً.
func TestRestartWaitsForNewInstance(t *testing.T) {
	old := newInstanceServing
	defer func() { newInstanceServing = old }()

	calls := 0
	newInstanceServing = func(int) bool { return false }
	err := waitNewInstance(1, 3, func() { calls++ })
	if err == nil {
		t.Fatal("النسخة الجديدة ما ردّتش، ومع ذلك اتقال إن إعادة التشغيل نجحت")
	}
	if !strings.Contains(err.Error(), "اقفل") {
		t.Fatalf("رسالة الفشل مش بتقول للمستخدم يعمل إيه: %q", err.Error())
	}
	if calls != 3 {
		t.Fatalf("عدد المحاولات %d مش 3", calls)
	}

	tries := 0
	newInstanceServing = func(int) bool { tries++; return tries >= 3 }
	if err := waitNewInstance(1, 5, func() {}); err != nil {
		t.Fatalf("النسخة الجديدة ردّت في المحاولة الثالثة وبرضه فشل: %v", err)
	}
}
