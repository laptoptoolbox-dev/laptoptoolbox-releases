//go:build !windows

package main

// 1.4.41: نقطة الاستعادة مالهاش معنى على غير ويندوز.

import (
	"errors"
	"time"
)

func createRestorePoint(desc string, started time.Time) (restoreResult, error) {
	return restoreResult{}, errors.New("نقطة الاستعادة بتتعمل على ويندوز بس")
}
