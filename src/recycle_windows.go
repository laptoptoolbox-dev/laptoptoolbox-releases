//go:build windows

package main

import (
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

// recycleBinQueryRoot: حجم وعدد عناصر سلة المحذوفات للمستخدم الحالي على قرص
// واحد، من غير صلاحية مدير. الجذر بيكون زي C:\ أو D:\.
func recycleBinQueryRoot(root string) (bytes int64, items int64, err error) {
	p, perr := syscall.UTF16PtrFromString(root)
	if perr != nil {
		return 0, 0, perr
	}
	var info shQueryRBInfo
	info.cbSize = uint32(unsafe.Sizeof(info))
	r, _, _ := procSHQueryRecycleBinW.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&info)))
	if r != 0 {
		// 1.3.24: الكود الأصلي بيتحفظ كنوع خطأ عشان يظهر للمستخدم بتفسيره.
		return 0, 0, winCodeErr{Code: uint32(r), Op: "ويندوز رفض قراءة سلة المحذوفات"}
	}
	return info.i64Size, info.i64NumItems, nil
}

// recycleBinEmptyRoot: بتفضي سلة المستخدم الحالي على قرص واحد من غير رفع صلاحية.
func recycleBinEmptyRoot(root string) error {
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
	return recycleEmptyResult(r)
}
