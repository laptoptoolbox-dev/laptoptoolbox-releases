package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 1.3.18 / بند 1: النسخة الجديدة بتطلب من الشغالة تخرج بنفسها عبر البورت،
// وبتبعت سر النسخة مع الطلب.
func TestRequestExitPostsSecretToRunningInstance(t *testing.T) {
	var gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	in := &instInfo{Port: port, Secret: "s3cr3t", Pid: os.Getpid()}
	if err := requestExit(in); err != nil {
		t.Fatalf("طلب الخروج فشل: %v", err)
	}
	if gotPath != "/api/exit" {
		t.Fatalf("المسار اللي اتنادى %q مش /api/exit", gotPath)
	}
	if !strings.Contains(gotBody, "s3cr3t") {
		t.Fatalf("الطلب مش فيه سر النسخة: %q", gotBody)
	}
}

// 1.3.18 / بند 3: لو البورت مش بيرد، علامة خروج في ملف البيانات.
func TestRequestExitFallsBackToFileMarker(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)

	in := &instInfo{Port: 1, Secret: "x", Pid: 424242}
	if err := requestExit(in); err != nil {
		t.Fatalf("فشل في كتابة علامة الخروج: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "exit-request.json"))
	if err != nil {
		t.Fatalf("مفيش علامة خروج في مجلد البيانات: %v", err)
	}
	var r struct {
		Pid int `json:"pid"`
	}
	if json.Unmarshal(b, &r) != nil || r.Pid != 424242 {
		t.Fatalf("علامة الخروج مش بتقول العملية الصح: %s", string(b))
	}
}

// 1.3.18: النسخة الشغالة مابتقبلش طلب خروج من غير سرها.
func TestExitEndpointRejectsWrongSecret(t *testing.T) {
	mux := http.NewServeMux()
	registerQuit(mux)
	oldSecret := instSecret
	instSecret = "right"
	defer func() { instSecret = oldSecret }()

	body := strings.NewReader(`{"secret":"wrong"}`)
	r := httptest.NewRequest("POST", "/api/exit", body)
	r.RemoteAddr = "127.0.0.1:5555"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("طلب بسر غلط اترفض بكود %d مش 403", w.Code)
	}
}

// 1.3.18: لو النسخة الشغالة ما خرجتش، الاستيلاء بيفشل ومابندّعيش نجاح.
func TestTakeoverFailsWhenInstanceStaysAlive(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	b, _ := json.Marshal(instInfo{Port: port, Secret: "s", Pid: os.Getpid(), Exe: ""})
	if err := os.WriteFile(filepath.Join(dir, "instance.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if takeoverRunningInstance(400 * time.Millisecond) {
		t.Fatal("ادّعى إنه استولى على نسخة لسه عايشة")
	}
}
