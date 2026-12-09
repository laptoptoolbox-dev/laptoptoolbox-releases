package main

import (
	"encoding/json"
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
	err := handoffUpdate(handoffOps{
		spawn:     func() error { spawned = true; return nil },
		release:   func() {},
		closePort: func() {},
		waitNew:   func() bool { return false },
		reopen:    func() error { return nil },
		acquire:   func() {},
	})
	if !spawned {
		t.Fatal("ماحاولتش تفتح نسخة عادية")
	}
	if err == nil {
		t.Fatal("العادية ما ردّتش وبرضه اتقال إن العملية تمت")
	}
	if !strings.Contains(err.Error(), "ريستارت") {
		t.Fatalf("رسالة الفشل مش بتقول للمستخدم يعمل إيه: %q", err.Error())
	}
	if err := handoffUpdate(handoffOps{
		spawn:     func() error { return nil },
		release:   func() {},
		closePort: func() {},
		waitNew:   func() bool { return true },
		reopen:    func() error { return nil },
		acquire:   func() {},
	}); err != nil {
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

// فشل 1 عند QA: المرفوعة كانت بتخرج لأن البورت لسه مش بيرد. لازم تستنى ملف النسخة.
func TestElevatedWaitsForInstanceFile(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)

	go func() {
		time.Sleep(300 * time.Millisecond)
		b, _ := json.Marshal(instInfo{Port: 8099, Secret: "s", Pid: 1, Exe: "x"})
		os.WriteFile(filepath.Join(dir, "instance.json"), b, 0o600)
	}()
	in := waitForInstanceFile(3 * time.Second)
	if in == nil {
		t.Fatal("استسلمت من غير ما تستنى ملف النسخة — ده اللي خلّى المرفوعة تخرج")
	}
	if in.Pid != 1 {
		t.Fatalf("قرأت pid غلط: %d", in.Pid)
	}
}

func TestTakeoverFlagWaitsForLock(t *testing.T) {
	if !hasTakeoverFlag([]string{"app.exe", takeoverFlag}) {
		t.Fatal("العلامة مش بتتقري")
	}
	if hasTakeoverFlag([]string{"app.exe"}) {
		t.Fatal("نسخة عادية اتحسبت نسخة استلام")
	}
	n := 0
	ok := waitForLock(func() bool { n++; return n >= 3 }, 5, func() {})
	if !ok || n != 3 {
		t.Fatalf("الاستلام مش بيستنى القفل: ok=%v محاولات=%d", ok, n)
	}
	if waitForLock(func() bool { return false }, 2, func() {}) {
		t.Fatal("ادّعى إنه خد القفل وهو مرفوض")
	}
}

func TestCloseAndUpdateSucceedsWhenNormalInstanceAnswers(t *testing.T) {
	dir := t.TempDir()
	oldDir := dataDirPath()
	setDataDir(dir)
	oldSpawn, oldPort, oldElev, oldToken := spawnDeElevated, closeUpdatePort, elevState, token
	defer func() {
		setDataDir(oldDir)
		spawnDeElevated, closeUpdatePort, elevState, token = oldSpawn, oldPort, oldElev, oldToken
	}()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	b, _ := json.Marshal(instInfo{Port: port, Secret: "s", Pid: 1, Exe: "x"})
	if err := os.WriteFile(filepath.Join(dir, "instance.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	spawnDeElevated = func(string) error { return nil }
	oldExit := exitAfterClose
	exitAfterClose = func() {}
	defer func() { exitAfterClose = oldExit }()
	closeUpdatePort = func() int { return port }
	elevState = func() (bool, bool, string) { return true, true, "" }
	token = "tkn"

	mux := http.NewServeMux()
	registerStartupHandlers(mux)
	r := httptest.NewRequest("POST", "/api/close-and-update", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Host = "127.0.0.1:8099"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var res map[string]any
	json.Unmarshal(w.Body.Bytes(), &res)
	if res["ok"] != true {
		t.Fatalf("العادية بترد على البورت وبرضه الزرار فشل: %v", res)
	}
	time.Sleep(400 * time.Millisecond)
}
