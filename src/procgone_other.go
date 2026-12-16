//go:build !windows

package main

// 1.4.43: على غير ويندوز مفيش عملية بنقفلها في الاختبارات — الاختبارات بتحقن
// الفحص بنفسها، وده احتياطي بس.
func procGone(pid int) bool { return true }
