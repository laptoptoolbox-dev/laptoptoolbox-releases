package main

// اختبارات 1.4.6: الطابور مبيتعلّقش على أمر طويل.
// اللي بيتختبر: أمر طويل بيرد «بدأ» فورًا وبيكمّل في الخلفية وينشر نتيجته،
// أمر سريع بيرد بنتيجته على طول زي الأول، وأمر تاني وهو شغال بيترفض بوضوح.

import (
	"strings"
	"testing"
	"time"
)

func stubSlowCommand(t *testing.T, d time.Duration) {
	t.Helper()
	oldFirst := cmdFirstReply
	oldRun := opsRunCommand
	cmdFirstReply = 40 * time.Millisecond
	opsRunCommand = func(c *command) (map[string]any, error) {
		time.Sleep(d)
		return map[string]any{"n": 1}, nil
	}
	t.Cleanup(func() {
		cmdFirstReply = oldFirst
		opsRunCommand = oldRun
		bgFree()
	})
}

func waitPosts(t *testing.T, rt *capRT, n int, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		rt.mu.Lock()
		got := len(rt.posts)
		rt.mu.Unlock()
		if got >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("مستلمتش %d نتيجة في %v", n, within)
}

func TestSlowCommandDoesNotStallTheQueue(t *testing.T) {
	rt, priv := withResChannel(t)
	stubSlowCommand(t, 250*time.Millisecond)

	t0 := time.Now()
	c := runSigned(t, rt, "diag", "")
	took := time.Since(t0)
	if took > 200*time.Millisecond {
		t.Fatalf("دورة السحب استنّت الأمر الطويل %v — الطابور بيتوقف", took)
	}
	first := openResult(t, priv, c.ID, deviceID(), lastPost(t, rt))
	if s := str(first, "summary"); !strings.Contains(s, "بدأ التنفيذ") {
		t.Fatalf("أول رد مش «بدأ»: %q", s)
	}
	waitPosts(t, rt, 2, 3*time.Second)
	last := openResult(t, priv, c.ID, deviceID(), lastPost(t, rt))
	if s := str(last, "summary"); strings.Contains(s, "بدأ التنفيذ") {
		t.Fatalf("النتيجة النهائية ماجتش، فضل «بدأ» بس: %q", s)
	}
	if last["ok"] != true {
		t.Fatalf("النتيجة النهائية مش ناجحة: %v", last)
	}
	if bgTitle() != "" {
		t.Fatalf("الخلفية فضلت مشغولة بعد ما الأمر خلص: %q", bgTitle())
	}
}

func TestFastCommandStillAnswersDirectly(t *testing.T) {
	rt, priv := withResChannel(t)
	oldRun := opsRunCommand
	opsRunCommand = func(c *command) (map[string]any, error) { return map[string]any{"n": 1}, nil }
	t.Cleanup(func() { opsRunCommand = oldRun; bgFree() })

	c := runSigned(t, rt, "diag", "")
	res := openResult(t, priv, c.ID, deviceID(), lastPost(t, rt))
	if s := str(res, "summary"); strings.Contains(s, "بدأ التنفيذ") {
		t.Fatalf("أمر سريع اتحوّل لخلفية من غير داعي: %q", s)
	}
	if res["ok"] != true {
		t.Fatalf("الأمر السريع فشل: %v", res)
	}
	if bgTitle() != "" {
		t.Fatalf("الخلفية اتقفلتش بعد الأمر السريع: %q", bgTitle())
	}
}

func TestSecondCommandRefusedWhileOneRuns(t *testing.T) {
	rt, priv := withResChannel(t)
	stubSlowCommand(t, 400*time.Millisecond)

	c1 := runSigned(t, rt, "diag", "")
	first := openResult(t, priv, c1.ID, deviceID(), lastPost(t, rt))
	if s := str(first, "summary"); !strings.Contains(s, "بدأ التنفيذ") {
		t.Fatalf("الأول مش «بدأ»: %q", s)
	}

	// التاني بيوصل والتاني لسه شغال: بيترفض بكلام مفهوم، مش بيتعلّق.
	t0 := time.Now()
	c2 := runSigned(t, rt, "detail", "")
	if took := time.Since(t0); took > 200*time.Millisecond {
		t.Fatalf("الأمر التاني استنى %v بدل ما يترفض على طول", took)
	}
	res := openResult(t, priv, c2.ID, deviceID(), lastPost(t, rt))
	if res["ok"] == true {
		t.Fatalf("أمر تاني اتنفّذ والتاني شغال: %v", res)
	}
	if s := str(res, "summary"); !strings.Contains(s, "شغال") {
		t.Fatalf("الرفض مش واضح: %q", s)
	}

	// وبعد ما الأول يخلص، الخلفية بتفضى ونتيجته بتوصل.
	waitPosts(t, rt, 2, 3*time.Second)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && bgTitle() != "" {
		time.Sleep(10 * time.Millisecond)
	}
	if bgTitle() != "" {
		t.Fatalf("الخلفية فضلت مشغولة: %q", bgTitle())
	}
}
