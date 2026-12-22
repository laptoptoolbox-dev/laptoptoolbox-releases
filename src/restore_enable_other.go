//go:build !windows

package main

// 1.4.44: حماية النظام مالها معنى على غير ويندوز.

import "errors"

func enableSystemRestore() (restoreEnableResult, error) {
	return restoreEnableResult{}, errors.New("تفعيل حماية النظام بيتعمل على ويندوز بس")
}
