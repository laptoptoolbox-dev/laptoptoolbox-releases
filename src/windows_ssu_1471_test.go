//go:build windows

package main

// 1.4.71: قراءة الـSSU على ويندوز حقيقي — الفحص لازم يشتغل فعلًا على الجهاز،
// مش يعدّي وهو مش قادر يقرا.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestWindowsInstallReadersSSURead(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	v, ok := ssuCurrent()
	if !ok {
		t.Fatal("مش قادر أقرا نسخة الـServicing Stack من الريجستري على ويندوز")
	}
	b, rev, parsed := parseSSU(v)
	if !parsed || b == 0 || rev == 0 {
		t.Fatalf("نسخة الـSSU مش مفهومة: %q", v)
	}
	gateOK, why, got := ssuGate(lcuDefaultKB)
	if got != v {
		t.Fatalf("البوابة قرأت %q والقراءة المباشرة %q", got, v)
	}
	if !gateOK {
		t.Fatalf("البوابة وقفت التثبيت على جهاز حديث: %s", why)
	}
	t.Logf("REAL-WINDOWS ssu ok version=%s build=%d revision=%d gate=pass", v, b, rev)
}

// 1.4.72: المسارات نفسها على ويندوز حقيقي — قراءة الحالة، وزرار الفتح بيرد.
func TestWindowsInstallReadersSSUApi(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	mux := http.NewServeMux()
	registerSSU(mux)
	code, body := guardedGet(t, mux, "/api/ssu")
	if code != 200 {
		t.Fatalf("/api/ssu رد %d", code)
	}
	var st map[string]any
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatalf("رد /api/ssu مش JSON: %v", err)
	}
	if st["measured"] != true {
		t.Fatalf("القراءة مش مقاسة على ويندوز: %s", string(body))
	}
	if st["requirementKnown"] != true {
		t.Fatalf("الحزمة الافتراضية لازم يكون لها رقم شرط: %s", string(body))
	}
	needs, _ := st["needsWindowsUpdate"].(bool)
	t.Logf("SSU-API ssu=%v required=%v needs=%v", st["ssu"], st["required"], needs)

	// الزرار: POST لازم يرد JSON بحقل ok (فتح الإعدادات نفسه بيعتمد على جلسة سطح مكتب).
	r := httptest.NewRequest("POST", "/api/windows/update-settings", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("زرار Windows Update رد %d", w.Code)
	}
	var btn map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &btn); err != nil {
		t.Fatalf("رد الزرار مش JSON: %v", err)
	}
	if _, ok := btn["ok"]; !ok {
		t.Fatalf("رد الزرار مالوش ok: %s", w.Body.String())
	}
	t.Logf("REAL-WINDOWS ssu-button ok=%v why=%v", btn["ok"], btn["why"])
}

// 1.4.73: القرار لازم يطلع على ويندوز حقيقي، ومتسق مع الأرقام المقاسة.
func TestWindowsInstallReadersNextStep(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	old := dataDirPath()
	setDataDir(t.TempDir())
	defer setDataDir(old)
	if _, err := writeSpaceReport1469(); err != nil {
		t.Fatalf("تقرير المساحة: %v", err)
	}
	mux := http.NewServeMux()
	registerNextStep(mux)
	code, body := guardedGet(t, mux, "/api/nextstep")
	if code != 200 {
		t.Fatalf("/api/nextstep رد %d", code)
	}
	var ns map[string]any
	if err := json.Unmarshal(body, &ns); err != nil {
		t.Fatalf("رد القرار مش JSON: %v", err)
	}
	id, _ := ns["id"].(string)
	switch id {
	case "windows-update", "free-space", "install", "none":
	default:
		t.Fatalf("قرار مش معروف: %q", id)
	}
	if why, _ := ns["why"].(string); why == "" {
		t.Fatal("القرار من غير سبب مكتوب")
	}
	t.Logf("REAL-WINDOWS next-step id=%s percent=%v title=%v", id, ns["percent"], ns["title"])
}

// 1.4.74: المسار الرسمي لتحديث ويندوز على ويندوز حقيقي — قراءة بس.
func TestWindowsInstallReadersWindowsUpdateState(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	mux := http.NewServeMux()
	registerWindowsUpdate(mux)
	code, body := guardedGet(t, mux, "/api/windows-update/state")
	if code != 200 {
		t.Fatalf("state رد %d", code)
	}
	var st map[string]any
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatalf("الرد مش JSON: %v", err)
	}
	measured, _ := st["measured"].(bool)
	t.Logf("REAL-WINDOWS wu-state measured=%v service=%v pending=%v eula=%v err=%v", measured, st["service"], st["pending"], st["eula"], st["err"])
	if !measured {
		if s, _ := st["err"].(string); s == "" {
			t.Fatalf("قراءة فاشلة من غير سبب مكتوب: %s", string(body))
		}
	}
	r := httptest.NewRequest("POST", "/api/windows-update/install", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("من غير تأكيد لازم 400، رد %d", w.Code)
	}
}

