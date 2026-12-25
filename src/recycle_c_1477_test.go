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
	listFixedDriveRoots = func() []string { return []string{`C:\`, `D:\`} }
	roots := recycleRootsC()
	if len(roots) != 1 || !strings.EqualFold(roots[0], `C:\`) {
		t.Fatalf("لازم C بس، طلع %v", roots)
	}
	listFixedDriveRoots = func() []string { return []string{`D:\`} }
	roots2 := recycleRootsC()
	if len(roots2) != 1 || strings.HasPrefix(strings.ToUpper(roots2[0]), "D:") {
		t.Fatalf("ممنوع ناخد D: %v", roots2)
	}
}

// نص البند والتأكيد: «على C»، مش «كل الأقراص».
func TestRecycleItemTextSaysConly(t *testing.T) {
	it, ok := findItem("recycle")
	if !ok {
		t.Fatal("بند السلة مش موجود")
	}
	if !strings.Contains(it.Name, "على C") {
		t.Fatalf("اسم البند لازم يقول على C: %q", it.Name)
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
