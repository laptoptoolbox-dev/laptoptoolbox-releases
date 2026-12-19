package main

// 1.4.63: التحديث من غير ضغطة — اللي بنحميه هنا هو قرار التطبيق: مبيطبّقش
// والتحديث شغال، وبيطبّق لما الدنيا ساكنة.

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestAutoUpdateDeferredWhilePanelActive(t *testing.T) {
	old := lastPing.Load()
	lastPing.Store(time.Now().UnixNano())
	t.Cleanup(func() { lastPing.Store(old) })
	if why := autoUpdateBusyWhy(time.Now()); why == "" {
		t.Fatal("اللوحة مفتوحة والتحديث مش مستني — لازم يستنى")
	}
	lastPing.Store(time.Now().Add(-2 * autoUpdateIdle).UnixNano())
	if why := autoUpdateBusyWhy(time.Now()); why != "" {
		t.Fatalf("لسه مستني بعد ما اللوحة سابت: %s", why)
	}
}

func TestAutoUpdateNoManifestNoWork(t *testing.T) {
	old := appCfg
	appCfg = config{}
	t.Cleanup(func() { appCfg = old })
	var p atomic.Int64
	oldPing := lastPing.Load()
	lastPing.Store(p.Load())
	t.Cleanup(func() { lastPing.Store(oldPing) })
	if got := autoUpdateTick(time.Now()); got != "" {
		t.Fatalf("اشتغل من غير عنوان تحديث: %q", got)
	}
}
