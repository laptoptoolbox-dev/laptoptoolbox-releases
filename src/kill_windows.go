//go:build windows

package main

import "syscall"

// terminateOtherInstance: النسخة المرفوعة بتنهي عملية النسخة العادية اللي ماسكة
// المكان. نهي لعملية نعرف pid بتاعها، مش taskkill ولا رسالة للمستخدم.
func terminateOtherInstance(pid int) error {
	if pid <= 0 {
		return syscall.EINVAL
	}
	const processTerminate = 0x0001
	h, err := syscall.OpenProcess(processTerminate, false, uint32(pid))
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	return syscall.TerminateProcess(h, 0)
}
