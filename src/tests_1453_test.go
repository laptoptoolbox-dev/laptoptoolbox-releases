package main

// 1.4.53: اختبارات الدفعة اللي طلبها المستخدم — «شوف العيوب كلها وصلحها».
// كل اختبار هنا بيفشل لو الحماية اتشالت.

import (
	"os"
	"strings"
	"testing"
	"time"
)

// ١) البرنامج ميقفلش نفسه طول ما فيه مسار إصلاح شغال.
func Test1453IdleDoesNotExitWhileRepairFlowRuns(t *testing.T) {
	flowSet(func(s *flowState) { *s = flowState{Phase: "running", Step: flowPhaseSFC, Started: time.Now()} })
	defer flowSet(func(s *flowState) { *s = flowState{} })
	if !idleBusyCore() {
		t.Fatal("مسار إصلاح شغال لازم يمنع الخروج التلقائي")
	}
}

// ٢) البرنامج ميقفلش نفسه طول ما فيه أمر مستني موافقة على الشاشة.
func Test1453IdleDoesNotExitWhileApprovalPending(t *testing.T) {
	pendMu.Lock()
	oldP, oldH, oldO := pendings, pendHash, pendOrder
	pendings = map[string]*command{}
	pendHash = map[string]string{}
	pendOrder = nil
	pendMu.Unlock()
	defer func() {
		pendMu.Lock()
		pendings, pendHash, pendOrder = oldP, oldH, oldO
		pendMu.Unlock()
	}()

	if pendingCount() != 0 {
		t.Fatalf("البداية المفروض صفر، طلع %d", pendingCount())
	}
	c := &command{Cmd: "lcu-start", Arg: "kb=5066791", ID: "x1",
		Issued:  time.Now().UTC().Format(time.RFC3339),
		Expires: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
	queueApproval(c)
	if pendingCount() != 1 {
		t.Fatalf("أمر مستني موافقة لازم يتعدّ ١، طلع %d", pendingCount())
	}
	if !idleBusyCore() {
		t.Fatal("أمر مستني موافقة لازم يمنع الخروج التلقائي")
	}
}

// ٣) عمر الأمر بقى يسمح بكارت ١٢ ساعة، والرفض بيقول السبب بالعربي.
func Test1453CommandAgeAllowsLongLivedCard(t *testing.T) {
	if cmdMaxAge < 12*time.Hour {
		t.Fatalf("سقف عمر الأمر لازم يسمح بكارت ١٢ ساعة، هو %v", cmdMaxAge)
	}
	c := &command{Cmd: "ping", Dev: deviceID(), Ver: version, ID: strings.Repeat("a", 32),
		Issued:  time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339),
		Expires: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}
	err := verifyCommand(c, time.Now())
	if err == nil {
		t.Fatal("أمر عدّى وقته لازم يترفض")
	}
	if !strings.Contains(err.Error(), "عدّى وقته") {
		t.Fatalf("الرفض لازم يقول إن الأمر عدّى وقته: %s", err.Error())
	}
}

// ٤) اختيار الحزمة: ESU/LTSC وأي حزمة أقدم من البناء مرفوضة قبل التنزيل.
func Test1453PickCatalogRejectsWrongPackage(t *testing.T) {
	rows := []catalogRow{
		{Title: "2026-12 Cumulative Update for Windows 10 ESU Version 22H2 for x64-based Systems (KB5143583)", UpdateID: "a"},
		{Title: "2025-10 Cumulative Update for Windows 10 Version 22H2 for x64-based Systems (KB5066791)", UpdateID: "b"},
	}
	oldB := windowsBuildFn
	defer func() { windowsBuildFn = oldB }()
	windowsBuildFn = func() (winBuildInfo, bool) { return winBuildInfo{Family: 19045, UBR: 2965}, true }

	row, ok, why := pickCatalogRowWhy(rows, "5143583")
	if ok {
		t.Fatalf("حزمة ESU/LTSC مرفوضة: %+v", row)
	}
	if !strings.Contains(why, "ESU") {
		t.Fatalf("السبب لازم يذكر ESU: %s", why)
	}
	row, ok, _ = pickCatalogRowWhy(rows, "5066791")
	if !ok || row.UpdateID != "b" {
		t.Fatalf("حزمة 22H2 العادية لازم تتقبل: %+v ok=%v", row, ok)
	}
}

// ٥) حزمة أقدم من البناء اللي على الجهاز مرفوضة (لو البناء مقروء).
func Test1453CatalogTitleFitsBuild(t *testing.T) {
	old := windowsBuildFn
	defer func() { windowsBuildFn = old }()
	windowsBuildFn = func() (winBuildInfo, bool) { return winBuildInfo{Family: 19045, UBR: 6456}, true }

	if ok, why := catalogTitleFitsBuild("2025-10 Cumulative Update for Windows 10 Version 22H2 for x64-based Systems (KB5066791) 19045.6000"); ok {
		t.Fatalf("حزمة أقدم من البناء لازم تترفض: %s", why)
	}
	if ok, why := catalogTitleFitsBuild("2026-01 Update 19045.7000 for x64-based Systems (KB5123456)"); !ok {
		t.Fatalf("حزمة أحدث لازم تتقبل: %s", why)
	}
	if _, ok2, _ := pickCatalogRowWhy([]catalogRow{{Title: "Update Version 22H2 x64-based (KB1111111) 19045.1000"}}, "1111111"); ok2 {
		t.Fatal("حزمة أقدم من البناء لازم تترفض في الاختيار نفسه")
	}
}

