//go:build !windows

package main

// على غير ويندوز مفيش فحص قفل بالطريقة دي؛ الحذف نفسه هو اللي بيقول.
func fileInUse(p string) bool { return false }
