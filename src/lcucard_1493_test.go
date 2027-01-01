package main

// 1.4.94: الكارت بقى حكمًا وخطوة واحدة. الستّ حالات المطلوبة مغطّاة هنا،
// والكارت قراءة فقط: مفيش تنزيل ولا تثبيت ولا زرار تنفيذ.

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func cardSeams(build, ubr int, ssu string, esu esuInfo, free int64, freeOK bool) lcuCardSeams {
	return lcuCardSeams{
		ReadBuild: func() (int, int, bool) { return build, ubr, build > 0 },
		ReadSSU:   func() (string, bool) { return ssu, ssu != "" },
		ReadESU:   func() esuInfo { return esu },
		FreeC:     func() (int64, bool) { return free, freeOK },
		Now:       func() time.Time { return time.Date(2027, 1, 1, 19, 0, 0, 0, time.UTC) },
	}
}

func esuOn() esuInfo { return esuInfo{Measured: true, Licensed: true, Program: "ESU سنة ٢"} }

func kbs(steps []lcuStep) []string {
	out := make([]string, 0, len(steps))
	for _, s := range steps {
		out = append(out, s.KB)
	}
	return out
}

// الحالة ١: محدّث تمامًا.
func TestLCUState1Updated(t *testing.T) {
	c := lcuCardFor(cardSeams(19045, 7943, "10.0.19045.6200", esuOn(), 18<<30, true))
	if c.State != "updated" {
		t.Fatalf("لازم updated، طلع %q (%s)", c.State, c.Verdict)
	}
	if c.Verdict != "جهازك محدّث، مفيش حاجة تعملها." {
		t.Fatalf("الحكم غلط: %q", c.Verdict)
	}
	if len(c.Steps) != 0 {
		t.Fatalf("محدّث وفيه خطوات: %v", kbs(c.Steps))
	}
	if c.HasAction {
		t.Fatal("محدّث وفيه فعل حقيقي ، الزرار هيظهر وهو مش قادر يعمل حاجة")
	}
}

// الحالة ٢: ناقص SSU بس.
func TestLCUState2MissingSSU(t *testing.T) {
	c := lcuCardFor(cardSeams(19045, 7943, "10.0.19045.5000", esuOn(), 18<<30, true))
	if c.State != "needs-updates" {
		t.Fatalf("لازم needs-updates، طلع %q", c.State)
	}
	if got := kbs(c.Steps); len(got) != 1 || got[0] != "5062554" {
		t.Fatalf("ناقص SSU = KB5062554 بس، طلع %v", got)
	}
	if !strings.Contains(c.Verdict, "اللي ناقصك") || !strings.Contains(c.Verdict, "KB5062554") {
		t.Fatalf("الحكم لازم يسمّي الحزمة: %q", c.Verdict)
	}
	if !strings.Contains(c.Steps[0].URL, "catalog.update.microsoft.com") || !strings.Contains(c.Steps[0].URL, "KB5062554") {
		t.Fatalf("لينك الكتالوج غلط: %q", c.Steps[0].URL)
	}
	if c.Steps[0].What == "" {
		t.Fatal("مفيش سطر يقول الحزمة بتعمل إيه")
	}
}

// الحالة ٣: ناقص التجميعي بس (SSU كفاية).
func TestLCUState3MissingCumulative(t *testing.T) {
	c := lcuCardFor(cardSeams(19045, 7000, "10.0.19045.6200", esuOn(), 18<<30, true))
	if got := kbs(c.Steps); len(got) != 1 || got[0] != "5143583" {
		t.Fatalf("ناقص التجميعي = KB5143583 بس، طلع %v", got)
	}
	if !strings.Contains(c.Verdict, "KB5143583") {
		t.Fatalf("الحكم لازم يسمّي الحزمة: %q", c.Verdict)
	}
}

