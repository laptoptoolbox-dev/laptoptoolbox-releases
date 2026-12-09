//go:build !windows

package main

func isElevated() bool { return osGeteuid() == 0 }
