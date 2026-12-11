//go:build !windows

package main

import "time"

// القياسات المباشرة دي لويندوز بس؛ على أي نظام تاني البرنامج بيرجع لـPowerShell
// (واللي بيفشل بسرعة هناك لأنه غير مدعوم أصلًا).
func nativeProbe(key string, timeout time.Duration) (Probe, bool) { return Probe{}, false }