// ٦) مهل sfc/restorehealth بقت ٣ ساعات مش ٤٠/٦٠ دقيقة.
func Test1453DismCapsAreLongEnough(t *testing.T) {
	if dismSfcMax < 3*time.Hour || dismHealMax < 3*time.Hour {
		t.Fatalf("المهل قصيرة: sfc=%v heal=%v", dismSfcMax, dismHealMax)
	}
}

// ٧) النص المعروض في التشخيص لازم يكون نص خطأ — لستة الحزم مش خطأ.
func Test1453DiagTextMustBeAnError(t *testing.T) {
	if looksLikeErrorText("Package Identity : Package_for_ServicingStack_3989 State : Installed") {
		t.Fatal("لستة الحزم مش نص خطأ")
	}
	if !looksLikeErrorText("Error: 50 The operation is not supported") {
		t.Fatal("نص خطأ حقيقي لازم يتعرف")
	}
	log := `{"t":"2026-12-18T01:06:00Z","ev":"lcu-dism","install":50,"out":"Package Identity : Package_for_ServicingStack_3989 State : Installed"}`
	code, text, _, ok := lastLCUFailure(log)
	if !ok || code != 50 {
		t.Fatalf("الكود لازم يتقري: %d ok=%v", code, ok)
	}
	if text != "" {
		t.Fatalf("لستة الحزم مش لازم تتعرض كنص خطأ: %q", text)
	}
	d := wuDiag{FailCode: 50, FailText: "", FailOK: true}
	out := buildWUDiagText(d)
	if !strings.Contains(out, "مش مقروء") {
		t.Fatalf("التقرير لازم يقول إن النص مش مقروء: %s", out)
	}
}

// ٨) صفحة KB مكتوب عليها ESU/LTSC بس = الحزمة مش لنسخته.
func Test1453KBAppliesFromText(t *testing.T) {
	esu := "Applies To Windows 10 ESU Windows 10 Enterprise LTSC 2021 Windows 10 IoT Enterprise LTSC 2021"
	if ok, why := kbAppliesFromText(esu); ok {
		t.Fatalf("حزمة ESU/LTSC مرفوضة: %s", why)
	}
	normal := "Applies To Windows 10, version 22H2 Windows 10 Home Windows 10 Pro"
	if ok, _ := kbAppliesFromText(normal); !ok {
		t.Fatal("حزمة 22H2 العادية لازم تتقبل")
	}
	// 1.4.53 (مراجعة أنيسة): أهلية مجهولة = مفيش تنزيل ولا تثبيت.
	if ok, why := kbAppliesFromText("صفحة مفيهاش قسم الأهلية خالص"); ok {
		t.Fatalf("أهلية غير معروفة لازم تمنع: %s", why)
	}
}

// ٩) قراءة أرقام البناء من عنوان الحزمة.
func Test1453BuildNumsInTitle(t *testing.T) {
	got := buildNumsInTitle("Cumulative Update 19045.6456 and 19044.6456")
	if len(got) != 2 || got[0] != 6456 || got[1] != 6456 {
		t.Fatalf("أرقام البناء مش مقروءة: %v", got)
	}
	if n := buildNumsInTitle("no numbers here"); len(n) != 0 {
		t.Fatalf("مفيش أرقام المفروض: %v", n)
	}
}

// ١٠) سطر البناء بالشكل اللي مايكروسوفت بتكتبه.
func Test1453BuildLine(t *testing.T) {
	if (winBuildInfo{Family: 19045, UBR: 2965}).Line() != "19045.2965" {
		t.Fatal("سطر البناء مش بالشكل الصح")
	}
}

var _ = os.TempDir

// ١١) الأمر المنتهي بيتسجل «منتهي، مش منفّذ» وبيظهر — مفيش إخفاء.
func Test1453ExpiredCommandIsVisible(t *testing.T) {
	pendMu.Lock()
	oldP, oldH, oldO := pendings, pendHash, pendOrder
	pendings = map[string]*command{}
	pendHash = map[string]string{}
	pendOrder = nil
	pendMu.Unlock()
	defer func() {
		pendMu.Lock()
		pendings, pendHash, pendOrder = oldP, oldH, oldO
		pendMu.Unlock()
	}()

	c := &command{Cmd: "lcu-start", Arg: "kb=5066791", ID: "y1",
		Issued:  time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339),
		Expires: time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)}
	queueApproval(c)
	if pendingCount() != 0 {
		t.Fatal("الأمر المنتهي مش المفروض يفضل معلّق")
	}
	line := expiredLine()
	if !strings.Contains(line, "منتهي، مش منفّذ") {
		t.Fatalf("السطر لازم يقول منتهي مش منفّذ: %q", line)
	}
	if !strings.Contains(line, "تحديث ويندوز التجميعي") {
		t.Fatalf("السطر لازم يسمّي الأمر: %q", line)
	}
}

// ١٢) حالة القناة: مفيش «متصل» من غير إشارة حديثة.
func Test1453ChannelStateSaysUnknown(t *testing.T) {
	chanMu.Lock()
	oldLast, oldErr := chanLastAt, chanLastErr
	chanLastAt = time.Time{}
	chanLastErr = ""
	chanMu.Unlock()
	defer func() {
		chanMu.Lock()
		chanLastAt, chanLastErr = oldLast, oldErr
		chanMu.Unlock()
	}()
	if !channelEnabled() {
		t.Skip("القناة مقفولة في بيئة الاختبار")
	}
	line := channelStateLine(time.Now())
	if !strings.Contains(line, "غير معروفة") {
		t.Fatalf("من غير نبضة لازم «غير معروفة»: %s", line)
	}
}
