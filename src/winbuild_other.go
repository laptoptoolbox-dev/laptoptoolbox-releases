//go:build !windows

package main

// 1.4.53: بناء ويندوز مالهوش معنى على غير ويندوز.

// windowsBuild: على غير ويندوز مفيش بناء ويندوز مقروء.
func windowsBuild() (winBuildInfo, bool) {
	return winBuildInfo{}, false
}