// الحالة ٤: ناقص الاتنين.
func TestLCUState4MissingBoth(t *testing.T) {
	c := lcuCardFor(cardSeams(19045, 5000, "10.0.19045.4000", esuOn(), 18<<30, true))
	got := kbs(c.Steps)
	if len(got) != 2 || got[0] != "5062554" || got[1] != "5143583" {
		t.Fatalf("الترتيب لازم 5062554 ثم 5143583، طلع %v", got)
	}
	if !strings.Contains(c.Verdict, "KB5062554 وبعده KB5143583") {
		t.Fatalf("الحكم لازم يقول الترتيب: %q", c.Verdict)
	}
}

// الحالة ٥: ESU مقفول.
func TestLCUState5ESUOff(t *testing.T) {
	c := lcuCardFor(cardSeams(19045, 5000, "10.0.19045.4000", esuInfo{Measured: true, Licensed: false}, 18<<30, true))
	if c.State != "esu-off" {
		t.Fatalf("لازم esu-off، طلع %q", c.State)
	}
	if !strings.Contains(c.Verdict, "ESU") || !strings.Contains(c.Verdict, "KB5062554") {
		t.Fatalf("الحكم لازم يذكر اللي ناقص وإن مفيش ترخيص: %q", c.Verdict)
	}
	if c.HasAction {
		t.Fatal("مفيش فعل حقيقي وفيه زرار")
	}
}

// الحالة ٦: قراية ناقصة.
func TestLCUState6Incomplete(t *testing.T) {
	c := lcuCardFor(cardSeams(0, 0, "", esuInfo{Measured: false, Err: "الخدمة مش متاحة"}, 0, false))
	if c.State != "incomplete" {
		t.Fatalf("لازم incomplete، طلع %q", c.State)
	}
	for _, want := range []string{"مش قادر أقرا", "بناء ويندوز", "Servicing Stack", "محتاج البرنامج يشتغل"} {
		if !strings.Contains(c.Verdict, want) {
			t.Fatalf("الحكم لازم يحتوي %q: %q", want, c.Verdict)
		}
	}
	if strings.Contains(strings.Join(c.Lines, "\n"), "بناء 0.0") {
		t.Fatal("طبعت صفرًا بدل «غير مقروء»")
	}
	if c.HasAction {
		t.Fatal("قراية ناقصة وفيه زرار تنفيذ")
	}
}

// المساحة مش كافية: تُقال صريحة ولا تُخفى.
func TestLCUCardNotEnoughSpaceSaid(t *testing.T) {
	c := lcuCardFor(cardSeams(19045, 5000, "10.0.19045.4000", esuOn(), 500<<20, true))
	if !c.EnoughKnown || c.Enough {
		t.Fatalf("نصف جيجا مش كفاية لحزمتين: known=%v enough=%v", c.EnoughKnown, c.Enough)
	}
	if !strings.Contains(strings.Join(c.Lines, "\n"), "مش كافية") {
		t.Fatal("لازم يقول إن المساحة مش كافية")
	}
}

// الزرار: مايظهرش غير لما يكون فيه فعل حقيقي، والكارت مالوش أي POST.
func TestLCUCardNoActionButtonAndReadOnly(t *testing.T) {
	mux := http.NewServeMux()
	registerLCUCard(mux)
	code, body := guardedGet(t, mux, "/api/lcu/card")
	if code != 200 {
		t.Fatalf("الكارت رد %d", code)
	}
	if !strings.Contains(string(body), `"hasAction":false`) {
		t.Fatalf("الرد لازم يقول hasAction=false: %s", string(body))
	}
}

func TestSSUFixPlanHidesButtonWhenNothingPending(t *testing.T) {
	mux := http.NewServeMux()
	registerSSUFix(mux)
	code, body := guardedGet(t, mux, "/api/ssu/fix/plan")
	if code != 200 {
		t.Fatalf("الخطة ردت %d", code)
	}
	if !strings.Contains(string(body), `"actionAvailable":`) {
		t.Fatalf("الخطة لازم تقول هل فيه فعل حقيقي: %s", string(body))
	}
}
