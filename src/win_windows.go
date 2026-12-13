//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

func hideWindow(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// Opens the local page in an Edge "app" window (Edge ships with Windows 10/11). Falls back to the default browser.
func openWindow(url string) bool {
	// --start-maximized: النافذة تاخد الشاشة كلها، ومش تتقطع على شاشة 1366×768
	// (كانت بتفتح 1000×800 وده أطول من مساحة العمل على الشاشة دي).
	for _, p := range []string{`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`, `C:\Program Files\Microsoft\Edge\Application\msedge.exe`} {
		c := exec.Command(p, "--app="+url, "--start-maximized")
		if c.Start() == nil {
			return true
		}
	}
	if exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start() == nil {
		return true
	}
	return false
}

// openFolder: بيفتح فولدر في مستكشف ويندوز. بيرجّع true لو العملية بدأت.
func openFolder(p string) bool {
	c := exec.Command("explorer.exe", p)
	hideWindow(c)
	return c.Start() == nil
}
