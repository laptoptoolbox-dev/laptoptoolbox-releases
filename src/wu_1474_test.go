package main

// 1.4.74: تحديث ويندوز بالمسار الرسمي — الاختبارات اللي بتحمي البوابات.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func postGuarded(t *testing.T, mux *http.ServeMux, path string) (int, string) {
	t.Helper()
	r := httptest.NewRequest("POST", path, nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// التثبيت بيغيّر ملفات النظام: من غير confirm صريح لازم يترفض.
func TestWindowsUpdateInstallNeedsConfirm(t *testing.T) {
	mux := http.NewServeMux()
	registerWindowsUpdate(mux)
	code, body := postGuarded(t, mux, "/api/windows-update/install")
	if code != http.StatusBadRequest {
		t.Fatalf("من غير تأكيد لازم 400، رد %d", code)
	}
	if !strings.Contains(body, "تأكيد") {
		t.Fatalf("الرفض لازم يشرح إنه محتاج تأكيد: %s", body)
	}
	// GET مرفوض كمان.
	if code, _ := guardedGet(t, mux, "/api/windows-update/install"); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET لازم 405، رد %d", code)
	}
}

// القراءة مسموحة دايمًا وبترد JSON مفهوم (حتى لو ويندوز مش متاح).
func TestWindowsUpdateStateAlwaysAnswers(t *testing.T) {
	mux := http.NewServeMux()
	registerWindowsUpdate(mux)
	code, body := guardedGet(t, mux, "/api/windows-update/state")
	if code != 200 {
		t.Fatalf("/api/windows-update/state رد %d", code)
	}
	s := string(body)
	if !strings.Contains(s, `"measured"`) || !strings.Contains(s, `"pending"`) || !strings.Contains(s, `"elevated"`) {
		t.Fatalf("الرد ناقص: %s", s)
	}
}

func TestWindowsUpdateUIWired(t *testing.T) {
	html := readUIFile(t, "index.html")
	for _, id := range []string{`id="bwuread"`, `id="bwuinstall"`, `id="wubox"`} {
		if !strings.Contains(html, id) {
			t.Fatalf("الواجهة ناقصة %s", id)
		}
	}
	extra := readUIFile(t, "extra.js")
	if !strings.Contains(extra, "'/api/windows-update/state'") {
		t.Fatal("القراءة مش مربوطة")
	}
	if !strings.Contains(extra, "/api/windows-update/install?confirm=1") {
		t.Fatal("التثبيت مش مربوط بتأكيد")
	}
	if !strings.Contains(extra, "twice(bwuinstall") {
		t.Fatal("التثبيت من غير تأكيد على الشاشة")
	}
}
