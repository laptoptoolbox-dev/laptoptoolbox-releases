//go:build !windows

package main

// غير ويندوز: نفس العقد بملف قفل. لو صاحب الملف ميّت، القفل بيتاخد مكانه.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var singlePath string

func acquireSingle() bool {
	p := filepath.Join(dataDirPath(), "panel.lock")
	own := func() bool {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return false
		}
		fmt.Fprintf(f, "%d\n", os.Getpid())
		f.Close()
		singlePath = p
		return true
	}
	if own() {
		return true
	}
	if b, err := os.ReadFile(p); err == nil {
		if pid, e := strconv.Atoi(strings.TrimSpace(string(b))); e == nil && pid > 0 {
			if pid == os.Getpid() {
				return false // القفل معانا إحنا خلاص في نفس العملية
			}
			if procAlive(pid) {
				return false // صاحبه حي
			}
		}
	}
	logEv("stale-lock-taken", map[string]any{"file": "panel.lock"})
	os.Remove(p)
	return own()
}

func releaseSingle() {
	if singlePath != "" {
		os.Remove(singlePath)
		singlePath = ""
	}
}

func fatalBox(msg string) { fmt.Fprintln(os.Stderr, msg) }
