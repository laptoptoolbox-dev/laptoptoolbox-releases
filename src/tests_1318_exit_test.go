package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestNormalNeverRequestsExitFromElevated(t *testing.T) {
	if mismatchPlanFor(true) != planTerminateNormal {
		t.Fatal("النسخة المرفوعة مش هي اللي بتاخد المكان")
	}
	if mismatchPlanFor(false) != planTellUser {
		t.Fatal("النسخة العادية بتحاول تنهي المرفوعة — ده ممنوع")
	}
	for _, f := range []string{"main.go", "instance.go", "startup_register.go", "channel.go", "update.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "requestExit(") {
			t.Fatalf("%s لسه فيه مسار بيطلب خروج نسخة تانية", f)
		}
	}
}

func TestCloseAndUpdateWaitsForNormalInstance(t *testing.T) {
	spawned := false
	err := closeAndUpdateSteps(
		func() error { spawned = true; return nil },
		func() bool { return false },
	)
	if !spawned {
		t.Fatal("ماحاولتش تفتح نسخة عادية")
	}
	if err == nil {
		t.Fatal("العادية ما ردّتش وبرضه اتقال إن العملية تمت")
	}
	if !strings.Contains(err.Error(), "ريستارت") {
		t.Fatalf("رسالة الفشل مش بتقول للمستخدم يعمل إيه: %q", err.Error())
	}
	if err := closeAndUpdateSteps(func() error { return nil }, func() bool { return true }); err != nil {
		t.Fatalf("العادية ردّت وبرضه فشل: %v", err)
	}
}

func TestCloseAndUpdateEndpoint(t *testing.T) {
	oldSecret := token
	token = "tkn"
	oldElev := elevState
	defer func() { token = oldSecret; elevState = oldElev }()

	mux := http.NewServeMux()
	registerStartupHandlers(mux)

	post := func() map[string]any {
		r := httptest.NewRequest("POST", "/api/close-and-update", nil)
		r.RemoteAddr = "127.0.0.1:5555"
		r.Host = "127.0.0.1:8099"
		r.AddCookie(&http.Cookie{Name: "lc", Value: token})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var res map[string]any
		json.Unmarshal(w.Body.Bytes(), &res)
		return res
	}

	elevState = func() (bool, bool, string) { return false, true, "" }
	res := post()
	if res["ok"] != false {
		t.Fatalf("نسخة عادية ادّعت إنها هتقفل وتحدّث: %v", res)
	}
	if why, _ := res["why"].(string); !strings.Contains(why, "عادي") {
		t.Fatalf("الرد مش بيشرح إن التحديث عادي: %v", res)
	}

	elevState = func() (bool, bool, string) { return true, true, "" }
	res2 := post()
	if res2["ok"] != false {
		t.Fatalf("ادّعى نجاح وهو مش قادر يفتح نسخة عادية: %v", res2)
	}
	if why, _ := res2["why"].(string); why == "" {
		t.Fatal("فشل من غير سبب")
	}
}

func TestExitEndpointGuards(t *testing.T) {
	oldSecret, oldNonce := instSecret, instNonce
	instSecret, instNonce = "right", "n1"
	defer func() { instSecret, instNonce = oldSecret, oldNonce }()

	mux := http.NewServeMux()
	registerQuit(mux)
	updating.Store(true)
	defer updating.Store(false)

	r := httptest.NewRequest("POST", "/api/exit", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Host = "127.0.0.1:8099"
	r.Header.Set("X-LTB-Secret", "right")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusConflict {
		t.Fatalf("الخروج وقت تحديث جاري رجع %d مش 409", w.Code)
	}

	r2 := httptest.NewRequest("POST", "/api/exit", nil)
	r2.RemoteAddr = "127.0.0.1:5555"
	r2.Host = "127.0.0.1:8099"
	r2.Header.Set("X-LTB-Secret", "wrong")
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, r2)
	if w2.Code != http.StatusForbidden {
		t.Fatalf("طلب بسر غلط رجع %d مش 403", w2.Code)
	}
}
