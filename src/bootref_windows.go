//go:build windows

package main

// 1.4.51: وقت تشغيل الويندوز الحالي — من GetTickCount64 الموجودة أصلًا في
// probe_native_windows.go.

import "time"

// bootTimeNow: لحظة تشغيل ويندوز = دلوقتي ناقص مدة التشغيل.
func bootTimeNow() (time.Time, bool) {
	r, _, _ := procGetTickCount64.Call()
	ms := int64(uint32(r)) | int64(uint32(uint64(r)>>32))<<32
	if ms <= 0 {
		return time.Time{}, false
	}
	return time.Now().Add(-time.Duration(ms) * time.Millisecond), true
}
