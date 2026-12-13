//go:build windows

package main

import (
	"os/exec"
	"strconv"
	"strings"
)

// processAlive: هل العملية لسه موجودة في النظام؟ (ويندوز — عن طريق tasklist)
func processAlive(pid int) bool {
	out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), strconv.Itoa(pid))
}
