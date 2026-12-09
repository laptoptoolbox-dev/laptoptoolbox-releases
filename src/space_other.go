//go:build !windows

package main

func freeBytes(path string) (int64, int64, bool) { return 0, 0, false }
