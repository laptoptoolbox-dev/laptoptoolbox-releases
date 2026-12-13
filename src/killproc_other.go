//go:build !windows

package main

import "os/exec"

// killProcessTree: على غير ويندوز بنقتل العملية نفسها.
func killProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
