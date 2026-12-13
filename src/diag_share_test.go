package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// D2: زرار الإرسال ما بيقراش مسار من ملف. حتى لو حد كتب مسار في diag-last.json،
// محتوى الملف ده ما بيتبعتش.
func TestDiagShareNeverReadsPathFromFile(t *testing.T) {
	dir := withDataDir(t)
	secret := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secret, []byte("SECRET-CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "diag-last.json"),
		[]byte(`{"at":"x","summary":"y","path":"`+secret+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	lastDiagText.Store("")
	oldTok := token
	token = "tok-test"
	t.Cleanup(func() { token = oldTok })

	mux := http.NewServeMux()
	registerDiag(mux)
	req := httptest.NewRequest("POST", "/api/diag/share", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	req.AddCookie(&http.Cookie{Name: "lc", Value: "tok-test"})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "SECRET-CONTENT") {
		t.Fatal("الإرسال قرا محتوى ملف من مسار مكتوب في ملف تاني")
	}
	if !strings.Contains(w.Body.String(), "تشخيص") {
		t.Fatalf("المفروض يبعت تقرير تشخيص: %.200s", w.Body.String())
	}
}
