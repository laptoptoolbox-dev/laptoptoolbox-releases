package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// مسار المستخدم الحقيقي: بند محتاج مدير والبرنامج مش شغال كمسؤول
// لازم يرد بطلب تشغيل كمسؤول + تعليمة واضحة، وميمسحش أي حاجة.
func TestAdminItemNeedsManualElevation(t *testing.T) {
	if isElevated() {
		t.Skip("شغال كمسؤول: المسار التاني هو اللي بيتنفّذ")
	}
	id := ""
	for _, it := range cleanItems() {
		if it.Admin {
			id = it.ID
			break
		}
	}
	if id == "" {
		t.Fatal("مفيش بند محتاج مدير في القائمة")
	}
	mux := http.NewServeMux()
	registerClean(mux)
	body := strings.NewReader(`{"ID":"` + id + `","Confirmed":true}`)
	r := httptest.NewRequest("POST", "/api/clean/run", body)
	r.RemoteAddr = "127.0.0.1:5555"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	var res map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("رد مش JSON: %v — %s", err, w.Body.String())
	}
	if res["ok"] != false {
		t.Fatalf("المفروض ميحاولش يمسح: %v", res)
	}
	if res["needAdmin"] != true {
		t.Fatalf("مفيش needAdmin: %v", res)
	}
	why, _ := res["why"].(string)
	instr, _ := res["instruction"].(string)
	if !strings.Contains(why, "مدير") || !strings.Contains(instr, "تشغيل كمسؤول") {
		t.Fatalf("رسالة ناقصة: why=%q instruction=%q", why, instr)
	}
	if strings.Contains(instr, "--") || strings.Contains(instr, "UAC") {
		t.Fatalf("التعليمة لازم تكون بضغطة يمين، مش سطر أوامر: %q", instr)
	}
}
