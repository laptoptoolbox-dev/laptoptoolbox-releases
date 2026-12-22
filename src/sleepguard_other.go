//go:build !windows

package main

// 1.4.51: منع النوم مالوش معنى على غير ويندوز.

func sleepGuardOn() {}
