//go:build !windows

package main

import (
	"fmt"
	"os/exec"
)

func hideWindow(c *exec.Cmd) {}
func openWindow(url string)  { fmt.Println(url) }

// openFolder: مش ويندوز — مفيش مستكشف.
func openFolder(p string) bool { return false }
