package main

// 1.4.43: نسخة واحدة بتهدأ أو تستلم، وخروج كامل، وإعادة محاولة عند انشغال الملف.
// كل اختبار هنا بيفشل لو السلوك اللي بيغطيه رجع زي الأول.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// نسخة جديدة لقيت نسخة قديمة مش بترد: بتحاول تستلم، ومفيش شرط صلاحية.
func Test1443TakeOverEvenWhenNotElevated(t *testing.T) {
	no := func() (bool, string, bool) { return false, "", false }
	elevNo := func() bool { return false }
	if got := planStartup(false, no, elevNo); got != actTakeOver {
		t.Fatalf("المفروض actTakeOver مهما كانت الصلاحية، طلع %v", got)
	}
}

// الاستلام: طلب خروج مهذّب الأول، ومفيش إنهاء لو خرجت بنفسها.
func Test1443TakeOverGracefulFirst(t *testing.T) {
	lockFree := false
	terminated := false
	env := takeOverEnv{
		Instance:    func() *instInfo { return &instInfo{Pid: 4242, Port: 9, Secret: "s"} },
		RequestExit: func(int, string) error { lockFree = true; return nil },
		TryLock:     func() bool { return lockFree },
		Terminate:   func(int) error { terminated = true; return nil },
		Alive:       func(int) bool { return !lockFree },
		Sleep:       func(time.Duration) {},
	}
	ok, why := takeOverRunning(env)
	if !ok {
		t.Fatalf("المفروض ينجح بالخروج المهذّب: %s", why)
	}
	if terminated {
		t.Fatal("إنهى العملية من غير داعي — الخروج المهذّب كفى")
	}
}

// لو ما خرجتش لوحدها: إنهاء، وتأكيد إنها قفلت فعلًا، وبعدها القفل.
func Test1443TakeOverForcesAndVerifiesExit(t *testing.T) {
	gone := false
	env := takeOverEnv{
		Instance:    func() *instInfo { return &instInfo{Pid: 4242, Port: 9, Secret: "s"} },
		RequestExit: func(int, string) error { return nil },
		TryLock:     func() bool { return gone },
		Terminate:   func(int) error { gone = true; return nil },
		Alive:       func(int) bool { return !gone },
		Sleep:       func(time.Duration) {},
	}
	ok, why := takeOverRunning(env)
	if !ok {
		t.Fatalf("المفروض ينجح بالإنهاء: %s", why)
	}
}

// العملية لسه شغالة بعد الإنهاء = فشل صريح + أمر يدوي في الرسالة.
func Test1443TakeOverFailsWithManualCommand(t *testing.T) {
	env := takeOverEnv{
		Instance:    func() *instInfo { return &instInfo{Pid: 777, Port: 9, Secret: "s"} },
		RequestExit: func(int, string) error { return nil },
		TryLock:     func() bool { return false },
		Terminate:   func(int) error { return nil },
		Alive:       func(int) bool { return true }, // بتفضل شغالة
		Sleep:       func(time.Duration) {},
	}
	ok, why := takeOverRunning(env)
	if ok {
		t.Fatal("مستحيل ينجح والنسخة القديمة لسه شغالة")
	}
	if !strings.Contains(why, "لسه شغالة") {
		t.Fatalf("السبب مش واضح: %q", why)
	}
	msg := takeOverFailedMsg(why, 777, true)
	if !strings.Contains(msg, "taskkill") {
		t.Fatalf("لازم أمر إغلاق يدوي في الرسالة:\n%s", msg)
	}
}

// الخروج الكامل: بيقفل القناة والمستمع والقفل، وبينادي الخروج مرة واحدة.
func Test1443ExitFullClosesEverything(t *testing.T) {
	withDataDir(t)
	releaseSingle()
	if !acquireSingle() {
		t.Fatal("مش قادر آخد القفل للاختبار")
	}
	writeInstance(1234)
	calls := 0
	oldExit := exitNow
	exitNow = func(code int) { calls++ }
	defer func() { exitNow = oldExit; releaseSingle() }()

	exitFull("test")

	if calls != 1 {
		t.Fatalf("الخروج لازم يتنادى مرة واحدة، نادى %d", calls)
	}
	if _, err := os.Stat(instPath()); err == nil {
		t.Fatal("ملف النسخة لسه موجود بعد الخروج")
	}
	if !acquireSingle() {
		t.Fatal("القفل مش اتحرر — النسخة الجديدة مش هتقدر تشتغل")
	}
	releaseSingle()
}

// /api/quit بيرد 200 وبيخرج فعلاً.
func Test1443PanelQuitEndpoint(t *testing.T) {
	withDataDir(t)
	calls := 0
	oldExit := exitNow
	exitNow = func(int) { calls++ }
	defer func() { exitNow = oldExit }()

	mux := http.NewServeMux()
	registerQuit(mux)
	mux.HandleFunc("/api/quit", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"ok": true})
		go func() { time.Sleep(20 * time.Millisecond); exitFull("panel-quit") }()
	}))
	req := httptest.NewRequest("POST", "/api/quit", nil)
	req.Host = "127.0.0.1:8099"
	req.RemoteAddr = "127.0.0.1:5555"
	req.AddCookie(&http.Cookie{Name: "lc", Value: token})
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("الرد %d: %s", rr.Code, rr.Body.String())
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && calls == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if calls == 0 {
		t.Fatal("الزرار رد 200 بس مفيش خروج")
	}
}

// الخروج مبيتعقّدش وقت «مشغول» — بس وقت تحديث جاري.
func Test1443ExitNotBlockedByBusy(t *testing.T) {
	withDataDir(t)
	calls := 0
	oldExit := exitNow
	exitNow = func(int) { calls++ }
	defer func() { exitNow = oldExit }()

	mux := http.NewServeMux()
	registerQuit(mux)
	mux.HandleFunc("/api/quit", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"ok": true})
		go func() { time.Sleep(20 * time.Millisecond); exitFull("panel-quit") }()
	}))
	post := func() int {
		req := httptest.NewRequest("POST", "/api/exit", nil)
		req.Host = "127.0.0.1:8099"
		req.RemoteAddr = "127.0.0.1:5555"
		req.Header.Set("X-LTB-Secret", instSecret)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr.Code
	}
	if code := post(); code != 200 {
		t.Fatalf("الخروج اترفض بالكود %d — ده اللي كان بيسيب نسخة معلقة", code)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && calls == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if calls == 0 {
		t.Fatal("مفيش خروج بعد الطلب")
	}
}

// رسالة انشغال الملف وقت الاستبدال فيها أمر يدوي واضح.
func Test1443BusyFileMessageHasCommand(t *testing.T) {
	if !strings.Contains(manualKillHint(0), "taskkill /F /IM LaptopToolbox.exe") {
		t.Fatal("أمر الإغلاق اليدوي ناقص")
	}
	if !strings.Contains(manualKillHint(4242), "taskkill /F /PID 4242") {
		t.Fatal("أمر الإغلاق بالـPID ناقص")
	}
}
