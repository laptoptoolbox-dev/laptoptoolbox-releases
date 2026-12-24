//go:build windows

package main

// 1.4.58 (مراجعة QA): الملف المفتوح بيتعرف قبل محاولة الحذف، مش بعد ما الحذف
// يفشل. بنفتحه بمشاركة صفر (share mode 0) — لو نجح، مفيش حد ماسكه؛ لو فشل،
// يبقى مستخدم دلوقتي، وبيتخطى وبيتسجل بدل ما نعدّي عليه.

import (
	"syscall"
	"unsafe"
)

var procCreateFileW = kernel32.NewProc("CreateFileW")

const (
	genericRead    = 0x80000000
	openExisting   = 3
	fileAttrNormal = 0x80
	invalidHandleV = ^uintptr(0)
)

func fileInUse(p string) bool {
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return false
	}
	h, _, _ := procCreateFileW.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(genericRead),
		0, // مشاركة صفر: لو حد ماسك الملف، النداء بيفشل
		0,
		uintptr(openExisting),
		uintptr(fileAttrNormal),
		0,
	)
	if h == invalidHandleV {
		return true
	}
	procCloseHandle.Call(h)
	return false
}
