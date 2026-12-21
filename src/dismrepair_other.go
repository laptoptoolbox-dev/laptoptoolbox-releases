//go:build !windows

package main

// 1.4.48: إصلاح مكوّنات ويندوز مالوش معنى على غير ويندوز.

import (
	"errors"
	"time"
)

func probeNet(host string, timeout time.Duration) string { return "" }

func runDismStep(step string) (int, string, string) {
	return -1, "", errors.New("إصلاح مكوّنات ويندوز بيتعمل على ويندوز بس").Error()
}
