//go:build windows

package main

// 1.4.51: منع نوم الجهاز وإطفاء الشاشة أثناء أي مهمة شغالة (تحديث ويندوز،
// نقطة استعادة، إصلاح مكوّنات، نسخة احتياطية، فحص). بيستخدم نفس ثوابت
// SetThreadExecutionState الموجودة في keepawake_windows.go، وبيشتغل على
// thread مثبّت (runtime.LockOSThread) لأن الحالة بتتعلق بالـthread.

import (
	"runtime"
	"sync"
	"time"
)

var (
	sleepGuardMu   sync.Mutex
	sleepGuardStop chan struct{}
)

// sleepGuardOn: يمنع النوم ما دام فيه مهمة شغالة، وبيرجّع الحالة بعدها.
func sleepGuardOn() {
	sleepGuardMu.Lock()
	defer sleepGuardMu.Unlock()
	if sleepGuardStop != nil {
		return
	}
	stop := make(chan struct{})
	sleepGuardStop = stop
	go func() {
		runtime.LockOSThread()
		held := false
		for {
			select {
			case <-stop:
				if held {
					setExecState(esContinuous)
				}
				runtime.UnlockOSThread()
				return
			default:
			}
			busy := idleBusyCore()
			if busy && !held {
				setExecState(esContinuous | esSystemRequired | esDisplayRequired)
				held = true
				logEv("sleep-guard-on", nil)
			} else if !busy && held {
				setExecState(esContinuous)
				held = false
				logEv("sleep-guard-off", nil)
			}
			time.Sleep(10 * time.Second)
		}
	}()
}
