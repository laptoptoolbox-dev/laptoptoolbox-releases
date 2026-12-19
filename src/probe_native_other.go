//go:build !windows

package main

import "time"

// القياسات المباشرة دي لويندوز بس؛ على أي نظام تاني البرنامج بيرجع لـPowerShell
// (واللي بيفشل بسرعة هناك لأنه غير مدعوم أصلًا).
func nativeProbe(key string, timeout time.Duration) (Probe, bool) { return Probe{}, false }

// memTotalFree: مش متاح برّه ويندوز.
func memTotalFree() (int64, int64, bool) { return 0, 0, false }
