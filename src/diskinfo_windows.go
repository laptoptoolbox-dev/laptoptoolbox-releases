//go:build windows

package main

// 1.4.56: قراءة الأقراص بالـWin32 مباشرة — بدون WMI وبدون خدمة.
//
// السبب: على جهاز المستخدم قراءة الأقراص عن طريق WMI (Get-CimInstance /
// Get-PSDrive / Get-Volume) علّقت مرتين، والأمر كله اتقطع بالسقف من غير أي
// رقم مساحة. الدوال دي محلية وسريعة: GetDiskFreeSpaceExW وGetVolumeInformationW
// وGetDriveTypeW من kernel32.

import (
	"syscall"
	"time"
	"unsafe"
)

var (
	// kernel32 وprocGetDriveTypeW موجودين أصلًا (keepawake_windows.go وdrives_windows.go).
	procGetDiskFreeSpaceExW   = kernel32.NewProc("GetDiskFreeSpaceExW")
	procGetVolumeInformationW = kernel32.NewProc("GetVolumeInformationW")
)

// diskReadTimeout: سقف قراءة القرص الواحد. لو عدّاه = مؤشر قرص متعب.
// 1.4.56 (مراجعة QA): ٥ ث × ٢٦ حرف = ١٣٠ ث، أكبر من سقف الأمر (١٢٠ ث).
// بقى ٣ ث للقرص + ميزانية كلية ٦٠ ث، فالقراءة كلها جوه سقف الأمر بمساحة.
var diskReadTimeout = 3 * time.Second

// diskReadBudget: أقصى وقت لكل الأقراص. خلصت الميزانية = الحروف الباقية
// بتتسجل «لسه ما اتقريتش» بدل ما الأمر كله يتقطع.
var diskReadBudget = 60 * time.Second

// diskInfo: قرص/وحدة تخزين واحدة — كل الأرقام مقيسة من ويندوز نفسه.
type diskInfo struct {
	Letter string
	Kind   string
	FS     string
	Label  string
	Total  int64
	Free   int64
	OK     bool
}

func driveKind(t uintptr) string {
	switch t {
	case 2:
		return "قابل للإزالة"
	case 3:
		return "قرص ثابت"
	case 4:
		return "شبكة"
	case 5:
		return "CD/DVD"
	case 6:
		return "قرص RAM"
	}
	return "غير معروف"
}

// diskInfoFor: قراءة قرص واحد بالـWin32. مابترجعش false إلا لو الدالة نفسها فشلت.
func diskInfoFor(letter byte) (diskInfo, bool) {
	d := diskInfo{Letter: string(rune(letter)) + ":"}
	root, err := syscall.UTF16PtrFromString(d.Letter + `\`)
	if err != nil {
		return d, false
	}
	t, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(root)))
	if t == 0 || t == 1 {
		return d, false // 1 = مفيش قرص بالحرف ده
	}
	d.Kind = driveKind(t)

	var freeAvail, total, totalFree uint64
	r, _, _ := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(root)),
		uintptr(unsafe.Pointer(&freeAvail)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&totalFree)))
	if r == 0 {
		return d, false
	}
	d.Total = int64(total)
	d.Free = int64(freeAvail)

	var fsName [261]uint16
	var volName [261]uint16
	var serial, maxLen, flags uint32
	rv, _, _ := procGetVolumeInformationW.Call(
		uintptr(unsafe.Pointer(root)),
		uintptr(unsafe.Pointer(&volName[0])), uintptr(len(volName)),
		uintptr(unsafe.Pointer(&serial)),
		uintptr(unsafe.Pointer(&maxLen)),
		uintptr(unsafe.Pointer(&flags)),
		uintptr(unsafe.Pointer(&fsName[0])), uintptr(len(fsName)))
	if rv != 0 {
		d.FS = syscall.UTF16ToString(fsName[:])
		d.Label = syscall.UTF16ToString(volName[:])
	}
	d.OK = true
	return d, true
}

// listDrivesBounded: كل الأقراص، وكل قراءة بحق سقف. اللي يعدّي السقف
// بيتسجل hang ويترجع معاه علامة إن القرص متعب.
func listDrivesBounded() (drives []diskInfo, hung []string) {
	drives, hung, _ = listDrivesEach(nil)
	return drives, hung
}

// listDrivesEach: نفس القراءة، بس بتنادي onDrive بعد كل حرف خلص.
// (مراجعة QA 1.4.56): الحروف اللي اتخطّت بترجع من الدالة نفسها — مفيش متغيّر
// عام بيتكتب من مسارين (أمر القناة و/api/install/check).
func listDrivesEach(onDrive func(drives []diskInfo, hung []string)) (drives []diskInfo, hung []string, skipped []string) {
	start := time.Now()
	for c := byte('A'); c <= byte('Z'); c++ {
		if left := diskReadBudget - time.Since(start); left <= 0 {
			// الميزانية خلصت: الباقي «لسه ما اتقريتش»، مش «مش مقروء».
			for x := c; x <= byte('Z'); x++ {
				skipped = append(skipped, string(rune(x))+":")
			}
			logEv("disk-read-budget", map[string]any{"skipped": len(skipped), "secs": int(diskReadBudget.Seconds())})
			break
		}
		wait := diskReadTimeout
		if left := diskReadBudget - time.Since(start); left < wait {
			wait = left
		}
		ch := make(chan diskInfo, 1)
		go func(letter byte) {
			if d, ok := diskInfoFor(letter); ok {
				ch <- d
				return
			}
			ch <- diskInfo{}
		}(c)
		select {
		case d := <-ch:
			if d.OK {
				drives = append(drives, d)
			}
		case <-time.After(wait):
			hung = append(hung, string(rune(c))+":")
			logEv("disk-read-hang", map[string]any{"drive": string(rune(c)) + ":", "secs": int(wait.Seconds())})
		}
		if onDrive != nil {
			onDrive(drives, hung)
		}
	}
	return drives, hung, skipped
}
