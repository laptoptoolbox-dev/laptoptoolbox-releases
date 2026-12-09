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
func isElevated() bool {
	const (
		tokenQuery     = 0x0008
		tokenElevation = 20
	)
	p, err := syscall.GetCurrentProcess()
	if err != nil {
		return true
	}
	var tok syscall.Token
	r, _, _ := procOpenProcessToken.Call(uintptr(p), uintptr(tokenQuery), uintptr(unsafe.Pointer(&tok)))
	if r == 0 {
		return true
	}
	defer tok.Close()
	var elev uint32
	var n uint32
	r2, _, _ := procGetTokenInformation.Call(uintptr(tok), uintptr(tokenElevation), uintptr(unsafe.Pointer(&elev)), unsafe.Sizeof(elev), uintptr(unsafe.Pointer(&n)))
	if r2 == 0 {
		return true
	}
	return elev != 0
}
