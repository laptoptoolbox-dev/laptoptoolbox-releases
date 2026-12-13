package main

// اختبار كل التابات: أي مسار API بتناديه الواجهة لازم يكون له معالج في السيرفر،
// وأي panic في أي معالج لازم يرجع رسالة عربية بدل ما الاتصال يتقطع.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestEveryUIPathIsRegistered(t *testing.T) {
	var goSrc strings.Builder
	files, gerr := filepath.Glob("*.go")
	if gerr != nil {
		t.Fatal(gerr)
	}
	for _, f := range files {
		if b, e := os.ReadFile(f); e == nil {
			goSrc.Write(b)
		}
	}
	src := goSrc.String()
	re := regexp.MustCompile(`/api/[A-Za-z0-9/_.-]+`)
	seen := map[string]bool{}
	for _, f := range []string{"ui/app.js", "ui/extra.js", "ui/remote.js", "ui/index.html", "ui/remote.html"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("مش قادر أقرا %s: %v", f, err)
		}
		for _, p := range re.FindAllString(string(b), -1) {
			seen[strings.SplitN(p, "?", 2)[0]] = true
		}
	}
	if len(seen) < 20 {
		t.Fatalf("المسارات اللي اتقرت قليلة (%d) — الاختبار مش بيقرا الواجهة صح", len(seen))
	}
	for p := range seen {
		if !strings.Contains(src, `"`+p+`"`) {
			t.Errorf("الواجهة بتنادي %s ومفيش معالج ليه في السيرفر", p)
		}
	}
}

func TestGuardTurnsPanicIntoArabicError(t *testing.T) {
	withDataDir(t)
	h := recoverPanic(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]int
		m["x"] = 1
	})
	req := httptest.NewRequest("POST", "/api/accel", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code != 200 {
		t.Fatalf("كود الرد %d، المفروض 200 مع رسالة خطأ", rec.Code)
	}
	var j map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil {
		t.Fatalf("الرد مش JSON: %q", rec.Body.String())
	}
	if j["ok"] != false {
		t.Fatalf("المفروض ok=false، الرد: %v", j)
	}
	why, _ := j["why"].(string)
	if !strings.Contains(why, "خطأ") || strings.Contains(why, "Failed to fetch") {
		t.Fatalf("الرسالة مش عربية مفهومة: %q", why)
	}
}
