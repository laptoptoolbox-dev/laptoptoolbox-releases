//go:build !windows

package main

import "fmt"

// نسخة للتجربة: بتسجل الأوامر بدل ما تنفّذها.
func moveMouse(nx, ny float64)              { fmt.Printf("mouse %.3f %.3f\n", nx, ny) }
func mouseButton(btn int, down bool)        { fmt.Printf("btn %d %v\n", btn, down) }
func mouseWheel(delta int)                  { fmt.Printf("wheel %d\n", delta) }
func keyByName(name string, down bool) bool { fmt.Printf("key %s %v\n", name, down); return true }
func typeText(s string)                     { fmt.Printf("text %q\n", s) }
