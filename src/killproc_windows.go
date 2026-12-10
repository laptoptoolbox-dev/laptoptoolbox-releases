//go:build windows

package main

import (
	"os/exec"
	"strconv"
	"syscall"
)

// killProcessTree: بيقتل powershell وشجرة العمليات اللي فتحها.
func killProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := strconv.Itoa(cmd.Process.Pid)
	k := exec.Command("taskkill", "/F", "/T", "/PID", pid)
	k.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = k.Run()
	_ = cmd.Process.Kill()
}
