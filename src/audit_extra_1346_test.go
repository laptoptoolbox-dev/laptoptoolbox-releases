package main

// 1.3.46: اختبارات انحدار للأعطال اللي اتصلحت في المسح.

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"unicode"
	"testing"
)

func callAPI(t *testing.T, mux *http.ServeMux, method, path string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader("{}"))
	req.RemoteAddr = "127.0.0.1:41234"
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	var m map[string]any
	json.Unmarshal(w.Body.Bytes(), &m)
	return m
}

// عيب: /api/backup/plan كان بيرجّع ok=false بحقل blocked بس، واللوحة بتقرا why،
// فالمستخدم كان بيشوف «مفيش رسالة».
func TestBackupPlanRefusalCarriesWhy(t *testing.T) {
	token = "testtoken"
	mux := newMux(8099)
	m := callAPI(t, mux, "GET", "/api/backup/plan")
	if ok, _ := m["ok"].(bool); ok {
		t.Skip("القرص التاني متاح في البيئة دي — مفيش رفض نختبره")
	}
	if why, _ := m["why"].(string); strings.TrimSpace(why) == "" {
		t.Fatalf("رفض الخطة من غير why: %v", m)
	}
}

// عيب: تاب الأمان كان بيرجّع ok=false من غير أي سبب على غير ويندوز.
func TestSecurityTabsExplainFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("الفحص ده بيخص غير ويندوز")
	}
	token = "testtoken"
	mux := newMux(8099)
	for _, p := range []string{"/api/sec", "/api/secupd", "/api/secadmin"} {
		m := callAPI(t, mux, "GET", p)
		if ok, _ := m["ok"].(bool); ok {
			t.Fatalf("%s ادّعى نجاح على غير ويندوز", p)
		}
		if why, _ := m["why"].(string); strings.TrimSpace(why) == "" {
			t.Fatalf("%s من غير سبب", p)
		}
	}
}

// عيب: أخطاء الفحص كانت بتوصل إنجليزي من ويندوز. دلوقتي عربي دايمًا.
func TestProbeErrorIsArabic(t *testing.T) {
	p := runPSOnce("disks", 2e9)
	if p.Err == "" {
		t.Skip("الفحص رجع بيانات في البيئة دي")
	}
	for _, r := range p.Err {
		if r < 0x0600 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			t.Fatalf("سبب الفحص فيه إنجليزي خام: %q", p.Err)
		}
	}
}

// محوّل الأخطاء: العربي بيفضل، والإنجليزي بيتحوّل لتصنيف عربي + الكود بتاعه.
// المهم: الكود ما يضيعش (ده اللي بيخلي السبب جنب القيمة وقابل للمطابقة).
func TestErrWhyKeepsArabicAndMapsEnglish(t *testing.T) {
	if got := errWhy(errors.New("مفيش قرص تاني")); got != "مفيش قرص تاني" {
		t.Fatalf("رسالتنا العربية اتغيّرت: %q", got)
	}
	cases := []struct{ in, want string }{
		{"exit status 1", "الأمر انتهى من غير نجاح (كود 1)"},
		{"exit status 5", "الأمر انتهى من غير نجاح (كود 5)"},
		{"open C:\\x: Access is denied.", "النظام رفض الصلاحية"},
		{"The process cannot access the file because it is being used by another process.", "الملف مستخدم من برنامج تاني"},
		{"Get-CimInstance : Not supported", "مش مدعوم على النسخة دي من ويندوز"},
		{"open C:\\x.txt: The system cannot find the file specified.", "الملف أو الأمر مش موجود"},
		{"i/o timeout", "الطلب اتأخر عن الوقت المحدد"},
	}
	for _, c := range cases {
		got := errWhy(errors.New(c.in))
		if got != c.want {
			t.Errorf("%q → %q، المتوقع %q", c.in, got, c.want)
		}
		for _, r := range got {
			if unicode.IsLetter(r) && r < 0x0600 {
				t.Errorf("%q → %q فيها حروف إنجليزية", c.in, got)
				break
			}
		}
	}
	// كود ويندوز بيفضل ظاهر.
	if got := errWhy(errors.New("open file: Access is denied. (0x80070005)")); !strings.Contains(got, "0x80070005") {
		t.Errorf("كود الخطأ ضاع: %q", got)
	}
}
