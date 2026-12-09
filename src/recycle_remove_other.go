//go:build !windows

package main

import "os"

// recycleRemove: على غير ويندوز مفيش takeown — حذف مباشر.
func recycleRemove(p string) error { return os.Remove(p) }
