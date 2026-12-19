package main

// 1.4.0: المساحة في اللوحة + حكم واضح على كل موديل محلي.

import (
	"os"
	"strings"
	"testing"
)

func TestSpaceTopIsInThePanel(t *testing.T) {
	sp := readFileT(t, "space.go")
	if !strings.Contains(sp, `"/api/space/top"`) {
		t.Fatal("مفيش مسار لأكبر المجلدات في اللوحة")
	}
	html := readFileT(t, "ui/index.html")
	if !strings.Contains(html, `id="bspTop"`) || !strings.Contains(html, `id="sptop"`) {
		t.Fatal("مفيش زر ولا مكان للعرض في تاب المساحة")
	}
	js := readFileT(t, "ui/app.js")
	if !strings.Contains(js, "api/space/top") {
		t.Fatal("الزر مش موصول بالمسار")
	}
	if !strings.Contains(js, "قراءة فقط، مفيش أي حذف من هنا") {
		t.Fatal("مفيش تصريح واضح إنه قراءة فقط")
	}
}

func TestModelSizeFromName(t *testing.T) {
	cases := map[string]float64{
		"qwen2.5-3b-instruct": 3,
		"llama-3.2-1b":        1,
		"mistral-7b-instruct": 7,
		"gemma-2-27b-it":      27,
		"phi-3.5-mini":        0,
		"deepseek-r1:14b":     14,
		"qwen2.5-coder-1.5b":  1.5,
		"Meta-Llama-3-8B-Q4":  8,
	}
	for id, want := range cases {
		got, ok := aiModelSizeB(id)
		if want == 0 {
			if ok {
				t.Fatalf("%s: المفروض مفيش حجم، جاب %v", id, got)
			}
			continue
		}
		if !ok || got != want {
			t.Fatalf("%s: جاب %v (%v)، المفروض %v", id, got, ok, want)
		}
	}
}

func TestModelsAreJudgedAgainstTheMachine(t *testing.T) {
	gb := float64(1024 * 1024 * 1024)
	budget := aiBudgetGB(int64(8*gb), int64(gb/4), int64(14*gb), true)
	if budget <= 0 || budget > 1 {
		t.Fatalf("ميزانية جهاز صغير ممتلئ غلط: %v", budget)
	}
	models := []map[string]any{
		{"id": "qwen2.5-3b-instruct"},
		{"id": "llama-3.1-70b"},
		{"id": "unknown-model"},
	}
	out, note := aiAnnotateModels(models, budget)
	if out[0]["fits"] != false {
		t.Fatal("موديل ٣B اتقال إنه بيسع على جهاز فاضي رامه ربع جيجا")
	}
	if out[2]["est"] != false {
		t.Fatal("موديل بلا حجم في اسمه اتقال عنه رقم")
	}
	if note == "" || !strings.Contains(note, "مفيش موديل") {
		t.Fatalf("مفيش تحذير لما مفيش موديل بيسع: %q", note)
	}
	// جهاز كبير: ٨B بيسع، و٧٠B لأ — ٧٠B محتاج حوالي ٥٣ جيجا رام فعلًا.
	big := aiBudgetGB(int64(64*gb), int64(40*gb), int64(200*gb), true)
	out2, _ := aiAnnotateModels([]map[string]any{{"id": "llama-3.1-8b"}, {"id": "llama-3.1-70b"}}, big)
	if out2[0]["fits"] != true {
		t.Fatal("8B مش مناسب على جهاز 64 جيجا رام؟")
	}
	if out2[1]["fits"] != false {
		t.Fatal("70B اتقال إنه بيسع في ٣٦ جيجا ميزانية — رقم مش صادق")
	}
	// وموديل مناسب فعلًا = مفيش تحذير.
	_, note3 := aiAnnotateModels([]map[string]any{{"id": "llama-3.1-8b"}}, big)
	if note3 != "" {
		t.Fatalf("تحذير زيادة والجهاز بيسع: %q", note3)
	}
}

func TestModelNumbersSayTheyAreEstimates(t *testing.T) {
	ai := readFileT(t, "ai.go")
	if !strings.Contains(ai, "تقدير من الاسم") {
		t.Fatal("الرد مش بيقول إن الحجم تقدير من الاسم")
	}
	js := readFileT(t, "ui/app.js")
	if !strings.Contains(js, "الحجم مش معروف") {
		t.Fatal("الواجهة مش بتقول لما الحجم مش معروف")
	}
}

func TestNoModelIsDownloaded(t *testing.T) {
	ai := readFileT(t, "ai.go")
	for _, banned := range []string{"download", "/api/pull", "CreateProcess"} {
		if strings.Contains(strings.ToLower(ai), banned) {
			t.Fatalf("المحرك المحلي فيه مسار تنزيل: %s", banned)
		}
	}
	if _, err := os.Stat("ai.go"); err != nil {
		t.Fatal(err)
	}
}
