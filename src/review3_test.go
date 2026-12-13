package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// S1: لو الرجوع فشل، الرسالة لازم تقول «فشل الرجوع» — ممنوع أي ادعاء نجاح.
func TestRollbackNeverClaimsSuccessWhenSwapFails(t *testing.T) {
	skipStageIfElevated(t)
	oldWait := stageMarkerWait
	stageMarkerWait = 500 * time.Millisecond
	t.Cleanup(func() { stageMarkerWait = oldWait })
	oldSwap := swapBack
	swapBack = func(string, string) error {
		return errors.New("الملف مقفول — العملية لسه شغالة")
	}
	t.Cleanup(func() { swapBack = oldSwap })

	cur, newExe, m := stageFixture(t)
	if _, err := writePlan(m, newExe, cur); err != nil {
		t.Fatal(err)
	}
	if err := runUpdateStage(time.Now(), "1.3.0"); err == nil {
		t.Fatal("لازم يفشل لما الاستبدال يفشل")
	}
	r, ok := readResult()
	if !ok {
		t.Fatal("مفيش نتيجة مكتوبة للمستخدم")
	}
	if !strings.Contains(r.Why, "فشل الرجوع") {
		t.Fatalf("الرسالة لازم تقول فشل الرجوع: %q", r.Why)
	}
	if strings.Contains(r.Why, "رجعنا") {
		t.Fatalf("ممنوع ندّعي إننا رجعنا: %q", r.Why)
	}
}

// S2: نتيجة التحديث بتتعرض مرة واحدة، وبعدها الملف بيتمسح.
func TestUpdateResultShownOnceAndCleared(t *testing.T) {
	withDataDir(t)
	writeResult(updateResult{OK: false, Why: "السبب هنا"})
	mux := http.NewServeMux()
	registerUpdateResult(mux)
	get := func() map[string]any {
		r := httptest.NewRequest("GET", "/api/update/result", nil)
		r.RemoteAddr = "127.0.0.1:5555"
		r.AddCookie(&http.Cookie{Name: "lc", Value: token})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("code=%d", w.Code)
		}
		var res map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("رد مش JSON: %v — %s", err, w.Body.String())
		}
		return res
	}
	first := get()
	if first["why"] != "السبب هنا" || first["ok"] != false {
		t.Fatalf("النتيجة مش ظاهرة: %v", first)
	}
	if _, err := os.Stat(resultPath()); err == nil {
		t.Fatal("result.json لسه موجود بعد أول قراءة")
	}
	second := get()
	if second["none"] != true {
		t.Fatalf("النتيجة اتعرضت تاني: %v", second)
	}
}

// R8: لو الـPID مش النسخة الجديدة، مانلمسهوش.
func TestRollbackDoesNotKillUnrelatedPid(t *testing.T) {
	dir := t.TempDir()
	cur := filepath.Join(dir, "LaptopToolbox.exe")
	old := cur + ".old"
	os.WriteFile(cur, []byte("new"), 0o700)
	os.WriteFile(old, []byte("old"), 0o700)
	oldSHA, _ := fileSHA256(old)
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip("مفيش sleep في البيئة")
	}
	defer func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() }()
	oldImg := procImageOf
	procImageOf = func(int) (string, bool) { return "/usr/bin/whatever", true }
	t.Cleanup(func() { procImageOf = oldImg })
	ok, why := rollback(old, cur, oldSHA, cmd.Process.Pid)
	if !ok {
		t.Fatalf("الرجوع فشل: %s", why)
	}
	if cmd.ProcessState != nil {
		t.Fatal("قتلنا عملية مش بتاعتنا")
	}
}

// الرجوع بيقفل النسخة الجديدة لما تكون هي فعلًا.
func TestRollbackKillsNewProcess(t *testing.T) {
	dir := t.TempDir()
	cur := filepath.Join(dir, "LaptopToolbox.exe")
	old := cur + ".old"
	os.WriteFile(cur, []byte("new"), 0o700)
	os.WriteFile(old, []byte("old"), 0o700)
	oldSHA, _ := fileSHA256(old)
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip("مفيش sleep في البيئة")
	}
	oldImg := procImageOf
	procImageOf = func(int) (string, bool) { return cur, true }
	t.Cleanup(func() { procImageOf = oldImg })
	ok, why := rollback(old, cur, oldSHA, cmd.Process.Pid)
	if !ok {
		t.Fatalf("الرجوع فشل: %s", why)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("العملية لسه شغالة بعد الرجوع")
	}
}
