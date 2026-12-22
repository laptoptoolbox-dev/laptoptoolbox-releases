package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 1.4.32: مفيش زرار «اقفل وحدّث» ومفيش مسار بيرجّع نسخة عادية. التحديث بيحصل
// في النسخة المرفوعة نفسها، والمسار الوحيد للخروج هو /api/exit المحمي بالسر.
func TestNoCloseAndUpdateRoute(t *testing.T) {
	mux := http.NewServeMux()
	registerStartupHandlers(mux)
	r := httptest.NewRequest("POST", "/api/close-and-update", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Host = "127.0.0.1:8099"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("المسار لسه موجود ورد %d — المفروض 404", w.Code)
	}
	for _, f := range []string{"startup_register.go", "main.go", "ui/app.js", "ui/index.html"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "close-and-update") || strings.Contains(string(b), "bcloseupd") {
			t.Fatalf("%s لسه فيه مسار «اقفل وحدّث»", f)
		}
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
