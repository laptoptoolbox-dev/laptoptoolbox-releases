package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 1) إعدادات الشبكة: مهلة هيدرز ٣٠ ثانية ومهلة خمول ٦٠ ثانية. قبل كده كان
// عميل بمهلة ٣٠ دقيقة بس، فاتصال معلّق كان بيسكت البرنامج نص ساعة.
func TestLCUHTTPTimeoutsConfigured(t *testing.T) {
	cl := lcuHTTPClient()
	tr, ok := cl.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("العميل مش بترانسبورت مضبوط: %T", cl.Transport)
	}
	if tr.ResponseHeaderTimeout != 30*time.Second {
		t.Fatalf("مهلة الهيدرز %v مش 30 ثانية", tr.ResponseHeaderTimeout)
	}
	if lcuIdleLimit != 60*time.Second {
		t.Fatalf("مهلة الخمول %v مش 60 ثانية", lcuIdleLimit)
	}
	// 1.4.38: مفيش مهلة كلية — تنزيل جيجا على نت بطيء مش يتقطع.
	if cl.Timeout != 0 {
		t.Fatalf("لسه فيه مهلة كلية %v — هتقطع تنزيل بطيء", cl.Timeout)
	}
}

// 2) اتصال بيبعت هيدرز وبعدها بيسكت: التنزيل بيفشل بسبب واضح بدل ما يعلّق.
func TestLCUStalledDownloadFailsWithReason(t *testing.T) {
	oldIdle := lcuIdleLimit
	lcuIdleLimit = 300 * time.Millisecond
	defer func() { lcuIdleLimit = oldIdle }()

	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Length", "1048576")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		time.Sleep(2 * time.Second) // بيسكت من غير أي بايت
	}))
	defer srv.Close()

	oldClient := lcuHTTPClient
	lcuHTTPClient = func() *http.Client { return srv.Client() }
	defer func() { lcuHTTPClient = oldClient }()

	path := filepath.Join(t.TempDir(), "x.msu")
	_, err := lcuDownloadOnce(srv.URL, path, 1048576)
	if err == nil {
		t.Fatal("تنزيل واقف عدّى من غير فشل")
	}
	if !strings.Contains(err.Error(), "واقف") {
		t.Fatalf("السبب مش واضح: %v", err)
	}
}

// 3) محاولة واحدة أوتوماتيك: أول اتصال بيعلّق، التاني بينجح.
func TestLCUDownloadRetriesOnce(t *testing.T) {
	oldIdle := lcuIdleLimit
	lcuIdleLimit = 250 * time.Millisecond
	defer func() { lcuIdleLimit = oldIdle }()

	var hits int32
	body := strings.Repeat("a", 4096)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&hits, 1)
		if n == 1 {
			w.Header().Set("Content-Length", "1048576")
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			time.Sleep(2 * time.Second) // أول محاولة بتعلّق
			return
		}
		w.Header().Set("Content-Length", "4096")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	oldClient := lcuHTTPClient
	lcuHTTPClient = func() *http.Client { return srv.Client() }
	defer func() { lcuHTTPClient = oldClient }()

	path := filepath.Join(t.TempDir(), "x.msu")
	got, err := lcuDownload(srv.URL, path, 4096)
	if err != nil {
		t.Fatalf("المحاولة التانية مانجحتش: %v", err)
	}
	if got != 4096 {
		t.Fatalf("نزّل %d بايت بدل 4096", got)
	}
	if atomic.LoadInt32(&hits) != 2 {
		t.Fatalf("عدد المحاولات %d مش 2", hits)
	}
	if b, _ := os.ReadFile(path); len(b) != 4096 {
		t.Fatalf("الملف الناتج %d بايت", len(b))
	}
	// والسبب اتكتب في الحالة عشان يبان في lcu-progress.
	if st := lcuSnapshot(); st.Why != "" && !strings.Contains(st.Why, "متعلّق") {
		t.Fatalf("سبب غريب في الحالة: %q", st.Why)
	}
}

// 4) والسبب بيظهر في lcu-progress نفسه، مش في السجل بس.
func TestLCUReasonVisibleInProgress(t *testing.T) {
	lcuSet(func(s *lcuState) {
		*s = lcuState{Phase: "download", KB: "5143583", Why: "الاتصال بمايكروسوفت متعلّق — هنجرب تاني"}
	})
	defer lcuSet(func(s *lcuState) { *s = lcuState{Phase: "idle"} })
	p := lcuProgressPayload()
	why, _ := p["why"].(string)
	if !strings.Contains(why, "متعلّق") {
		t.Fatalf("lcu-progress مش بيطلّع السبب: %v", p["why"])
	}
}
