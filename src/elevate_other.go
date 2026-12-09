//go:build !windows

package main

import "errors"

func relaunchElevated(string, []string) error {
	return errors.New("رفع الصلاحية بيشتغل على ويندوز بس")
}
