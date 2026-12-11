//go:build windows

package main

// قراءة حالة الجهاز للمساعد المستقل: آخر وقت دخل منه المستخدم، وحالة الكهرباء.
// قراءة فقط، من غير أي تغيير.

import (
	"syscall"
	"unsafe"
)

var (
	modKernel32              = syscall.NewLazyDLL("kernel32.dll")
	procGetLastInputInfo     = modKernel32.NewProc("GetLastInputInfo")
	procGetSystemPowerStatus = modKernel32.NewProc("GetSystemPowerStatus")
	procGetTickCount         = modKernel32.NewProc("GetTickCount")
)

type lastInputInfo struct {
	cbSize uint32
	dwTime uint32
}

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

// idleSeconds: كام ثانية من غير لمسة كيبورد أو ماوس. لو القراءة فشلت، بنرجّع ٠
// (يعني «الجهاز مستخدم») عشان المساعد مايشتغلش من غير ما نتأكد إنه سايب.
func idleSeconds() int {
	var li lastInputInfo
	li.cbSize = uint32(unsafe.Sizeof(li))
	r, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&li)))
	if r == 0 {
		return 0
	}
	t, _, _ := procGetTickCount.Call()
	now := uint32(t)
	delta := now - li.dwTime
	return int(delta / 1000)
}

// onACPower: (الكهرباء موصولة؟، نسبة البطارية، هل القراءة نجحت؟)
func onACPower() (bool, int, bool) {
	var ps systemPowerStatus
	r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&ps)))
	if r == 0 {
		return false, 0, false
	}
	pct := int(ps.BatteryLifePercent)
	if ps.BatteryLifePercent == 255 {
		pct = 0
	}
	return ps.ACLineStatus == 1, pct, true
}
