//go:build windows

package main

// lockFileExclusive: بيفتح الملف بمشاركة صفر (محدش يقدر يقرا/يكتب/يمسح)،
// عشان اختبار «الملف المفتوح بيتخطى» يبقى حتمي على ويندوز.
import "syscall"

func lockFileExclusive(p string) (syscall.Handle, error) {
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return 0, err
	}
	h, e := syscall.CreateFile(ptr, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if e != nil {
		return 0, e
	}
	return h, nil
}

func closeLocked(h syscall.Handle) { syscall.CloseHandle(h) }
