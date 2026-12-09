//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	modshell32             = syscall.NewLazyDLL("shell32.dll")
	procSHEmptyRecycleBinW = modshell32.NewProc("SHEmptyRecycleBinW")
	procSHQueryRecycleBinW = modshell32.NewProc("SHQueryRecycleBinW")
)

type shQueryRBInfo struct {
	cbSize      uint32
	i64NumItems int64
	i64Size     int64
}

// recycleBinQuery: حجم وعدد عناصر سلة المحذوفات للمستخدم الحالي، من غير صلاحية مدير.
func recycleBinQuery(driveLetter string) (bytes int64, items int64, err error) {
	root := driveLetter + ":\\"
	p, perr := syscall.UTF16PtrFromString(root)
	if perr != nil {
		return 0, 0, perr
	}
	var info shQueryRBInfo
	info.cbSize = uint32(unsafe.Sizeof(info))
	r, _, _ := procSHQueryRecycleBinW.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&info)))
	if r != 0 {
		return 0, 0, fmt.Errorf("ويندوز رفض قراءة سلة المحذوفات (كود 0x%x)", r)
	}
	return info.i64Size, info.i64NumItems, nil
}

// recycleBinEmpty: بتفضي سلة المستخدم الحالي من غير رفع صلاحية.
func recycleBinEmpty(driveLetter string) error {
	root := driveLetter + ":\\"
	p, perr := syscall.UTF16PtrFromString(root)
	if perr != nil {
		return perr
	}
	const (
		sherbNoConfirmation = 0x00000001
		sherbNoProgressUI   = 0x00000002
		sherbNoSound        = 0x00000004
	)
	flags := uintptr(sherbNoConfirmation | sherbNoProgressUI | sherbNoSound)
	r, _, _ := procSHEmptyRecycleBinW.Call(0, uintptr(unsafe.Pointer(p)), flags)
	if r != 0 {
		return fmt.Errorf("ويندوز رفض تفريغ سلة المحذوفات (كود 0x%x)", r)
	}
	return nil
}
