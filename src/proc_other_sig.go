//go:build !windows

package main

import "syscall"

var syscallSignalZero = syscall.Signal(0)