// 1.4.76: خطة التفضية على ويندوز حقيقي — قراءة بس، والأرقام بتتسجل زي ما هي.
func TestWindowsInstallReadersSpacePlan(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	mux := http.NewServeMux()
	registerSpacePlan(mux)
	code, body := guardedGet(t, mux, "/api/space/plan")
	if code != 200 {
		t.Fatalf("space/plan رد %d", code)
	}
	var p spacePlan
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("الرد مش JSON: %v", err)
	}
	t.Logf("REAL-WINDOWS space-plan freeC=%d freeCok=%v items=%d totalFreed=%d totalOk=%v projected=%d enough=%v short=%d decision=%v",
		p.FreeC, p.FreeCOK, len(p.Items), p.TotalFreed, p.TotalOK, p.Projected, p.Enough, p.Short, p.NeedsDecision)
	for _, it := range p.Items {
		t.Logf("REAL-WINDOWS plan-item id=%s bytes=%d measured=%v after=%d ok=%v reversible=%v",
			it.ID, it.Bytes, it.Measured, it.After, it.AfterOK, it.Reversible)
	}
	if len(p.Items) == 0 {
		t.Fatal("الخطة فاضية")
	}
	if !p.FreeCOK {
		t.Fatal("مفيش قراءة فاضي على C على ويندوز")
	}
	if p.Verdict == "" {
		t.Fatal("مفيش حكم مكتوب")
	}
}

// 1.4.80: أمر space على ويندوز حقيقي — نفس المسار اللي القناة بتنفّذه.
func TestWindowsInstallReadersSpaceCmd(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	r := buildSpaceCmdReply()
	js := spaceCmdJSON(r)
	t.Logf("REAL-WINDOWS space-cmd %s", js)
	if !r.FreeCMeasured {
		t.Fatalf("مفيش قراءة فاضي على %s: %s", r.Drive, js)
	}
	if len(r.Items) == 0 {
		t.Fatalf("مفيش بنود: %s", js)
	}
	if r.Recycle.Drive != r.Drive {
		t.Fatalf("السلة على %s والحكم على %s", r.Recycle.Drive, r.Drive)
	}
	// السلة في الرد = بند السلة في الخطة.
	for _, it := range r.Items {
		if it.ID == "recycle" && it.Bytes != r.Recycle.Bytes {
			t.Fatalf("رقمين للسلة: بند=%d رد=%d", it.Bytes, r.Recycle.Bytes)
		}
	}
	t.Logf("REAL-WINDOWS space-cmd-text %s", spaceCmdText(r)[:minInt(len(spaceCmdText(r)), 120)])
}

// 1.4.81: خطوات التفضية على ويندوز حقيقي — قياس بس، مفيش تنفيذ.
func TestWindowsInstallReadersReclaimList(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	mux := http.NewServeMux()
	registerReclaim(mux)
	code, body := guardedGet(t, mux, "/api/reclaim/list")
	if code != 200 {
		t.Fatalf("reclaim/list رد %d", code)
	}
	var out struct {
		Drive string          `json:"drive"`
		Items []reclaimAction `json:"items"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("الرد مش JSON: %v", err)
	}
	for _, it := range out.Items {
		t.Logf("REAL-WINDOWS reclaim id=%s bytes=%d measured=%v reboot=%v writesD=%v why=%q",
			it.ID, it.Bytes, it.Measured, it.NeedsReboot, it.WritesD, it.MeasureWhy)
	}
	if len(out.Items) != 3 {
		t.Fatalf("لازم 3 خطوات، طلع %d", len(out.Items))
	}
	// 1.4.82: قياس ملف الترحيل من ويندوز نفسه — الحالتين لازم يتقالوا صح.
	n, why, ok := pagefileSizeNow()
	if ok {
		t.Logf("REAL-WINDOWS pagefile allocated=%d", n)
		if n <= 0 {
			t.Fatalf("قياس ملف الترحيل %d مش معقول", n)
		}
	} else {
		t.Logf("REAL-WINDOWS pagefile none why=%q", why)
		if why == "" && n != 0 {
			t.Fatalf("قياس فاشل من غير سبب: n=%d why=%q", n, why)
		}
	}
}
