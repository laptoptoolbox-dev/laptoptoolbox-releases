package main

// اختبارات تسليم «اقفل وحدّث» على المسار الحقيقي: عملية تانية بتتفتح فعلًا،
// بتاخد القفل والبورت، وبتخدم. مش بدائل (stubs) على الهاندلر.

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("مش لاقي بورت فاضي: %v", err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return p
}

// TestHandoffChildProcess: العملية المساعدة نفسها. بتتنفّذ كعملية مستقلة،
// وبتتصرف زي النسخة العادية اللي فتحها الزرار (--takeover-update).
func TestHandoffChildProcess(t *testing.T) {
	if os.Getenv("LTB_HANDOFF_CHILD") == "" {
		t.Skip("مش العملية المساعدة")
	}
	setDataDir(os.Getenv("LTB_HANDOFF_DIR"))
	port, _ := strconv.Atoi(os.Getenv("LTB_HANDOFF_PORT"))
	if os.Getenv("LTB_HANDOFF_MODE") == "idle" {
		time.Sleep(45 * time.Second)
		return
	}
	if !startupLock([]string{"app", takeoverFlag}, acquireSingle, 100, func() { time.Sleep(100 * time.Millisecond) }) {
		fmt.Fprintln(os.Stderr, "CHILD-NO-LOCK")
		os.Exit(3)
	}
	defer releaseSingle()
	var ln net.Listener
	var err error
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ln, _, err = bindLocal(port); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "CHILD-NO-PORT")
		os.Exit(4)
	}
	writeInstance(port)
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	time.Sleep(45 * time.Second)
}

func startChild(t *testing.T, dir string, port int, mode string) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("مش لاقي ملف الاختبار: %v", err)
	}
	c := exec.Command(exe, "-test.run=TestHandoffChildProcess", "-test.v")
	c.Env = append(os.Environ(),
		"LTB_HANDOFF_CHILD=1",
		"LTB_HANDOFF_DIR="+dir,
		"LTB_HANDOFF_PORT="+strconv.Itoa(port),
		"LTB_HANDOFF_MODE="+mode,
	)
	c.Stdout = os.Stderr
	c.Stderr = os.Stderr
	if err := c.Start(); err != nil {
		t.Fatalf("مش قادر أفتح العملية التانية: %v", err)
	}
	t.Cleanup(func() {
		if c.Process != nil {
			c.Process.Kill()
		}
		c.Wait()
	})
	return c
}

// handoffTestEnv: المرفوعة ماسكة القفل وبتسمع على البورت.
func handoffTestEnv(t *testing.T) (dir string, port int, restore func()) {
	t.Helper()
	dir = t.TempDir()
	oldDir, oldPref := dataDirPath(), prefPort
	setDataDir(dir)
	port = freePort(t)
	prefPort = port
	panelMu.Lock()
	oldLn, oldMux := panelLn, panelMux
	panelMu.Unlock()
	restore = func() {
		closePanelListener()
		setDataDir(oldDir)
		prefPort = oldPref
		panelMu.Lock()
		panelLn, panelMux = oldLn, oldMux
		panelMu.Unlock()
		os.Remove(filepath.Join(dir, "panel.lock"))
	}
	return dir, port, restore
}

func lockHolder(dir string) int {
	b, err := os.ReadFile(filepath.Join(dir, "panel.lock"))
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid
}

