//go:build !windows

package main

import "syscall"

// processAlive: هل العملية لسه موجودة في النظام؟ (لينكس/ماك)
func processAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}
