package main

// 1.4.55: أي أمر له سقف زمني إجباري، والقناة بتتحرر لما يعدّاه، والتعليق بيتسجل.

import (
	"strings"
	"testing"
	"time"
)

// ١) أمر معلّق: القناة بترد فورًا، وبتتحرر لوحدها بعد السقف.
func Test1455HungCommandFreesChannel(t *testing.T) {
	oldMax, oldFirst, oldPub := cmdExecMax, cmdFirstReply, publishTimeout
	oldOps := opsRunCommand
	defer func() {
		cmdExecMax, cmdFirstReply, publishTimeout = oldMax, oldFirst, oldPub
		opsRunCommand = oldOps
		bgFree()
	}()
	cmdExecMax = 300 * time.Millisecond
	cmdFirstReply = 50 * time.Millisecond
	publishTimeout = 100 * time.Millisecond

	block := make(chan struct{})
	defer close(block)
	opsRunCommand = func(c *command) (map[string]any, error) {
		<-block // أمر بيعلّق للأبد
		return map[string]any{"ok": true}, nil
	}

	bgFree()
	start := time.Now()
	_, _, finished := runChannelCommand(&command{Cmd: "install-advice", ID: "h1", Ver: version})
	if finished {
		t.Fatal("أمر معلّق المفروض يرد «بدأ» ويكمّل في الخلفية")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("الرد اتأخر %v", d)
	}

	// بعد السقف لازم القناة تبقى حرة
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if bgTake("اختبار") {
			bgFree()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("القناة فضلت محجوزة بعد السقف — ده العيب اللي بنصلحه")
}

// ٢) التعليق بيتسجل باسم الأمر والمدة وآخر خطوة.
func Test1455TimeoutIsLogged(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)

	c := &command{Cmd: "install-advice", ID: "h2"}
	text := cmdStepText(c)
	if text == "" || text == "غير معروفة" {
		t.Fatalf("آخر خطوة مش معروفة: %q", text)
	}
	logEv("cmd-timeout", map[string]any{"id": "h2", "cmd": "install-advice", "secs": 120, "step": text})

	line, ok := repairLastLine(readLogEvents(0))
	if !ok || !strings.Contains(line, "اتعلّق") || !strings.Contains(line, "install-advice") {
		t.Fatalf("repair-last لازم يعرض التعليق: %q ok=%v", line, ok)
	}
	if !strings.Contains(line, "القناة اتحررت") {
		t.Fatalf("السطر لازم يقول إن القناة اتحررت: %q", line)
	}
}

// ٣) تعليق النشر نفسه مايحجزش القناة.
func Test1455PublishHangDoesNotBlock(t *testing.T) {
	oldMax, oldFirst, oldPub := cmdExecMax, cmdFirstReply, publishTimeout
	oldOps := opsRunCommand
	defer func() {
		cmdExecMax, cmdFirstReply, publishTimeout = oldMax, oldFirst, oldPub
		opsRunCommand = oldOps
		bgFree()
	}()
	cmdExecMax = 5 * time.Second
	cmdFirstReply = 50 * time.Millisecond
	publishTimeout = 100 * time.Millisecond
	opsRunCommand = func(c *command) (map[string]any, error) { return map[string]any{"ok": true}, nil }

	bgFree()
	runChannelCommand(&command{Cmd: "ping", ID: "h3", Ver: version})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if bgTake("اختبار") {
			bgFree()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("القناة فضلت محجوزة بعد نتيجة ناجحة")
}

// ٤) السقف موجود في مكان واحد وبيغطي كل الأوامر.
func Test1455GlobalCapExists(t *testing.T) {
	if cmdExecMax <= 0 {
		t.Fatal("لازم يكون فيه سقف عام")
	}
	if cmdDeadline(&command{Cmd: "ping"}) != cmdExecMax {
		t.Fatal("أي أمر لازم ياخد السقف العام افتراضيًا")
	}
}
