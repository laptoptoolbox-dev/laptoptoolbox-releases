package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestShellStateHonest: الهيكل العام بياخد الإصدار واسم الجهاز، وأي رقم مش مقيس بيقول سببه.
func TestShellStateHonest(t *testing.T) {
	st := shellState(time.Now())
	if st["version"] != version {
		t.Fatalf("الإصدار %v مش %s", st["version"], version)
	}
	if v, _ := st["host"].(string); v == "" {
		t.Fatalf("مفيش اسم جهاز ولا سبب: %v", st)
	}
	if _, ok := st["freeC"]; !ok {
		if why, _ := st["freeWhy"].(string); why == "" {
			t.Fatalf("مساحة C: ناقصة من غير سبب")
		}
	}
	sess, ok := st["sess"].(map[string]any)
	if !ok {
		t.Fatalf("مفيش حالة جلسة")
	}
	if _, isBool := sess["active"].(bool); !isBool {
		t.Fatalf("حالة الجلسة مش واضحة: %v", sess)
	}
}

// TestShellEndpointServes: المسار بيرد فعلًا على نفس المسار اللي الواجهة بتناديه.
func TestShellEndpointServes(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/shell", nil)
	w := httptest.NewRecorder()
	shellHandler(w, r)
	if w.Code != 200 {
		t.Fatalf("المسار رد %d", w.Code)
	}
	body := w.Body.String()
	for _, k := range []string{"version", "sess"} {
		if !strings.Contains(body, k) {
			t.Fatalf("الرد ناقص %q: %s", k, body)
		}
	}
	if !strings.Contains(body, version) {
		t.Fatalf("الرد مش فيه الإصدار %s: %s", version, body)
	}
}
