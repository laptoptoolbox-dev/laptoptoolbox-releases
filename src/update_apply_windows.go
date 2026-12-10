//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// spawnDetached بيشغّل نسخة من البرنامج من غير نافذة ومن غير ما تفضل مربوطة بالأب،
// وبيرجّع PID العملية عشان نقدر نقفلها لو احتجنا نرجّع النسخة القديمة.
func spawnDetached(path string, args ...string) (int, error) {
	cmd := exec.Command(path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000008} // DETACHED_PROCESS
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}
