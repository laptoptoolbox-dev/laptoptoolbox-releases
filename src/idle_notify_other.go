//go:build !windows

package main

// 1.4.49: مفيش شاشة ويندوز على غير ويندوز — الإشعار بيتسجل في السجل بس.
func notifyIdleExit(left int) {}
