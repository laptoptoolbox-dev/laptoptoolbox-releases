//go:build windows

package main

import (
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

var (
	procShellExecuteExW = modshell32.NewProc("ShellExecuteExW")
	procGetProcessId    = modkernel32.NewProc("GetProcessId")
	procWaitForSingle   = modkernel32.NewProc("WaitForSingleObject")
	procGetExitCode     = modkernel32.NewProc("GetExitCodeProcess")
)

// shellExecInfo: SHELLEXECUTEINFOW — الحقول بترتيب ويندوز بالحرف.
type shellExecInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIcon        uintptr
	hProcess     uintptr
}

// relaunchElevatedDetailed: بيفتح النسخة المرفوعة بـShellExecuteExW وبيرجّع
// التفاصيل كاملة (نتيجة النداء، GetLastError، مقبض العملية) عشان الفشل يتفسّر.
func relaunchElevatedDetailed(exe string, args []string) (elevationAttempt, uintptr) {
	att := elevationAttempt{Exe: exe}
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(exe)
	params := strings.Join(args, " ")
	var pp *uint16
	if params != "" {
		pp, _ = syscall.UTF16PtrFromString(params)
	}
	const (
		seeMaskNoCloseProcess = 0x00000040
		seeMaskFlagNoUI       = 0x00000400
		swShownormal          = 1
	)
	sei := shellExecInfo{
		fMask:        seeMaskNoCloseProcess | seeMaskFlagNoUI,
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: pp,
		nShow:        swShownormal,
	}
	sei.cbSize = uint32(unsafe.Sizeof(sei))
	r, _, errno := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	att.InstApp = sei.hInstApp
	if r == 0 {
		if e, ok := errno.(syscall.Errno); ok {
			att.ShellErr = uintptr(e)
		}
		return att, 0
	}
	att.Started = true
	if sei.hProcess != 0 {
		if pid, _, _ := procGetProcessId.Call(sei.hProcess); pid != 0 {
			att.Pid = int(pid)
		}
	}
	return att, sei.hProcess
}

// childState: العملية المرفوعة خرجت ولا لسه شغالة، وبأي كود خرجت.
func childState(h uintptr) (bool, uintptr) {
	if h == 0 {
		return false, 0
	}
	const waitObject0 = 0
	r, _, _ := procWaitForSingle.Call(h, 0)
	if r != waitObject0 {
		return false, 0
	}
	var code uint32
	procGetExitCode.Call(h, uintptr(unsafe.Pointer(&code)))
	return true, uintptr(code)
}

func closeChildHandle(h uintptr) {
	if h != 0 {
		syscall.CloseHandle(syscall.Handle(h))
	}
}

// relaunchElevated: بتفتح نفس الملف التنفيذي بصلاحية مدير عبر UAC.
// لو المستخدم رفض النافذة، ويندوز بيرجّع كود ≤ 32، والسبب الحقيقي بيطلع للمستخدم.
func relaunchElevated(exe string, args []string) error {
	att, h := relaunchElevatedDetailed(exe, args)
	closeChildHandle(h)
	if !att.Started {
		return errors.New(elevationMessage(att))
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
