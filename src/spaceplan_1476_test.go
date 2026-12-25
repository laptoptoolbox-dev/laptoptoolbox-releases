package main

// 1.4.76: خطة التفضية — الترتيب، والمجاميع، والحكم، ومفيش نقل ولا كتابة على D.

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

const planGB = int64(1) << 30

func planWith(t *testing.T, freeC int64, sizes map[string]int64, unmeasured map[string]bool) spacePlan {
	t.Helper()
	oldF, oldM := planFreeFn, planMeasure
	t.Cleanup(func() { planFreeFn, planMeasure = oldF, oldM })
	planFreeFn = func(letter string) (int64, int64, bool) {
		if letter == "C" {
			return freeC, 500 * planGB, freeC > 0
		}
		return 100 * planGB, 400 * planGB, true
	}
	planMeasure = func(it cleanItem) (int64, bool, bool, string) {
		if unmeasured[it.ID] {
			return 0, false, false, "مش مقاس في الاختبار"
		}
		return sizes[it.ID], true, false, ""
	}
	return buildSpacePlan1476()
}

func TestSpacePlanOrdersReversibleFirstAndCumulative(t *testing.T) {
	p := planWith(t, 10*planGB, map[string]int64{
		"usertemp": 3 * planGB, "wintemp": 1 * planGB, "swdist": 4 * planGB,
		"recycle": 6 * planGB, "windowsold": 9 * planGB, "msocache": 2 * planGB,
	}, map[string]bool{})

	if !p.FreeCOK || p.FreeC != 10*planGB {
		t.Fatalf("قراءة C غلط: %+v", p)
	}
	// كل اللي ليه رجوع قبل اللي مالوش رجوع.
	seenIrreversible := false
	for _, it := range p.Items {
		if !it.Reversible {
			seenIrreversible = true
		} else if seenIrreversible {
			t.Fatalf("بند ليه رجوع بعد بند مالهوش رجوع: %s", it.ID)
		}
	}
	// التراكمي: 10 + كل بند مقاس بالترتيب.
	want := int64(10 * planGB)
	for _, it := range p.Items {
		if it.Measured {
			want += it.Bytes
		}
		if it.AfterOK && it.After != want {
			t.Fatalf("%s: الفاضي بعده %d والمتوقع %d", it.ID, it.After, want)
		}
	}
	if p.TotalFreed != 25*planGB {
		t.Fatalf("المجموع %d مش 25 جيجا", p.TotalFreed)
	}
	if !p.ProjectedOK || p.Projected != 35*planGB {
		t.Fatalf("المتوقع %d", p.Projected)
	}
	if !p.Enough || p.Short != 0 {
		t.Fatalf("لازم كفاية: %+v", p)
	}
	if !strings.Contains(p.Verdict, "كفاية") {
		t.Fatalf("الحكم: %q", p.Verdict)
	}
}

func TestSpacePlanUnmeasuredIsNotZero(t *testing.T) {
	p := planWith(t, 5*planGB, map[string]int64{"usertemp": 2 * planGB},
		map[string]bool{"recycle": true, "windowsold": true, "msocache": true, "swdist": true, "delivopt": true, "wintemp": true, "bt": true})
	if p.TotalOK {
		t.Fatal("فيه بنود مش مقاسة لازم TotalOK=false")
	}
	for _, it := range p.Items {
		if !it.Measured {
			if it.Bytes != 0 {
				t.Fatalf("%s: بند مش مقاس بحجم %d", it.ID, it.Bytes)
			}
			if it.Why == "" {
				t.Fatalf("%s: بند مش مقاس من غير سبب", it.ID)
			}
		}
	}
	if p.TotalFreed != 2*planGB {
		t.Fatalf("المجموع لازم يحسب المقاس بس: %d", p.TotalFreed)
	}
	if p.ShortOK {
		t.Fatalf("مفيش حكم على الناقص قبل ما تتقاس البنود: %d", p.Short)
	}
	if p.NeedsDecision {
		t.Fatal("قبل ما تتقاس البنود مفيش قرار مطلوب")
	}
	if !strings.Contains(p.Verdict, "على الأقل") {
		t.Fatalf("الحكم لازم يقول إن الرقم على الأقل: %q", p.Verdict)
	}
}

func TestSpacePlanVerdictThresholds(t *testing.T) {
	// ٢٢ جيجا: يكفي ٢٠ بس مش ٢٥.
	p := planWith(t, 20*planGB, map[string]int64{"usertemp": 2 * planGB}, map[string]bool{})
	if p.Enough {
		t.Fatal("22 جيجا مش كفاية لـ25")
	}
	if p.Short != 3*planGB || !p.ShortOK {
		t.Fatalf("الناقص %d", p.Short)
	}
	if !strings.Contains(p.Verdict, "٢٠") {
		t.Fatalf("لازم يقول كفاية ٢٠ بس: %q", p.Verdict)
	}
	// ١٥ جيجا: مش كفاية، والناقص ١٠.
	p2 := planWith(t, 13*planGB, map[string]int64{"usertemp": 2 * planGB}, map[string]bool{})
	if p2.Short != 10*planGB {
		t.Fatalf("الناقص %d مش 10 جيجا", p2.Short)
	}
	if !p2.NeedsDecision {
		t.Fatal("لما مش كفاية لازم يطلب قرار المستخدم")
	}
	if !strings.Contains(p2.Verdict, "مش كفاية") {
		t.Fatalf("الحكم: %q", p2.Verdict)
	}
}

