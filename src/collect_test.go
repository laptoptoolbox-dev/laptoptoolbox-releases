package main

import (
	"sync/atomic"
	"testing"
	"time"
)

// X1: collect() ما ترجعش قبل ما كل القياسات تخلص.
func TestCollectWaitsForAllProbes(t *testing.T) {
	old := probeRun
	t.Cleanup(func() { probeRun = old })

	var started, finished atomic.Int64
	probeRun = func(key string, timeout time.Duration) Probe {
		started.Add(1)
		time.Sleep(120 * time.Millisecond)
		finished.Add(1)
		return Probe{OK: true, Check: key, Provider: "test"}
	}

	start := time.Now()
	r := collect()
	took := time.Since(start)

	if got := started.Load(); got != 8 {
		t.Fatalf("عدد القياسات اللي بدأت = %d، المفروض 8", got)
	}
	if s, f := started.Load(), finished.Load(); s != f {
		t.Fatalf("collect رجعت و%d قياس لسه شغال", s-f)
	}
	for _, p := range []Probe{r.Disks, r.Physical, r.Battery, r.Wear, r.Startup, r.Procs, r.Events, r.Mem} {
		if !p.OK || p.Check == "" {
			t.Fatalf("فيه قياس رجع فاضي بعد ما collect خلصت: %+v", p)
		}
	}
	if took < 120*time.Millisecond {
		t.Fatalf("collect رجعت بسرعة أكتر من أي قياس (%v)", took)
	}
	if running, _, _, _ := progressSnapshot(); len(running) != 0 {
		t.Fatalf("scanRunning لسه فيه قياسات: %v", running)
	}
}
