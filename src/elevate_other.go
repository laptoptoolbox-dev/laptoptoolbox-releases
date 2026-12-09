//go:build !windows

package main

import "errors"

// relaunchElevatedDetailed: على غير ويندوز مفيش رفع صلاحيات.
func relaunchElevatedDetailed(exe string, _ []string) (elevationAttempt, uintptr) {
	return elevationAttempt{Exe: exe, ShellErr: 0}, 0
}

func relaunchElevated(exe string, _ []string) error {
	return errors.New("رفع الصلاحية بيشتغل على ويندوز بس")
}

func childState(uintptr) (bool, uintptr) { return false, 0 }
func closeChildHandle(uintptr)           {}

func relaunchDeElevated(string) error {
	return errors.New("ده بيشتغل على ويندوز بس")
}
