package main

// 1.4.73: قرار الخطوة الجاية — كل فرع مقاس ومُختبر.

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestNextStepWindowsUpdateFirst(t *testing.T) {
	// SSU قديم + مساحة ناقصة: الأولوية للتحديث، لأنه هو اللي بيسقط التثبيت.
	s := decideNextStep(nextStepInput{
		SSUMeasured: true, SSUVersion: "10.0.19044.6000", SSURequired: "19044.6088",
		SpaceMeasure: true, FreeBytes: 10 << 30, MoveableB: 1 << 30, NeededBytes: 25 << 30,
	})
	if s.ID != "windows-update" {
		t.Fatalf("لازم windows-update، طلع %q", s.ID)
	}
	if !strings.Contains(s.Why, "19044.6088") {
		t.Fatalf("السبب لازم يحمل الرقم المطلوب: %q", s.Why)
	}
}

func TestNextStepFreeSpaceWhenSSUFine(t *testing.T) {
	s := decideNextStep(nextStepInput{
		SSUMeasured: true, SSUVersion: "10.0.19044.6088", SSURequired: "19044.6088",
		SpaceMeasure: true, FreeBytes: 13 << 30, MoveableB: 5 << 30, NeededBytes: 25 << 30,
	})
	if s.ID != "free-space" {
		t.Fatalf("لازم free-space، طلع %q (%s)", s.ID, s.Why)
	}
	// 13 + 5 = 18، والناقص 7 جيجا.
	if !strings.Contains(s.Why, "7") {
		t.Fatalf("السبب لازم يقول الناقص: %q", s.Why)
	}
}

func TestNextStepInstallWhenEverythingFits(t *testing.T) {
	s := decideNextStep(nextStepInput{
		SSUMeasured: true, SSUVersion: "10.0.19045.7000", SSURequired: "19044.6088",
		SpaceMeasure: true, FreeBytes: 26 << 30, MoveableB: 0, NeededBytes: 25 << 30,
	})
	if s.ID != "install" || s.Percent != 100 {
		t.Fatalf("لازم install بنسبة 100، طلع %q %d", s.ID, s.Percent)
	}
}

func TestNextStepNeverGuesses(t *testing.T) {
	s := decideNextStep(nextStepInput{})
	if s.ID != "none" || s.Percent != 0 {
		t.Fatalf("من غير قياس لازم none، طلع %q %d", s.ID, s.Percent)
	}
	if s.Why == "" {
		t.Fatal("حتى حالة «مش مقاس» لازم تتشرح")
	}
	// مساحة مقاسة بس الـSSU مش مقاس: مفيش «جاهز» ولا 100% — محتاج قراءة نسخة التحديث.
	s2 := decideNextStep(nextStepInput{SpaceMeasure: true, FreeBytes: 30 << 30, NeededBytes: 25 << 30})
	if s2.ID != "ssu-read" {
		t.Fatalf("SSU مش مقاس لازم ssu-read، طلع %q", s2.ID)
	}
	if s2.Percent != 0 {
		t.Fatalf("من غير قراءة SSU مفيش نسبة، طلع %d", s2.Percent)
	}
	if !strings.Contains(s2.Title, "نسخة التحديث") {
		t.Fatalf("العنوان لازم يقول محتاج قراءة نسخة التحديث: %q", s2.Title)
	}
}

func TestSpaceReportCarriesNextStep(t *testing.T) {
	old := dataDirPath()
	setDataDir(t.TempDir())
	defer setDataDir(old)
	r, err := writeSpaceReport1469()
	if err != nil {
		t.Fatalf("كتابة التقرير: %v", err)
	}
	if r.NextStep.ID == "" {
		t.Fatal("التقرير مالوش خطوة جاية")
	}
	b, _ := os.ReadFile(spaceReportPath())
	if !strings.Contains(string(b), `"next_step"`) {
		t.Fatalf("الملف مش فيه next_step: %s", string(b))
	}
}

func TestNextStepRouteAndUIBinding(t *testing.T) {
	mux := http.NewServeMux()
	registerNextStep(mux)
	code, body := guardedGet(t, mux, "/api/nextstep")
	if code != 200 {
		t.Fatalf("/api/nextstep رد %d", code)
	}
	if !strings.Contains(string(body), `"id"`) || !strings.Contains(string(body), `"why"`) {
		t.Fatalf("الرد لازم يحمل القرار وسببه: %s", string(body))
	}
	html := readUIFile(t, "index.html")
	if !strings.Contains(html, `id="nextstep"`) {
		t.Fatal("مفيش مكان للقرار في اللوحة")
	}
	extra := readUIFile(t, "extra.js")
	if !strings.Contains(extra, "'/api/nextstep'") || !strings.Contains(extra, "window.nextStepLoad") {
		t.Fatal("القرار مش مربوط بالواجهة")
	}
	if !strings.Contains(readUIFile(t, "app.js"), "window.nextStepLoad") {
		t.Fatal("فتح تاب التسطيب مش بينادي تحديث القرار")
	}
}
