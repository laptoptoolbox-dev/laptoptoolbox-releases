//go:build !windows

package main

// غير ويندوز: مفيش أقراص ويندوز. recycleRoots بيرجع لقرص النظام لو احتاج.
func fixedDriveRoots() []string { return nil }
