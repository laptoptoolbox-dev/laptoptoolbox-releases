//go:build !windows

package main

import (
	"fmt"
	"os"
)

// procImagePath: مسار الملف التنفيذي لعملية بالـPID (R8).
func procImagePath(pid int) (string, bool) {
	if pid <= 0 {
		return "", false
	}
	p, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return "", false
	}
	return p, true
}

// procAlive: العملية لسه موجودة؟
func procAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscallSignalZero) == nil
}
