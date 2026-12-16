//go:build windows

package main

// 1.4.49: إشعار حقيقي على شاشة المستخدم قبل الخروج التلقائي.
// رسالة ويندوز عادية (MessageBox) في جلسة المستخدم، من غير أي تثبيت ولا صلاحيات.

import "strings"

// notifyIdleExit: بيعرض الرسالة في عملية منفصلة، فمابتعلّقش البرنامج
// وبتفضل ظاهرة حتى بعد ما البرنامج يقفل.
func notifyIdleExit(left int) {
	text := strings.ReplaceAll(idleNotifyText(left), "'", "''")
	script := "Add-Type -AssemblyName PresentationFramework; " +
		"[System.Windows.MessageBox]::Show('" + text + "','LaptopToolbox') | Out-Null"
	_, _ = spawnDetached("powershell.exe",
		"-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
}
