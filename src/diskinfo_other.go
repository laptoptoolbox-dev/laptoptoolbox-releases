//go:build !windows

package main

// 1.4.56: قراءة الأقراص بالـWin32 مالهاش معنى على غير ويندوز.

import "time"

var diskReadTimeout = 3 * time.Second
var diskReadBudget = 60 * time.Second

type diskInfo struct {
	Letter string
	Kind   string
	FS     string
	Label  string
	Total  int64
	Free   int64
	OK     bool
}

func listDrivesBounded() ([]diskInfo, []string) { return nil, nil }

func listDrivesEach(onDrive func([]diskInfo, []string)) ([]diskInfo, []string, []string) {
	return nil, nil, nil
}
