//go:build !windows

package main

import (
	"fmt"
	"os"
	"strings"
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

// procAlive: العملية لسه موجودة وليست زومبي؟ الإشارة صفر بترجّع نجاح للزومبي كمان،
// فقفل ملف قديم كان بيفضل ماسك على عملية ميّتة ومافيش نسخة تقدر تقوم.
func procAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		if i := strings.LastIndex(string(b), ")"); i >= 0 {
			st := strings.TrimSpace(string(b[i+1:]))
			if st != "" && st[0] == 'Z' {
				return false
			}
			return true
		}
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscallSignalZero) == nil
}
