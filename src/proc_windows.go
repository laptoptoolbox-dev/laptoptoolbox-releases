//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	modkernel32                    = syscall.NewLazyDLL("kernel32.dll")
	procQueryFullProcessImageNameW = modkernel32.NewProc("QueryFullProcessImageNameW")
)

// procImagePath: مسار الملف التنفيذي لعملية بالـPID (R8).
func procImagePath(pid int) (string, bool) {
	if pid <= 0 {
		return "", false
	}
	const processQueryLimitedInformation = 0x1000
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return "", false
	}
	defer syscall.CloseHandle(h)
	buf := make([]uint16, 2048)
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageNameW.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 || size == 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf[:size]), true
}

// procAlive: العملية لسه موجودة؟
func procAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	_, ok := procImagePath(pid)
	return ok
}
