package main

// 1.4.51: اختبارات النسخة الشاملة — شرط نقطة الاستعادة على تشغيل الويندوز،
// مسار الإصلاح بضغطة واحدة، فك ترميز مخرج sfc، ونشاط المستخدم.

import (
	"os"
	"strings"
	"testing"
	"time"
)

// ١) الشرط بيفضل صالح بعد قفل البرنامج وفتحه (سجل على القرص)، وبيبطّل
// بإعادة تشغيل الويندوز — وده بالظبط اللي حصل 16 ديسمبر.
func Test1451RestoreGateSurvivesRestartNotReboot(t *testing.T) {
	dir := t.TempDir()
	oldDir := dataDirPath()
	setDataDir(dir)
	defer setDataDir(oldDir)

	oldBoot := bootRefFn
	defer func() { bootRefFn = oldBoot }()
	bootAt := time.Now().Add(-2 * time.Hour)
	bootRefFn = func() (time.Time, bool) { return bootAt, true }

	// مفيش نقطة
	if ok, why := restoreGateForBoot(); ok || why == "" {
		t.Fatalf("من غير نقطة لازم يفشل بسبب: ok=%v why=%q", ok, why)
	}

	// نقطة اتعملت (السجل بيتكتب على القرص)
	if err := saveRestoreRecord(7, "2026-12-17 09:00", "LaptopToolbox 1.4.51 — 2026-12-17 09:00"); err != nil {
		t.Fatalf("مش قادر أكتب سجل النقطة: %v", err)
	}
	if _, err := os.Stat(restoreRecordPath()); err != nil {
		t.Fatalf("سجل النقطة مش على القرص: %v", err)
	}

	// «قفل البرنامج وفتحه» = عملية جديدة بنفس وقت تشغيل الويندوز
	if ok, why := restoreGateForBoot(); !ok {
		t.Fatalf("الشرط سقط بعد إعادة فتح البرنامج — ده العيب اللي بنصلحه: %s", why)
	}

	// «إعادة تشغيل الويندوز» = وقت تشغيل مختلف
	bootRefFn = func() (time.Time, bool) { return bootAt.Add(90 * time.Minute), true }
	ok, why := restoreGateForBoot()
	if ok {
		t.Fatal("بعد إعادة تشغيل الويندوز لازم نقطة جديدة")
	}
	if !strings.Contains(why, "اتشغّل من جديد") {
		t.Fatalf("السبب مش واضح: %s", why)
	}
}

// ٢) سجل أقدم من ٢٤ ساعة مش صالح.
func Test1451RestoreGateRejectsOldRecord(t *testing.T) {
	dir := t.TempDir()
	oldDir := dataDirPath()
	setDataDir(dir)
	defer setDataDir(oldDir)
	oldBoot := bootRefFn
	defer func() { bootRefFn = oldBoot }()

	bt := time.Now().Add(-time.Hour)
	bootRefFn = func() (time.Time, bool) { return bt, true }
	if err := saveRestoreRecord(3, "2026-12-15 09:00", "قديمة"); err != nil {
		t.Fatal(err)
	}
	// بنقدّم وقت الكتابة ٢٥ ساعة لورا
	raw, _ := os.ReadFile(restoreRecordPath())
	_ = os.WriteFile(restoreRecordPath(), []byte(strings.Replace(string(raw),
		`"at":"`+time.Now().Format("2006-01-02"), `"at":"`+time.Now().Add(-25*time.Hour).Format("2006-01-02"), 1)), 0o600)
	if ok, why := restoreGateForBoot(); ok {
		t.Fatalf("سجل قديم لازم يترفض: %s", why)
	}
}

