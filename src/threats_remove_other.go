//go:build !windows

package main

import "time"

func removeThreatFromDevice(id int64, now time.Time) map[string]any {
	return map[string]any{"ok": false, "why": "إزالة التهديدات متاحة على ويندوز بس."}
}
