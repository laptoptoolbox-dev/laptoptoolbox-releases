//go:build !windows

package main

import "errors"

func terminateOtherInstance(int) error {
	return errors.New("إنهاء نسخة تانية بيشتغل على ويندوز بس")
}