// TestHandoffRealProcessTakesOverLockAndPort: المرفوعة بتفتح العادية، بتسلّمها
// القفل والبورت، والعادية بتخدم فعلًا. الاختبار بيفشل لو أي خطوة اتشالت.
func TestHandoffRealProcessTakesOverLockAndPort(t *testing.T) {
	dir, port, restore := handoffTestEnv(t)
	defer restore()

	if !acquireSingle() {
		t.Fatal("مش قادر آخد القفل في بداية الاختبار")
	}
	ln, _, err := bindLocal(port)
	if err != nil {
		t.Fatalf("المرفوعة مش قادرة تسمع على البورت %d: %v", port, err)
	}
	panelMux = http.NotFoundHandler()
	setPanelListener(ln)
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	if !portAnswers(port) {
		t.Fatal("المرفوعة مش بتسمع أصلًا قبل التسليم")
	}

	child := startChild(t, dir, port, "serve")
	prev := os.Getpid()
	err = handoffUpdate(handoffOps{
		spawn: func() error { return nil }, // العملية اشتغلت فوق
		// بنمسك القفل شوية بعد ما نفتح العادية، زي المرفوعة الحقيقية:
		// العادية لازم تستنى القفل مش تخرج.
		release:   func() { time.Sleep(800 * time.Millisecond); releaseSingle() },
		closePort: closePanelListener,
		waitNew: func() bool {
			return waitForNormalInstance(prev, 100, func() { time.Sleep(100 * time.Millisecond) })
		},
		reopen:  reopenPanelListener,
		acquire: func() { acquireSingle() },
	})
	if err != nil {
		t.Fatalf("التسليم فشل والنسخة التانية شغالة: %v", err)
	}
	if child.Process == nil || child.Process.Pid == prev {
		t.Fatal("العملية التانية مش عملية جديدة")
	}
	in := readInstance()
	if in == nil {
		t.Fatal("مفيش ملف نسخة بعد التسليم")
	}
	if in.Pid != child.Process.Pid {
		t.Fatalf("ملف النسخة بيقول pid %d، والعملية اللي فتحناها %d", in.Pid, child.Process.Pid)
	}
	if !portAnswers(in.Port) {
		t.Fatalf("النسخة التانية ما بتردش على البورت %d", in.Port)
	}
	if lockHolder(dir) != child.Process.Pid {
		t.Fatalf("القفل مش مع النسخة التانية: صاحبه %d والمتوقع %d", lockHolder(dir), child.Process.Pid)
	}
	if portAnswers(port) != true {
		t.Fatal("البورت قفل بعد التسليم")
	}
}

// TestHandoffKeepsElevatedRunningWhenNormalNeverServes: لو العادية ما فتحتش،
// المرفوعة بترجع تاخد القفل والبورت وتفضل شغالة، وبترجع خطأ صريح.
func TestHandoffKeepsElevatedRunningWhenNormalNeverServes(t *testing.T) {
	dir, port, restore := handoffTestEnv(t)
	defer restore()

	if !acquireSingle() {
		t.Fatal("مش قادر آخد القفل في بداية الاختبار")
	}
	ln, _, err := bindLocal(port)
	if err != nil {
		t.Fatalf("المرفوعة مش قادرة تسمع: %v", err)
	}
	panelMux = http.NotFoundHandler()
	setPanelListener(ln)
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))

	startChild(t, dir, port, "idle")
	prev := os.Getpid()
	err = handoffUpdate(handoffOps{
		spawn:     func() error { return nil },
		release:   releaseSingle,
		closePort: closePanelListener,
		waitNew: func() bool {
			return waitForNormalInstance(prev, 10, func() { time.Sleep(50 * time.Millisecond) })
		},
		reopen:  reopenPanelListener,
		acquire: func() { acquireSingle() },
	})
	if err == nil {
		t.Fatal("ادّعى إن التسليم نجح والنسخة التانية ما فتحتش")
	}
	if !strings.Contains(err.Error(), "رجعت أشتغل") {
		t.Fatalf("رسالة الفشل مش واضحة للمستخدم: %v", err)
	}
	if !portAnswers(port) {
		t.Fatal("البورت فضل مقفول: الجهاز بقى من غير نسخة شغالة")
	}
	if lockHolder(dir) != prev {
		t.Fatalf("القفل ما رجعش للمرفوعة: صاحبه %d والمتوقع %d", lockHolder(dir), prev)
	}
	if acquireSingle() {
		t.Fatal("المرفوعة مش ماسكة القفل بعد الرجوع")
	}
}

