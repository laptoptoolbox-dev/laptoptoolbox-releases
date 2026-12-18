//go:build windows

package main

// 1.4.53: بناء ويندوز اللي على الجهاز — من الريجستري، قراءة بس.

import (
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

var (
	winBuildOnce sync.Once
	winBuildVal  winBuildInfo
	winBuildOK   bool
)

// windowsBuild: عائلة البناء (19045) ورقم UBR (2965). مش مقروء = false.
func windowsBuild() (winBuildInfo, bool) {
	winBuildOnce.Do(func() {
		fam := regValue("CurrentBuildNumber")
		ubr := regValue("UBR")
		if fam == "" {
			return
		}
		f, err := strconv.Atoi(strings.TrimSpace(fam))
		if err != nil {
			return
		}
		u, err := strconv.Atoi(strings.TrimSpace(ubr))
		if err != nil {
			u = 0
		}
		winBuildVal = winBuildInfo{Family: f, UBR: u}
		winBuildOK = true
	})
	return winBuildVal, winBuildOK
}

// regValue: قيمة واحدة من مفتاح إصدار ويندوز، من غير أي مكتبة خارجية.
func regValue(name string) string {
	out, err := exec.Command("reg", "query",
		`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "/v", name).Output()
	if err != nil {
		return ""
	}
	for _, ln := range strings.Split(string(out), "\n") {
		f := strings.Fields(ln)
		if len(f) >= 3 && strings.EqualFold(f[0], name) {
			return f[len(f)-1]
		}
	}
	return ""
}
