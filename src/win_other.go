//go:build !windows

package main

import (
	"fmt"
	"os/exec"
)

func hideWindow(c *exec.Cmd)     {}
func openWindow(url string) bool { fmt.Println(url); return true }

// openFolder: مش ويندوز — مفيش مستكشف.
func openFolder(p string) bool { return false }
