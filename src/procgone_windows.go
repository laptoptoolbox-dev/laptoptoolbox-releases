//go:build windows

package main

// 1.4.43: هل العملية اتقفلت فعلًا؟ — ويندوز.

import (
	"errors"
	"syscall"
)

// procGone: true يعني العملية مش موجودة أو خلصت. بنستخدمه بعد أي محاولة إنهاء
// عشان نتأكد إن الملف مبقاش ماسك قبل ما نلمسه.
func procGone(pid int) bool {
	if pid <= 0 {
		return true
	}
	const (
		processQueryLimitedInformation = 0x1000
		stillActive                    = 259
	)
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		// خطأ «PID غير موجود» = خلصت خلاص. أي خطأ تاني (صلاحية مثلًا) مش دليل
		// على إنها قفلت، فبنقول لسه موجودة.
		var errno syscall.Errno
		if errors.As(err, &errno) && errno == syscall.EINVAL {
			return true
		}
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code != stillActive
}
