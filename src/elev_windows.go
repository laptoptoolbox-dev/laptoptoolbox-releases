//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	modadvapi32             = syscall.NewLazyDLL("advapi32.dll")
	procOpenProcessToken    = modadvapi32.NewProc("OpenProcessToken")
	procGetTokenInformation = modadvapi32.NewProc("GetTokenInformation")
)

// isElevated: بنسأل ويندوز عن TokenElevation (R7). لو ما قدرناش نحدد، بنعتبره
// مرفوع — فشل آمن للجهة الصح: التحديث بيترفض بدل ما يتنفّذ بصلاحية مدير.
// elevationReport: (مرفوع؟، نعرف؟، سبب لو مش عارفين). المصدر الوحيد لحالة الصلاحية.
func elevationReport() (bool, bool, string) {
	b, why := tokenElevatedRaw()
	if why != "" {
		return false, false, why
	}
	return b, true, ""
}

// isElevated: لما الحالة مش معروفة بترجّع true — فشل آمن للجهة الصح (التحديث
// بيترفض بدل ما يتنفّذ بصلاحية مدير). وelevationReport هي اللي بتقول للمستخدم
// إننا مش عارفين، بدل false ساكتة.
func isElevated() bool {
	b, known, _ := elevationReport()
	if !known {
		return true
	}
	return b
}

// tokenElevatedRaw: TokenElevation على توكن العملية نفسها — مش عضوية Administrators
// ولا أي فحص تاني.
func tokenElevatedRaw() (bool, string) {
	const (
		tokenQuery     = 0x0008
		tokenElevation = 20
	)
	p, err := syscall.GetCurrentProcess()
	if err != nil {
		return false, "مش قادر أفتح العملية الحالية"
	}
	var tok syscall.Token
	r, _, _ := procOpenProcessToken.Call(uintptr(p), uintptr(tokenQuery), uintptr(unsafe.Pointer(&tok)))
	if r == 0 {
		return false, "مش قادر أقرا توكن العملية"
	}
	defer tok.Close()
	var elev uint32
	var n uint32
	r2, _, _ := procGetTokenInformation.Call(uintptr(tok), uintptr(tokenElevation), uintptr(unsafe.Pointer(&elev)), unsafe.Sizeof(elev), uintptr(unsafe.Pointer(&n)))
	if r2 == 0 {
		return false, "مش قادر أقرا TokenElevation"
	}
	return elev != 0, ""
}