// القيد الصارم: الخطة بتقرا بس، ومفيش فيها أي كتابة أو نقل.
func TestSpacePlanNeverWritesOrMoves(t *testing.T) {
	b, err := os.ReadFile("spaceplan_1476.go")
	if err != nil {
		t.Fatalf("قراءة الملف: %v", err)
	}
	src := string(b)
	for _, bad := range []string{"os.Remove", "os.RemoveAll", "os.Rename", "MoveFile", "robocopy", "exec.Command"} {
		if strings.Contains(src, bad) {
			t.Fatalf("الخطة ممنوع فيها %s", bad)
		}
	}
	p := planWith(t, 5*planGB, map[string]int64{"usertemp": planGB}, map[string]bool{})
	for _, it := range p.Items {
		if it.Kind != "clean" && it.Kind != "system" {
			t.Fatalf("نوع بند غريب: %s", it.Kind)
		}
	}
	if !p.NeedsDecision {
		t.Fatal("C مش كفاية ولازم قرار المستخدم، مش نقل تلقائي")
	}
}

func TestSpacePlanRouteAndUI(t *testing.T) {
	mux := http.NewServeMux()
	registerSpacePlan(mux)
	code, body := guardedGet(t, mux, "/api/space/plan")
	if code != 200 {
		t.Fatalf("/api/space/plan رد %d", code)
	}
	for _, k := range []string{`"verdict"`, `"items"`, `"projectedFree"`, `"needsDecision"`, `"totalFreed"`} {
		if !strings.Contains(string(body), k) {
			t.Fatalf("الرد ناقص %s: %s", k, body)
		}
	}
	html := readUIFile(t, "index.html")
	for _, id := range []string{`id="bplan"`, `id="planlist"`, `id="planverdict"`} {
		if !strings.Contains(html, id) {
			t.Fatalf("الواجهة ناقصة %s", id)
		}
	}
	extra := readUIFile(t, "extra.js")
	if !strings.Contains(extra, "'/api/space/plan'") {
		t.Fatal("الخطة مش مربوطة بالواجهة")
	}
	if !strings.Contains(extra, "/api/clean/run") || !strings.Contains(extra, "Confirmed: true") {
		t.Fatal("التنفيذ مش مربوط بمسار التنظيف بالموافقة")
	}
	if !strings.Contains(extra, "مفيش رجوع") {
		t.Fatal("البند اللي مالوش رجوع لازم يتقال عليه")
	}
}

// المسار اللي مش موجود = صفر مقاس (اتأكدنا)، والمجلد الموجود بيتقاس فعلًا.
func TestSpacePlanMissingPathIsMeasuredZero(t *testing.T) {
	n, measured, partial, why := measureRoot1476("/tmp/definitely-not-here-1476")
	if !measured || n != 0 || partial || why != "" {
		t.Fatalf("مسار مش موجود لازم صفر مقاس: n=%d measured=%v partial=%v why=%q", n, measured, partial, why)
	}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/a.bin", make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	n2, measured2, _, why2 := measureRoot1476(dir)
	if !measured2 || n2 < 4096 {
		t.Fatalf("مجلد موجود لازم يتقاس: n=%d measured=%v why=%q", n2, measured2, why2)
	}
	if _, measured3, _, _ := measureRoot1476(""); measured3 {
		t.Fatal("من غير مسار مفيش قياس")
	}
}

// البند اللي مايتقاسش قبل التنفيذ (delivopt) مايمنعش الحكم على الباقي.
func TestSpacePlanExcludedItemDoesNotBlockVerdict(t *testing.T) {
	oldF, oldM := planFreeFn, planMeasure
	t.Cleanup(func() { planFreeFn, planMeasure = oldF, oldM })
	planFreeFn = func(letter string) (int64, int64, bool) { return 30 * planGB, 100 * planGB, true }
	planMeasure = func(it cleanItem) (int64, bool, bool, string) {
		if it.Special == "delivopt" {
			return 0, false, false, "بيتقاس وقت التنفيذ"
		}
		return 0, true, false, ""
	}
	p := buildSpacePlan1476()
	if !p.TotalOK {
		t.Fatalf("بند مستثنى مايمنعش totalOk: %+v", p)
	}
	if !p.Enough || p.NeedsDecision {
		t.Fatalf("30 جيجا فاضي لازم كفاية: %+v", p)
	}
	excluded := 0
	for _, it := range p.Items {
		if it.Excluded {
			excluded++
		}
	}
	if excluded != 1 {
		t.Fatalf("المفروض بند واحد مستثنى، طلع %d", excluded)
	}
}
