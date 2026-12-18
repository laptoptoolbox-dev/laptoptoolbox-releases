//go:build !windows

package main

// 1.4.51: وقت تشغيل النظام على غير ويندوز — من /proc/uptime (للاختبار).

import (
	"os"
	"strconv"
	"strings"
	"time"
)

func bootTimeNow() (time.Time, bool) {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return time.Time{}, false
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return time.Time{}, false
	}
	secs, err := strconv.ParseFloat(f[0], 64)
	if err != nil || secs <= 0 {
		return time.Time{}, false
	}
	return time.Now().Add(-time.Duration(secs * float64(time.Second))), true
}
