package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestRequestExitSendsSecretInHeader(t *testing.T) {
	var gotHeader, gotURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-LTB-Secret")
		gotURL = r.URL.String()
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "nonce": "n1", "pid": 4242, "exe": `C:\a\LaptopToolbox.exe`})
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	in := &instInfo{Port: port, Secret: "s3cr3t", Pid: 4242, Nonce: "n1", Exe: `C:\a\LaptopToolbox.exe`}
	if err := requestExit(in); err != nil {
		t.Fatalf("طلب الخروج فشل: %v", err)
	}
	if gotHeader != "s3cr3t" {
		t.Fatalf("السر مش في الهيدر: %q", gotHeader)
	}
	if strings.Contains(gotURL, "s3cr3t") {
		t.Fatalf("السر ظهر في الـURL: %q", gotURL)
	}
}

func TestRequestExitRejectsWrongResponder(t *testing.T) {
	cases := []map[string]any{
		{"ok": true, "nonce": "other", "pid": 4242, "exe": `C:\a\LaptopToolbox.exe`},
		{"ok": true, "nonce": "n1", "pid": 9, "exe": `C:\a\LaptopToolbox.exe`},
		{"ok": true, "nonce": "n1", "pid": 4242, "exe": `C:\evil\x.exe`},
	}
	for i, body := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(body)
		}))
		u, _ := url.Parse(srv.URL)
		port, _ := strconv.Atoi(u.Port())
		in := &instInfo{Port: port, Secret: "s", Pid: 4242, Nonce: "n1", Exe: `C:\a\LaptopToolbox.exe`}
		err := requestExit(in)
		srv.Close()
		if err == nil {
			t.Fatalf("حالة %d: قبلنا ردًا من مصدر مش متطابق", i)
		}
	}
}

func TestExitRefusedWhenBusy(t *testing.T) {
	oldSecret, oldNonce := instSecret, instNonce
	instSecret, instNonce = "right", "n1"
	defer func() { instSecret, instNonce = oldSecret, oldNonce }()

	updating.Store(true)
	defer updating.Store(false)

	mux := http.NewServeMux()
	registerQuit(mux)
	r := httptest.NewRequest("POST", "/api/exit", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Host = "127.0.0.1:8099"
	r.Header.Set("X-LTB-Secret", "right")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusConflict {
		t.Fatalf("الخروج وقت تحديث جاري رجع %d مش 409", w.Code)
	}
	var res map[string]any
	json.Unmarshal(w.Body.Bytes(), &res)
	if why, _ := res["why"].(string); why == "" {
		t.Fatal("الرفض مش بيقول السبب")
	}
}

func TestExitRejectsWrongSecret(t *testing.T) {
	oldSecret := instSecret
	instSecret = "right"
	defer func() { instSecret = oldSecret }()

	mux := http.NewServeMux()
	registerQuit(mux)
	r := httptest.NewRequest("POST", "/api/exit", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Host = "127.0.0.1:8099"
	r.Header.Set("X-LTB-Secret", "wrong")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("طلب بسر غلط رجع %d مش 403", w.Code)
	}
}
