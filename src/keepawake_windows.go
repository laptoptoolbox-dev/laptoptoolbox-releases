//go:build windows

package main

import (
	"runtime"
	"sync"
	"syscall"
)

// منع نوم الجهاز وقفل الشاشة أثناء الجلسة بس، وبعدها رجوع للإعداد الطبيعي.
// SetThreadExecutionState بتتعلق بالـthread، عشان كده بنقفل الـthread في goroutine
// مخصوصة تفضل عايشة طول الجلسة.

var (
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	procSetThreadExecutionState = kernel32.NewProc("SetThreadExecutionState")

	awakeMu   sync.Mutex
	awakeStop chan struct{}
)

const (
	esContinuous      = 0x80000000
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002
)

func setExecState(flags uintptr) {
	procSetThreadExecutionState.Call(flags)
}

func keepAwake(on bool) {
	awakeMu.Lock()
	defer awakeMu.Unlock()
	if on {
		if awakeStop != nil {
			return
		}
		stop := make(chan struct{})
		awakeStop = stop
		flags := uintptr(esContinuous | esSystemRequired)
		if appCfg.KeepScreenOn {
			flags |= esDisplayRequired
		}
		go func() {
			runtime.LockOSThread()
			setExecState(flags)
			<-stop
			setExecState(esContinuous) // رجوع زي ما كان
			runtime.UnlockOSThread()
		}()
		return
	}
	if awakeStop != nil {
		close(awakeStop)
		awakeStop = nil
	}
}