// ٣) أمر تحديث ويندوز بيرفض بسبب الشرط الجديد، والسبب عربي وواضح.
func Test1451LCURefusesWithoutBootScopedPoint(t *testing.T) {
	dir := t.TempDir()
	oldDir := dataDirPath()
	setDataDir(dir)
	defer setDataDir(oldDir)

	sum, err := lcuStartCmd(&command{Cmd: "lcu-start", Arg: "kb=5143583"}, time.Now())
	if err != nil {
		t.Fatalf("مفروض يرفض بسبب مش خطأ: %v", err)
	}
	if sum["ok"] != false {
		t.Fatal("لازم يرفض من غير نقطة")
	}
	why, _ := sum["why"].(string)
	if !strings.Contains(why, "نقطة استعادة") {
		t.Fatalf("السبب لازم يذكر نقطة الاستعادة: %s", why)
	}
}

// ٤) نص الموافقة على مسار الإصلاح بيوصف التلات خطوات والوقوف عند الفشل وغياب الريستارت.
func Test1451RepairFlowApprovalText(t *testing.T) {
	body := pendingContent(&command{Cmd: "repair-flow"})
	for _, want := range []string{"نقطة استعادة", "sfc /scannow", "restorehealth", "Windows Update", "ريستارت", "بيقف"} {
		if !strings.Contains(body, want) {
			t.Fatalf("نص المسار ناقص %q:\n%s", want, body)
		}
	}
	preview := pendingPreview(&command{Cmd: "repair-flow"})
	if !strings.Contains(preview, "ضغطة واحدة") {
		t.Fatalf("المعاينة مش واضحة: %s", preview)
	}
}

// ٥) سطر نتيجة المسار بيسمّي الخطوات.
func Test1451RepairFlowLine(t *testing.T) {
	steps := []flowStepResult{
		{Step: flowPhaseRestore, OK: true, Note: "موجودة في التشغيل الحالي"},
		{Step: flowPhaseSFC, OK: true, Code: 0},
		{Step: flowPhaseHeal, OK: true, Code: 0},
	}
	line := flowStepsLine(steps)
	for _, want := range []string{"نقطة استعادة", "sfc", "restorehealth"} {
		if !strings.Contains(line, want) {
			t.Fatalf("السطر ناقص %q: %s", want, line)
		}
	}
}

// ٦) فك ترميز مخرج sfc: UTF-16 بيتقري، وUTF-8 عادي مابيتغيّرش.
func Test1451DecodeCmdOut(t *testing.T) {
	txt := "Windows Resource Protection did not find any integrity violations."
	u := make([]byte, 0, len(txt)*2)
	for _, r := range txt {
		u = append(u, byte(r), 0)
	}
	if got := decodeCmdOut(string(u)); got != txt {
		t.Fatalf("فك الترميز غلط: %q", got)
	}
	if got := decodeCmdOut("نص عادي"); got != "نص عادي" {
		t.Fatalf("النص العادي اتغيّر: %q", got)
	}
	if v := sfcVerdict(string(u)); !strings.Contains(v, "مفيش ملفات نظام تالفة") {
		t.Fatalf("حكم sfc مش مقروء بعد فك الترميز: %s", v)
	}
}

// ٧) /api/activity فعل مستخدم حقيقي، ولسه مش نداء دوري.
func Test1451ActivityEndpointCounts(t *testing.T) {
	if !activityRequest("POST", "/api/activity") {
		t.Fatal("POST /api/activity لازم يبقى نشاط")
	}
	if periodicPaths["/api/activity"] {
		t.Fatal("/api/activity مش نداء دوري")
	}
}

// ٨) المسار مابيشتغلش لو فيه مهمة تانية شغالة.
func Test1451RepairFlowRefusesWhenBusy(t *testing.T) {
	progStart("usertemp")
	sum, err := repairFlowCmd(&command{Cmd: "repair-flow"}, time.Now())
	progStop()
	if err != nil {
		t.Fatalf("مفروض يرفض بسبب: %v", err)
	}
	if sum["ok"] != false {
		t.Fatal("لازم يرفض وفيه تنظيف شغال")
	}
}
