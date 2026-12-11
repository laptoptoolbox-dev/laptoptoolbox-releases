package main

// QA gate, round 2 — tests for the four protections the builder admits are untested.

import (
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestQAPanicIsNotReportedAsTimeout(t *testing.T) {
	old := opsRunCommand
	t.Cleanup(func() { opsRunCommand = old })
	opsRunCommand = func(c *command) (map[string]any, error) { panic("qa boom") }
	start := time.Now()
	_, err := runCommandBounded(&command{ID: strings.Repeat("ab", 16), Cmd: "ping"}, 30*time.Second)
	el := time.Since(start)
	if err == nil {
		t.Fatal("الـpanic رجع نجاح")
	}
	if el > 5*time.Second {
		t.Fatalf("الـpanic استنى المهلة (%v) بدل ما يرجّع خطأ فورًا", el)
	}
	if strings.Contains(err.Error(), "المهلة") {
		t.Fatalf("الـpanic اتبلّغ عنه كأنه مهلة: %v", err)
	}
}

func TestQAHeartbeatKeepsLoopFresh(t *testing.T) {
	chanMu.Lock()
	oldStop, oldDone, oldLast := chanStop, chanDone, chanLastAt
	chanStop = make(chan struct{})
	chanDone = make(chan struct{})
	chanLastAt = time.Now().Add(-(chanStaleAfter + 10*time.Second))
	chanMu.Unlock()
	defer func() {
		chanMu.Lock()
		chanStop, chanDone, chanLastAt = oldStop, oldDone, oldLast
		chanMu.Unlock()
	}()
	if !channelStale(time.Now()) {
		t.Fatal("الحالة الابتدائية المفروضة مش واقفة — الاختبار مش بيختبر حاجة")
	}
	chanHeartbeat()
	if channelStale(time.Now()) {
		t.Fatal("نبضة القلب مش بتمنع اعتبار الحلقة واقفة")
	}
}

func TestQAMarkSeenIsAtomic(t *testing.T) {
	id := strings.Repeat("9", 32)
	var wins int32
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if markSeenIfNew(id) {
				atomic.AddInt32(&wins, 1)
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d حلقة قبلت نفس الأمر بدل واحدة", wins)
	}
}

// A regression to two locks (check, then record) is invisible to any
// concurrency test — it missed in 300 ids x 32 goroutines. So assert the
// shape of the function in the source itself.
func TestQAMarkSeenStaysSingleLocked(t *testing.T) {
	b, err := os.ReadFile("channel.go")
	if err != nil {
		t.Fatalf("مش قادر أقرا channel.go: %v", err)
	}
	s := string(b)
	i := strings.Index(s, "func markSeenIfNew(")
	if i < 0 {
		t.Fatal("markSeenIfNew مش موجود")
	}
	body := s[i:]
	if j := strings.Index(body, "\n}\n"); j > 0 {
		body = body[:j]
	}
	if !strings.Contains(body, "chanMu.Lock()") {
		t.Fatal("markSeenIfNew مابياخدش القفل")
	}
	for _, bad := range []string{"isSeen(", "rememberSeen("} {
		if strings.Contains(body, bad) {
			t.Fatalf("markSeenIfNew بيرجع لطريقة القفلين (%s)", bad)
		}
	}
}
