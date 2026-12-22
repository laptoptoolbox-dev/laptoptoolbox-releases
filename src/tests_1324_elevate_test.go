package main

// qa-1324: كل فشل في «شغّلني كمسؤول» لازم يطلع بسبب محدد وكود، مش رسالة عامة.

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestElevationMessageCancelledUAC: كود 1223 = المستخدم لغى نافذة الصلاحيات.
func TestElevationMessageCancelledUAC(t *testing.T) {
	m := elevationMessage(elevationAttempt{Exe: `C:\x\LaptopToolbox.exe`, ShellErr: 1223})
	if !strings.Contains(m, "1223") {
		t.Fatalf("الكود مش في الرسالة: %q", m)
	}
	if !strings.Contains(m, "اتلغت") || !strings.Contains(m, "نعم") {
		t.Fatalf("الرسالة مش بتقول للمستخدم يعمل إيه: %q", m)
	}
}

// TestElevationMessageShellRefused: ويندوز رفض النداء ورجّع كود في hInstApp.
func TestElevationMessageShellRefused(t *testing.T) {
	m := elevationMessage(elevationAttempt{Exe: `C:\x\LaptopToolbox.exe`, InstApp: 5})
	if !strings.Contains(m, "5") || !strings.Contains(m, `C:\x\LaptopToolbox.exe`) {
		t.Fatalf("الرسالة مش فيها الكود والمسار: %q", m)
	}
}

// TestElevationMessageShellError: فشل النداء نفسه.
func TestElevationMessageShellError(t *testing.T) {
	m := elevationMessage(elevationAttempt{Exe: `C:\x\LaptopToolbox.exe`, ShellErr: 2})
	if !strings.Contains(m, "2") || !strings.Contains(m, "فشل") {
		t.Fatalf("رسالة الفشل مش فيها الكود: %q", m)
	}
}

// TestElevationMessageChildExitedWithReason: النسخة المرفوعة خرجت، والرسالة
// بتنقل السبب اللي سجّلته هي، مش «فشلت».
func TestElevationMessageChildExitedWithReason(t *testing.T) {
	m := elevationMessage(elevationAttempt{Started: true, Exited: true, ExitCode: 3,
		LogEv: "port-busy", LogAr: "البورت 8099 كان مشغول من برنامج تاني"})
	if !strings.Contains(m, "البورت 8099") {
		t.Fatalf("السبب المسجل مش منقول: %q", m)
	}
	if !strings.Contains(m, "3") {
		t.Fatalf("كود الخروج مش في الرسالة: %q", m)
	}
}

// TestElevationMessageChildExitedNoReason: خرجت من غير سبب مسجل → بنقول
// احتمال برنامج الحماية صريح، مش رسالة عامة.
func TestElevationMessageChildExitedNoReason(t *testing.T) {
	m := elevationMessage(elevationAttempt{Started: true, Exited: true, ExitCode: 1})
	if !strings.Contains(m, "حماية") {
		t.Fatalf("الرسالة مش بتذكر احتمال الحماية: %q", m)
	}
	if strings.Contains(m, "فشل") && !strings.Contains(m, "خرجت") {
		t.Fatalf("رسالة عامة: %q", m)
	}
}

// TestElevationMessageChildStillRunning: العملية شغالة بس ما ردتش.
func TestElevationMessageChildStillRunning(t *testing.T) {
	m := elevationMessage(elevationAttempt{Started: true, Pid: 4242, WaitedMs: 30000})
	if !strings.Contains(m, "4242") || !strings.Contains(m, "30") {
		t.Fatalf("الرسالة مش فيها العملية ومدة الانتظار: %q", m)
	}
}

// TestElevationLogReasonKnownEvents: أسباب الفشل المعروفة بس، وبعد وقت المحاولة.
func TestElevationLogReasonKnownEvents(t *testing.T) {
	for ev, want := range elevFailReasons {
		if strings.TrimSpace(want) == "" {
			t.Fatalf("حدث %s من غير سبب عربي", ev)
		}
	}
	if _, ar := elevationLogReason(time.Now().Add(time.Hour)); ar != "" {
		t.Fatalf("لقى سبب في المستقبل: %q", ar)
	}
}

// TestElevationUsesShellExecuteExAndLogs: المسار في ويندوز لازم يستخدم
// ShellExecuteExW ويسجّل المسار ونتيجة النداء وكود الخطأ.
func TestElevationUsesShellExecuteExAndLogs(t *testing.T) {
	b, err := os.ReadFile("elevate_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, "ShellExecuteExW") {
		t.Fatal("مش بيستخدم ShellExecuteExW")
	}
	if strings.Contains(src, `NewProc("ShellExecuteW")`) {
		t.Fatal("لسه بيستخدم ShellExecuteW القديم")
	}
	if !strings.Contains(src, "procGetExitCode") || !strings.Contains(src, "procWaitForSingle") {
		t.Fatal("مفيش فحص لكود خروج العملية المرفوعة")
	}
	c, err := os.ReadFile("channel.go")
	if err != nil {
		t.Fatal(err)
	}
	cs := string(c)
	for _, want := range []string{`logEv("elevate-attempt"`, `logEv("elevate-shell"`, `logEv("elevate-wait-failed"`, "elevationMessage(att)"} {
		if !strings.Contains(cs, want) {
			t.Fatalf("السجل/الرسالة مش موصولة: %s", want)
		}
	}
}

// TestSoftwareDistributionNoteIsHonest: 1.4.58 — النص لازم يقول إن مفيش شرط عمر،
// وإن الملف المستخدم بيتخطى وبيتسجل.
func TestSoftwareDistributionNoteIsHonest(t *testing.T) {
	var note string
	for _, it := range cleanItems() {
		if it.ID == "swdist" {
			note = it.Note
		}
	}
	if note == "" {
		t.Fatal("بند SoftwareDistribution مش موجود")
	}
	for _, want := range []string{"مفيش شرط عمر", "بيتخطى", "بيتسجل"} {
		if !strings.Contains(note, want) {
			t.Fatalf("الملاحظة مش فيها %q: %s", want, note)
		}
	}
}
