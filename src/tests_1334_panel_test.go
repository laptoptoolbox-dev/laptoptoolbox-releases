package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// TestPanelScanSendsAppliesAndReason: حمولة اللوحة (/api/clean/scan) لازم تحمل
// applies و why_not لكل بند — نفس حساب cleanCanApply بالظبط.
// ده اللي الجودة لقيته: اللوحة كانت بتقرا الحقلين ومش لاقياهم، فكل صف يقول «لا»
// والعدّاد يقول صفر على أي جهاز.
func TestPanelScanSendsAppliesAndReason(t *testing.T) {
	// بنظبّط مسار المؤقتات جوه بروفايل المستخدم عشان يبقى فيه بند واحد على الأقل
	// قابل للتنفيذ فعلًا — من غير كده كل البنود «لا» والاختبار يعدّي وهو مش بيقيس حاجة.
	base := t.TempDir()
	t.Setenv("USERPROFILE", base)
	t.Setenv("LOCALAPPDATA", filepath.Join(base, "AppData", "Local"))
	t.Setenv("TMPDIR", filepath.Join(base, "AppData", "Local", "Temp"))
	mux := http.NewServeMux()
	registerClean(mux)
	req := httptest.NewRequest("POST", "/api/clean/scan", nil)
	req.Host = "127.0.0.1:8099"
	req.RemoteAddr = "127.0.0.1:5555"
	req.AddCookie(&http.Cookie{Name: "lc", Value: token})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("الكود %d مش 200", rec.Code)
	}
	var body struct {
		Items   []map[string]any `json:"items"`
		Applies int              `json:"applies"`
		N       int              `json:"n"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("الحمولة مش JSON: %v", err)
	}
	if len(body.Items) == 0 {
		t.Fatal("مفيش بنود في الحمولة")
	}
	trueCount := 0
	elev := opsElevated()
	for _, it := range body.Items {
		id, _ := it["id"].(string)
		v, has := it["applies"]
		if !has {
			t.Fatalf("البند %s مش حامل applies", id)
		}
		can, ok := v.(bool)
		if !ok {
			t.Fatalf("applies في البند %s مش bool: %v", id, v)
		}
		if _, hasWhy := it["why_not"]; !hasWhy {
			t.Fatalf("البند %s مش حامل why_not", id)
		}
		want, wantWhy := cleanCanApply(mustItem(t, id), elev)
		if can != want {
			t.Fatalf("البند %s: applies=%v والسيرفر بيحسب %v", id, can, want)
		}
		if !want && it["why_not"] == "" {
			t.Fatalf("البند %s مرفوض من غير سبب مكتوب", id)
		}
		if want != (wantWhy == "") {
			t.Fatalf("البند %s: سبب الرفض مش متسق: %q", id, wantWhy)
		}
		if can {
			trueCount++
		}
	}
	if trueCount == 0 {
		t.Fatal("مفيش أي بند قابل للتنفيذ في الاختبار — الاختبار مش بيقيس الحقل")
	}
	if body.Applies != trueCount {
		t.Fatalf("عدّاد قابل للتنفيذ %d والصحيح %d", body.Applies, trueCount)
	}
	if body.N != len(body.Items) {
		t.Fatalf("n=%d وعدد البنود %d", body.N, len(body.Items))
	}
}

func mustItem(t *testing.T, id string) cleanItem {
	t.Helper()
	it, ok := findItem(id)
	if !ok {
		t.Fatalf("البند %s مش معروف", id)
	}
	return it
}
