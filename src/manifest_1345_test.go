package main

// 1.3.45: سبب «المانيفست مش متاح» منفصل عن «البرنامج مش شغال»، وكله عربي.
import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// خادم التحديث مش موجود: الخطأ لازم يتعلّم كـ«مانيفست مش متاح» ومفيهوش إنجليزي.
func TestManifestErrorIsArabicAndTyped(t *testing.T) {
	_, err := fetchManifest("https://127.0.0.1:1/manifest.json")
	if err == nil {
		t.Fatal("اتصال مقفول وبرضه رجع مانيفست")
	}
	if !errors.Is(err, errManifestUnavailable) {
		t.Fatalf("الخطأ مش متعلّم كـ«مانيفست مش متاح»: %v", err)
	}
	msg := err.Error()
	if strings.ContainsAny(msg, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		t.Fatalf("فيه نص إنجليزي خام في رسالة المستخدم: %q", msg)
	}
}

// الفحص بيرجّع stage=manifest مع سبب عربي، مش «Failed to fetch».
func TestUpdateCheckReportsManifestStage(t *testing.T) {
	oldDef, oldCfg := defaultUpdateManifest, appCfg
	defer func() { defaultUpdateManifest, appCfg = oldDef, oldCfg }()
	appCfg = config{}
	defaultUpdateManifest = "https://127.0.0.1:1/manifest.json"

	mux := http.NewServeMux()
	registerUpdate(mux)
	r := httptest.NewRequest("POST", "/api/update/check", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Host = "127.0.0.1:8099"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var res map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("رد مش JSON: %v (%s)", err, w.Body.String())
	}
	if res["stage"] != "manifest" {
		t.Fatalf("المرحلة مش manifest: %v", res)
	}
	why, _ := res["why"].(string)
	if !strings.Contains(why, "مانيفست التحديث مش متاح") {
		t.Fatalf("السبب مش واضح: %q", why)
	}
	if strings.ContainsAny(why, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		t.Fatalf("فيه نص إنجليزي خام: %q", why)
	}
}
