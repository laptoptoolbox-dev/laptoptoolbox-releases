//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"
)

var procShellExecuteW = modshell32.NewProc("ShellExecuteW")

// relaunchElevated: بتفتح نفس الملف التنفيذي بصلاحية مدير عبر UAC.
// لو المستخدم رفض النافذة، ويندوز بيرجّع كود ≤ 32، والسبب الحقيقي بيطلع للمستخدم.
func relaunchElevated(exe string, args []string) error {
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(exe)
	params := ""
	for i, a := range args {
		if i > 0 {
			params += " "
		}
		params += a
	}
	var pp *uint16
	if params != "" {
		pp, _ = syscall.UTF16PtrFromString(params)
	}
	const swShownormal = 1
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(pp)), 0, swShownormal)
	if r <= 32 {
		return fmt.Errorf("ويندوز ما فتحش النسخة المرفوعة (كود %d) — غالبًا نافذة UAC اتقفلت أو اتلغت", r)
	}
	return nil
}

// relaunchDeElevated: بيفتح نسخة عادية (غير مرفوعة) عبر explorer، لأن الطفل
// المباشر لعملية مرفوعة بيورّث الصلاحية. مفيش helper مرفوع ومفيش قتل عملية.
func relaunchDeElevated(exe string) error {
	c := exec.Command("explorer.exe", exe, takeoverFlag)
	hideWindow(c)
	return c.Start()
}
