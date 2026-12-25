package main

// 1.4.80: إصلاحات رفض الـQA على أمر space — رقم واحد للسلة، ومفيش صفر كداب،
// وtop10 بعلامة صح وسبب، واختبار بيفشل لو البنود المش مقاسة اتقال عليها مقاس.

import (
	"encoding/json"
	"strings"
	"testing"
)

func injectPlan(free int64, sizes map[string]int64, unmeasured map[string]bool, freeOK bool) {
	oldF, oldM := planFreeFn, planMeasure
	letter := sysDriveLetter()
	planFreeFn = func(l string) (int64, int64, bool) {
		if l == letter {
			return free, 100 * planGB, freeOK
		}
		return 0, 0, false
	}
	planMeasure = func(it cleanItem) (int64, bool, bool, string) {
		if unmeasured[it.ID] {
			return 0, false, false, "مش مقاس في الاختبار"
		}
		return sizes[it.ID], true, false, ""
	}
	_ = oldF
	_ = oldM
}

// ١) السلة في الرد = بند السلة في الخطة بالحرف (مفيش سكان تاني).
func TestSpaceCmdRecycleMatchesPlanItem(t *testing.T) {
	oldF, oldM := planFreeFn, planMeasure
	t.Cleanup(func() { planFreeFn, planMeasure = oldF, oldM })
	injectPlan(5*planGB, map[string]int64{"recycle": 30 * planGB}, map[string]bool{}, true)
	r := buildSpaceCmdReply()
	var want int64
	var found bool
	for _, it := range r.Items {
		if it.ID == "recycle" {
			want, found = it.Bytes, true
		}
	}
	if !found {
		t.Fatal("مفيش بند سلة في الخطة")
	}
	if r.Recycle.Bytes != want {
		t.Fatalf("رقم السلة في الرد %d مش زي الخطة %d", r.Recycle.Bytes, want)
	}
}

// ٢) لما الفاضي على C مش مقاس، مفيش رقم في النص — ولا صفر.
func TestSpaceCmdTextHidesUnmeasuredNumber(t *testing.T) {
	oldF, oldM := planFreeFn, planMeasure
	t.Cleanup(func() { planFreeFn, planMeasure = oldF, oldM })
	injectPlan(0, map[string]int64{}, map[string]bool{}, false)
	r := buildSpaceCmdReply()
	txt := spaceCmdText(r)
	if !strings.Contains(txt, "مش مقاس") {
		t.Fatalf("لازم يقول مش مقاس: %q", txt)
	}
	head := txt
	if i := strings.Index(txt, " · {"); i > 0 {
		head = txt[:i]
	}
	if strings.Contains(head, "0 ") || strings.Contains(head, "بايت") || strings.Contains(head, "ميجا") || strings.Contains(head, "جيجا") {
		t.Fatalf("ممنوع أي رقم في السطر لما مش مقاس: %q", head)
	}
}

// ٣) top10: مجلد مقاس وصفر بايت يفضل مقاس، وفشل القراءة بياخد سبب.
func TestSpaceCmdTopFlagAndReason(t *testing.T) {
	items, why := topFromPayload(map[string]any{"items": []map[string]any{
		{"name": "فاضي", "bytes": int64(0), "partial": false},
		{"name": "كبير", "bytes": int64(5 << 30), "partial": true},
	}})
	if why != "" {
		t.Fatalf("مفيش سبب متوقع: %q", why)
	}
	if len(items) != 2 {
		t.Fatalf("عدد العناصر %d", len(items))
	}
	if !items[0].Measured || items[0].Bytes != 0 {
		t.Fatalf("مجلد مقاس بصفر لازم يفضل مقاس: %+v", items[0])
	}
	if !items[1].Partial {
		t.Fatalf("القياس الجزئي لازم يبان: %+v", items[1])
	}
	empty, why2 := topFromPayload(map[string]any{"items": []map[string]any{}, "why": "القرص مش متاح"})
	if len(empty) != 0 || why2 != "القرص مش متاح" {
		t.Fatalf("لازم سبب لما مفيش قراءة: %q", why2)
	}
	if _, w := topFromPayload(map[string]any{}); w == "" {
		t.Fatal("من غير سبب خالص لازم سبب افتراضي")
	}
}

// ٤) الثغرة اللي الـQA لقاها: لو كل بند اتقال عليه مقاس (والمش مقاس بصفر)،
// الاختبار لازم يفشل. هنا بنتأكد إن الرد بيفرّق بين الحالتين.
func TestSpaceCmdUnmeasuredNotZeroed(t *testing.T) {
	oldF, oldM := planFreeFn, planMeasure
	t.Cleanup(func() { planFreeFn, planMeasure = oldF, oldM })
	injectPlan(9*planGB, map[string]int64{"usertemp": 2 * planGB},
		map[string]bool{"recycle": true, "windowsold": true, "swdist": true, "wintemp": true}, true)
	r := buildSpaceCmdReply()
	notMeasured := 0
	for _, it := range r.Items {
		if !it.Measured {
			notMeasured++
			if it.Why == "" {
				t.Fatalf("%s: مش مقاس من غير سبب", it.ID)
			}
			if it.Executable {
				t.Fatalf("%s: مش مقاس ومكتوب عليه قابل للتنفيذ", it.ID)
			}
		}
	}
	if notMeasured == 0 {
		t.Fatal("الرد بيقول كل البنود مقاسة — ده بالظبط الغلط اللي الـQA لقاه")
	}
	if r.TotalMeasured {
		t.Fatal("مجموع فيه بنود مش مقاسة مايتقالش عليه مقاس")
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), `"measured":true,"bytes":0,"executable":true`) {
		t.Fatal("بند مش مقاس بيتقال عليه مقاس وقابل للتنفيذ")
	}
}
