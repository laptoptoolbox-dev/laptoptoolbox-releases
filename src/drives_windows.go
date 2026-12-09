//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	procGetLogicalDrives = modkernel32.NewProc("GetLogicalDrives")
	procGetDriveTypeW    = modkernel32.NewProc("GetDriveTypeW")
)

const driveFixed = 3 // DRIVE_FIXED

// fixedDriveRoots: جذور الأقراص الثابتة الموجودة فعلًا، زي C:\ و D:\.
// الأقراص اللي مش موجودة أو مش ثابتة (فلاشة، شبكة، سواقة أقراص) بتتخطى.
func fixedDriveRoots() []string {
	mask, _, _ := procGetLogicalDrives.Call()
	out := []string{}
	for i := 0; i < 26; i++ {
		if mask&(uintptr(1)<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, err := syscall.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		t, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(p)))
		if t != driveFixed {
			continue
		}
		out = append(out, root)
	}
	return out
}
