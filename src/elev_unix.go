//go:build !windows

package main

import "os"

func osGeteuid() int { return os.Geteuid() }
