package main

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// shellCmd: نفس شكل الاستدعاء على ويندوز ولينكس، عشان الاختبار يمشي في CI على الاتنين.
func shellCmd(script string) (string, []string) {
	if runtime.GOOS == "windows" {
		return "powershell.exe", []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script}
	}
	return "sh", []string{"-c", script}
}

// مسار المهلة: الأمر بيتوقف في وقته، والدالة بترجع فورًا، ومفيش goroutine
// بتفضل شغالة بعدها (ده اللي كان بيعمل data race في نسخة 1.3.3).
func TestRunCmdTimeoutStopsOnDeadline(t *testing.T) {
	script := "sleep 5; echo out"
	if runtime.GOOS == "windows" {
		script = "Start-Sleep -Seconds 5; Write-Output out"
	}
	name, args := shellCmd(script)
	start := time.Now()
	r := runCmdTimeout(name, args, nil, 400*time.Millisecond)
	took := time.Since(start)
	if !r.TimedOut {
		t.Fatalf("المفروض يتعلّم كـ«اتوقف بالمهلة»: %+v", r)
	}
	if took > 6*time.Second {
		t.Fatalf("الدالة استنت أكتر من اللازم: %v", took)
	}
	if !strings.Contains(timeoutReason(time.Second), "ثانية") {
		t.Fatalf("سبب التوقف مش عربي مفهوم: %q", timeoutReason(time.Second))
	}
}

// الحالة العادية: المخرجات ورسائل الخطأ بيترجعوا كاملين.
func TestRunCmdTimeoutCapturesOutput(t *testing.T) {
	script := "echo hello; echo warn >&2"
	if runtime.GOOS == "windows" {
		script = "Write-Output hello; [Console]::Error.WriteLine('warn')"
	}
	name, args := shellCmd(script)
	r := runCmdTimeout(name, args, nil, 30*time.Second)
	if r.TimedOut {
		t.Fatalf("اتعلّم كأنه اتوقف وهو خلص: %+v", r)
	}
	if r.Out != "hello" || r.Err != "warn" {
		t.Fatalf("المخرجات مش كاملة: out=%q err=%q", r.Out, r.Err)
	}
}

// فشل الأمر: كود الخروج بيتبلّغ.
func TestRunCmdTimeoutReportsExitCode(t *testing.T) {
	name, args := shellCmd("exit 3")
	r := runCmdTimeout(name, args, nil, 30*time.Second)
	if r.Code != 3 {
		t.Fatalf("كود الخروج غلط: %d", r.Code)
	}
}
