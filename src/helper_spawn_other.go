//go:build !windows

package main

import "errors"

func init() {
	helperSpawnHook = func(bool) error {
		return errors.New("جلسة المساعدة المرفوعة متاحة على ويندوز بس")
	}
}
