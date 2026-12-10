//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

var procCreateFileProbe = modkernel32.NewProc("CreateFileW")

const (
	probeGenericRead = 0x80000000
	probeDelete      = 0x00010000
	probeOpenExist   = 3
	probeAttrNormal  = 0x80
)

// openForDeleteWindows: بيفتح الملف بصلاحية حذف ومشاركة صفر، وبعدين يقفل
// المقبض فورًا. مفيش حذف. الفشل بيرجّع كود ويندوز كنص عشان recycleErrArabic
// يفهمه (access is denied / being used by another process).
func openForDeleteWindows(p string) error {
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return err
	}
	h, _, e := procCreateFileProbe.Call(uintptr(unsafe.Pointer(ptr)),
		uintptr(probeGenericRead|probeDelete), 0, 0, uintptr(probeOpenExist), uintptr(probeAttrNormal), 0)
	if h == uintptr(syscall.InvalidHandle) || h == 0 {
		if e != nil && e != syscall.Errno(0) {
			return fmt.Errorf("%v (كود %d)", e, uint32(e.(syscall.Errno)))
		}
		return syscall.EINVAL
	}
	syscall.CloseHandle(syscall.Handle(h))
	return nil
}

// currentUserSID: SID المستخدم اللي البرنامج شغال تحته، من whoami (قراءة بس).
func currentUserSID() string {
	c := exec.Command("whoami.exe", "/user", "/fo", "csv", "/nh")
	hideWindow(c)
	out, err := c.Output()
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(out))
	// الشكل: "HOST\user","S-1-5-21-..."
	parts := strings.Split(s, `","`)
	if len(parts) < 2 {
		return ""
	}
	return strings.Trim(parts[len(parts)-1], `" `)
}
