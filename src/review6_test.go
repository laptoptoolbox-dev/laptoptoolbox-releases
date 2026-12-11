package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func guardedGet(t *testing.T, mux *http.ServeMux, path string) (int, []byte) {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w.Code, w.Body.Bytes()
}

// 1.3.1: المهل بقت كبيرة، والميزانية الكلية موجودة.
// 1.3.14: التصميم اتغيّر بقرار: الميزانية الكلية ٩٠ ثانية، والفحص بيرد بأول
// نتيجة جزئية في خلال ٢٠ ثانية ويكمّل في الخلفية. عشان كده الشرط القديم
// «الميزانية أكبر من مهلة قياس واحد» مابقاش هو الضمانة؛ الضمانة الجديدة إن
// الرد الجزئي بييجي قبل ما الميزانية تخلص، وإن مهلة القياس بقت محدودة بالمتبقي
// من الميزانية في collect().
func TestCheckTimeoutIsLarge(t *testing.T) {
	if psCheckTimeout < 60*time.Second {
		t.Fatalf("مهلة القياس صغيرة: %v", psCheckTimeout)
	}
	if checkTimeout("physical") > psCheckTimeout {
		t.Fatal("مهلة صحة القرص أكبر من العامة")
	}
	if scanBudget != 90*time.Second {
		t.Fatalf("الميزانية الكلية لازم تكون ٩٠ ثانية، هي %v", scanBudget)
	}
	if scanFirstPartial >= scanBudget {
		t.Fatalf("الرد الجزئي (%v) لازم ييجي قبل نهاية الميزانية (%v)", scanFirstPartial, scanBudget)
	}
}

// 1.3.1: «انتهت المهلة» و«مش مدعوم» نصوص مختلفة.
func TestProbeReasonDistinguishes(t *testing.T) {
	to := probeReason(Probe{TimedOut: true, Err: "انتهت المهلة: القياس أخد أكتر من 180 ثانية واتوقف"})
	if !strings.Contains(to, "انتهت المهلة") || strings.Contains(to, "مش مدعوم") {
		t.Fatalf("نص المهلة غلط: %q", to)
	}
	uns := probeReason(Probe{Unsupported: true, Err: "مش مدعوم على النسخة دي من ويندوز: x"})
	if !strings.Contains(uns, "مش مدعوم") {
		t.Fatalf("نص عدم الدعم غلط: %q", uns)
	}
}

// 1.3.1: عنوان التحديث الافتراضي بيتقرا، وإعدادات المستخدم بتغلبه.
func TestUpdateManifestURLPrefersConfig(t *testing.T) {
	old := appCfg
	t.Cleanup(func() { appCfg = old })
	oldDef := defaultUpdateManifest
	t.Cleanup(func() { defaultUpdateManifest = oldDef })
	defaultUpdateManifest = "https://default.example/m.json"
	appCfg.UpdateManifest = ""
	if got := updateManifestURL(); got != defaultUpdateManifest {
		t.Fatalf("الافتراضي مش مستخدم: %q", got)
	}
	appCfg.UpdateManifest = "https://mine.example/m.json"
	if got := updateManifestURL(); got != appCfg.UpdateManifest {
		t.Fatalf("إعدادات المستخدم مش مغلبة: %q", got)
	}
}

// 1.3.1: مانيفست مش موجود (404) = فشل هادي برسالة، من غير تعليق.
func TestUpdateCheckQuietOn404(t *testing.T) {
	withDataDir(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	oldDef := defaultUpdateManifest
	defaultUpdateManifest = srv.URL + "/manifest.json"
	t.Cleanup(func() { defaultUpdateManifest = oldDef })
	mux := http.NewServeMux()
	registerUpdate(mux)
	start := time.Now()
	code, body := guardedGet(t, mux, "/api/update/check")
	if code != 200 {
		t.Fatalf("code=%d", code)
	}
	var res map[string]any
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("رد مش JSON: %v — %s", err, string(body))
	}
	if res["ok"] != false || res["why"] == "" || res["why"] == nil {
		t.Fatalf("لازم فشل برسالة واضحة: %v", res)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("الفحص علّق")
	}
}

// 1.3.1: تاب السجل بيعرض النسخة وعنوان التحديث.
func TestLogShowsVersionAndUpdateURL(t *testing.T) {
	withDataDir(t)
	oldDef := defaultUpdateManifest
	defaultUpdateManifest = "https://updates.example/ltb/manifest.json"
	t.Cleanup(func() { defaultUpdateManifest = oldDef })
	mux := http.NewServeMux()
	registerLog(mux)
	code, body := guardedGet(t, mux, "/api/log")
	if code != 200 {
		t.Fatalf("code=%d", code)
	}
	var lines []string
	if err := json.Unmarshal(body, &lines); err != nil {
		t.Fatalf("رد مش JSON: %v", err)
	}
	// 1.3.47: الرابط نفسه مش بيتعرض (نص إنجليزي)، بس السطر بيقول إن العنوان مضبوط.
	if len(lines) < 2 || !strings.Contains(lines[0], version) || !strings.Contains(lines[1], "مضبوط") {
		t.Fatalf("السطرين الأولانيين غلط: %v", lines)
	}
	if strings.Contains(lines[1], "https://") {
		t.Fatalf("رابط إنجليزي ظاهر في تاب السجل: %q", lines[1])
	}
}

// 1.3.1: تقدّم الفحص بيقول اسم القياس اللي شغال دلوقتي.
func TestScanProgressEndpoint(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/scan/progress", guard(func(w http.ResponseWriter, r *http.Request) {
		running, done, total, elapsed := progressSnapshot()
		js(w, map[string]any{"running": running, "done": done, "total": total, "elapsed": elapsed})
	}))
	scanMu.Lock()
	scanRunning, scanTotal, scanStart = map[string]bool{"mem": true}, 8, time.Now()
	scanMu.Unlock()
	t.Cleanup(func() {
		scanMu.Lock()
		scanRunning, scanTotal = map[string]bool{}, 0
		scanMu.Unlock()
	})
	code, body := guardedGet(t, mux, "/api/scan/progress")
	if code != 200 {
		t.Fatalf("code=%d", code)
	}
	var res struct {
		Running []string `json:"running"`
		Done    int      `json:"done"`
		Total   int      `json:"total"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("رد مش JSON: %v", err)
	}
	if len(res.Running) != 1 || res.Running[0] != "الذاكرة" || res.Total != 8 || res.Done != 7 {
		t.Fatalf("التقدم غلط: %+v", res)
	}
}