// TestHandoffOrder: الترتيب هو اللي بيمنع الجمود. لو اتغيّر الاختبار يفشل.
func TestHandoffOrder(t *testing.T) {
	var seq []string
	err := handoffUpdate(handoffOps{
		spawn:     func() error { seq = append(seq, "spawn"); return nil },
		release:   func() { seq = append(seq, "release") },
		closePort: func() { seq = append(seq, "closePort") },
		waitNew:   func() bool { seq = append(seq, "waitNew"); return true },
		reopen:    func() error { seq = append(seq, "reopen"); return nil },
		acquire:   func() { seq = append(seq, "acquire") },
	})
	if err != nil {
		t.Fatalf("تسليم سليم رجع خطأ: %v", err)
	}
	want := "spawn,release,closePort,waitNew"
	if strings.Join(seq, ",") != want {
		t.Fatalf("الترتيب غلط: %s بدل %s", strings.Join(seq, ","), want)
	}
}

// TestHandoffFailureOrder: لو ما ردّتش، لازم reopen وبعدها acquire قبل الرسالة.
func TestHandoffFailureOrder(t *testing.T) {
	var seq []string
	err := handoffUpdate(handoffOps{
		spawn:     func() error { seq = append(seq, "spawn"); return nil },
		release:   func() { seq = append(seq, "release") },
		closePort: func() { seq = append(seq, "closePort") },
		waitNew:   func() bool { seq = append(seq, "waitNew"); return false },
		reopen:    func() error { seq = append(seq, "reopen"); return nil },
		acquire:   func() { seq = append(seq, "acquire") },
	})
	if err == nil {
		t.Fatal("التسليم الفاشل رجع نجاح")
	}
	want := "spawn,release,closePort,waitNew,reopen,acquire"
	if strings.Join(seq, ",") != want {
		t.Fatalf("ترتيب الفشل غلط: %s بدل %s", strings.Join(seq, ","), want)
	}
}

// TestStartupLockWaitsOnlyForTakeover: النسخة العادية بتخرج زي الأول،
// والنسخة اللي فتحها الزرار هي بس اللي بتستنى القفل.
func TestStartupLockWaitsOnlyForTakeover(t *testing.T) {
	calls := 0
	normal := func() bool { calls++; return false }
	if startupLock([]string{"app"}, normal, 5, func() {}) {
		t.Fatal("نسخة عادية ادّعت إنها خدت القفل")
	}
	if calls != 1 {
		t.Fatalf("النسخة العادية حاولت %d مرة، المفروض مرة واحدة وتخرج", calls)
	}

	calls = 0
	takeover := func() bool { calls++; return calls >= 3 }
	if !startupLock([]string{"app", takeoverFlag}, takeover, 5, func() {}) {
		t.Fatal("نسخة الزرار ما استنتش لحد ما القفل يتحرر")
	}
	if calls != 3 {
		t.Fatalf("عدد المحاولات %d والمفروض 3", calls)
	}

	calls = 0
	if startupLock([]string{"app", takeoverFlag}, func() bool { calls++; return false }, 2, func() {}) {
		t.Fatal("ادّعى إنه خد القفل والقفل ماسكاه نسخة حية")
	}
	if calls != 3 {
		t.Fatalf("المحاولات %d والمفروض 3 (واحدة + محاولتين انتظار)", calls)
	}
}

// TestMainStartupUsesTakeoverLock: المسار اللي في main لازم يعدّي على startupLock،
// والزرار لازم يفتح النسخة العادية بعلامة الاستلام. الاختبار بيفشل لو الاتنين اتشالوا.
func TestMainStartupUsesTakeoverLock(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "startupLock(os.Args, acquireSingle") {
		t.Fatal("main مش بيعدّي على startupLock: علامة --takeover-update بقت بلا أثر")
	}
	if strings.Contains(string(src), "gotLock := acquireSingle()") {
		t.Fatal("main لسه بياخد القفل مباشرة من غير مسار الاستلام")
	}
	el, err := os.ReadFile("elevate_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(el), `exec.Command("explorer.exe", exe, takeoverFlag)`) {
		t.Fatal("الزرار مش بيفتح النسخة العادية بعلامة الاستلام")
	}
}
