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
		//
		// 1.4.65 (رفض الجودة): ويندوز بيرجّع ERROR_INVALID_PARAMETER (87) لما
		// الـPID ما بقاش له عملية خالص، مش EINVAL. الكود القديم كان بيعدّي الـ87
		// على إنه «لسه شغالة»، فالمساعد كان بيستنى القديمة ٣٠ ثانية ويرفض
		// التحديث ويرجعها — يعني التحديث مستحيل على أي جهاز البرنامج فيه بيقفل
		// عادي. اتأكدنا من ده على ويندوز حقيقي: العملية خلصت (Wait رجع وملف
		// النسخة اتشال) وprocGone لسه بتقول حيّة.
		const (
			errInvalidParameter = syscall.Errno(87)   // ERROR_INVALID_PARAMETER
			errNotFound         = syscall.Errno(1168) // ERROR_NOT_FOUND
		)
		var errno syscall.Errno
		if errors.As(err, &errno) {
			switch errno {
			case syscall.EINVAL, errInvalidParameter, errNotFound:
				return true
			}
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
