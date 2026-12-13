//go:build !windows

package main

import "fmt"

func keepAwake(on bool) { fmt.Println("keepAwake:", on) }
