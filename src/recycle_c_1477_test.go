package main

// 1.4.77: سلة المحذوفات على C بس — القياس والتنفيذ والنص، ومفيش D في الحكم.

import (
	"os"
	"strings"
	"testing"
)

// القياس والتنفيذ بيتنادوا على C بس، حتى لو الجهاز فيه D.
func TestRecycleRootsOnlySystemDrive(t *testing.T) {
	old := listFixedDriveRoots
	t.Cleanup(func() { listFixedDriveRoots = old })
	sys := sysDriveLetter()
	other := "D"
	if sys == "D" {
		other = "E"
	}
	listFixedDriveRoots = func() []string { return []string{sys + `:\`, other + `:\`} }
	roots := recycleRootsC()
	if len(roots) != 1 || !strings.HasPrefix(strings.ToUpper(roots[0]), sys+":") {
		t.Fatalf("لازم قرص النظام %s بس، طلع %v", sys, roots)
	}
	// لو الأقراص ما رجعتش قرص النظام (حالة غريبة)، بنرجع لقرص النظام ومش بناخد غيره.
	listFixedDriveRoots = func() []string { return []string{other + `:\`} }
	roots2 := recycleRootsC()
	if len(roots2) != 1 || strings.HasPrefix(strings.ToUpper(roots2[0]), other+":") {
		t.Fatalf("ممنوع ناخد %s: %v", other, roots2)
	}
}

// نص البند والتأكيد: «على C»، مش «كل الأقراص».
func TestRecycleItemTextSaysConly(t *testing.T) {
	it, ok := findItem("recycle")
	if !ok {
		t.Fatal("بند السلة مش موجود")
	}
	if !strings.Contains(it.Name, "على "+sysDriveLetter()) {
		t.Fatalf("اسم البند لازم يقول على %s: %q", sysDriveLetter(), it.Name)
	}
	if strings.Contains(it.Name, "كل الأقراص") || strings.Contains(it.Note, "كل الأقراص") {
		t.Fatalf("ممنوع «كل الأقراص»: %q / %q", it.Name, it.Note)
	}
}

// حراسة المصدر: مسارات القياس والتنفيذ ممنوع تنادي recycleRoots (كل الأقراص).
func TestRecycleExecPathsUseConly(t *testing.T) {
	for _, f := range []string{"clean.go", "recycle_scan.go", "spaceplan_1476.go", "channel_ops.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("قراءة %s: %v", f, err)
		}
		if strings.Contains(string(b), "range recycleRoots()") {
			t.Fatalf("%s لسه بيلف على كل الأقراص", f)
		}
		if !strings.Contains(string(b), "recycleRootsC()") {
			t.Fatalf("%s مش بيستخدم C بس", f)
		}
	}
}

// C صغيرة وD كبيرة: مساحة D ماتدخلش في «الفاضي على C» ولا في الحكم.
func TestSpacePlanIgnoresDriveD(t *testing.T) {
	oldF, oldM := planFreeFn, planMeasure
	t.Cleanup(func() { planFreeFn, planMeasure = oldF, oldM })
	planFreeFn = func(letter string) (int64, int64, bool) {
		if letter == "C" {
			return 3 * planGB, 100 * planGB, true
		}
		return 300 * planGB, 400 * planGB, true
	}
	planMeasure = func(it cleanItem) (int64, bool, bool, string) {
		if it.Special == "recycle" {
			return planGB, true, false, ""
		}
		if it.Special == "delivopt" {
			return 0, false, false, "بيتقاس وقت التنفيذ"
		}
		return 0, true, false, ""
	}
	p := buildSpacePlan1476()
	if p.Projected != 4*planGB {
		t.Fatalf("المتوقع لازم يكون 3+1=4 جيجا، طلع %d", p.Projected)
	}
	if p.Short != 21*planGB {
		t.Fatalf("الناقص لازم 21 جيجا، طلع %d", p.Short)
	}
	if p.Enough {
		t.Fatal("4 جيجا مش كفاية")
	}
	if !p.NeedsDecision {
		t.Fatal("لازم قرار المستخدم")
	}
	if p.FreeD != 300*planGB {
		t.Fatalf("قراءة D للعرض بس: %d", p.FreeD)
	}
}

// مفيش نص «كل الأقراص» في أي مكان بيوصف بند السلة — السورس والواجهة.
func TestNoAllDrivesTextAnywhere(t *testing.T) {
	files := []string{"clean.go", "recycle_scan.go", "spaceplan_1476.go", "channel_ops.go",
		"ui/app.js", "ui/index.html", "ui/extra.js"}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("قراءة %s: %v", f, err)
		}
		if strings.Contains(string(b), "كل الأقراص") {
			t.Fatalf("%s لسه فيه «كل الأقراص»", f)
		}
	}
}

// الاسم والحكم من نفس مصدر الحرف: لو قرص النظام D، الحكم يقول D مش C.
func TestPlanUsesSystemDriveLetter(t *testing.T) {
	oldF, oldM := planFreeFn, planMeasure
	t.Cleanup(func() { planFreeFn, planMeasure = oldF, oldM })
	letter := sysDriveLetter()
	planFreeFn = func(l string) (int64, int64, bool) {
		if l == letter {
			return 4 * planGB, 100 * planGB, true
		}
		return 0, 0, false
	}
	planMeasure = func(it cleanItem) (int64, bool, bool, string) { return 0, true, false, "" }
	p := buildSpacePlan1476()
	if !strings.Contains(p.Verdict, letter) {
		t.Fatalf("الحكم لازم يذكر قرص النظام %s: %q", letter, p.Verdict)
	}
	if !strings.Contains(p.Verdict, "مش كفاية") {
		t.Fatalf("٤ جيجا مش كفاية: %q", p.Verdict)
	}
	it, _ := findItem("recycle")
	if !strings.Contains(it.Name, letter) {
		t.Fatalf("اسم البند لازم يحمل نفس الحرف %s: %q", letter, it.Name)
	}
}
