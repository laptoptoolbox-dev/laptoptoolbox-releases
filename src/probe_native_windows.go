//go:build windows

package main

// 1.3.56: القياسات الرخيصة (الذاكرة، الأقراص، البرامج الثقيلة) بتتقري جوه
// البرنامج نفسه بنداءات ويندوز مباشرة، من غير powershell.exe خالص.
//
// السبب: على جهاز ذاكرته ممتلئة (96%) كل قياس كان بيولّد عملية PowerShell
// جديدة، وثماني عمليات على جهاز مفيش فيه رام كفاية معناها إن ولا قياس رجع
// في المهلة، والتقرير طلع فاضي بالكامل. النداءات المباشرة دي مابتحتاجش عملية
// جديدة ولا رام زيادة، فبترجع دايمًا.

import (
	"fmt"
	"sort"
	"syscall"
	"time"
	"unsafe"
)

var (
	procGlobalMemoryStatusEx     = modkernel32.NewProc("GlobalMemoryStatusEx")
	procGetTickCount64           = modkernel32.NewProc("GetTickCount64")
	procCreateToolhelp32Snapshot = modkernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW          = modkernel32.NewProc("Process32FirstW")
	procProcess32NextW           = modkernel32.NewProc("Process32NextW")
	procOpenProcess              = modkernel32.NewProc("OpenProcess")
	procCloseHandle              = modkernel32.NewProc("CloseHandle")
	procGetProcessMemoryInfo     = syscall.NewLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type processEntry32 struct {
	Size            uint32
	CntUsage        uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	CntThreads      uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

func nativeMem() ([]map[string]any, error) {
	var m memoryStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	r, _, err := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m)))
	if r == 0 {
		return nil, fmt.Errorf("GlobalMemoryStatusEx فشل: %v", err)
	}
	if m.TotalPhys == 0 {
		return nil, fmt.Errorf("الذاكرة الكلية رجعت صفر")
	}
	boot := ""
	if t, _, _ := procGetTickCount64.Call(); t > 0 {
		boot = time.Now().Add(-time.Duration(t) * time.Millisecond).UTC().Format(time.RFC3339)
	}
	return []map[string]any{{
		"Total": float64(m.TotalPhys),
		"Free":  float64(m.AvailPhys),
		"Boot":  boot,
		"Src":   "native",
	}}, nil
}

func nativeDisks() ([]map[string]any, error) {
	rows := []map[string]any{}
	for _, root := range fixedDriveRoots() {
		free, total, ok := freeBytes(root)
		if !ok || total <= 0 {
			continue
		}
		dev := root
		for len(dev) > 0 && (dev[len(dev)-1] == '\\' || dev[len(dev)-1] == '/') {
			dev = dev[:len(dev)-1]
		}
		rows = append(rows, map[string]any{
			"DeviceID":  dev,
			"Size":      float64(total),
			"FreeSpace": float64(free),
		})
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("مفيش قرص ثابت ظاهر للبرنامج")
	}
	return rows, nil
}

func nativeProcs() ([]map[string]any, error) {
	const th32csSnapProcess = 0x00000002
	snap, _, err := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == uintptr(syscall.InvalidHandle) {
		return nil, fmt.Errorf("قراءة قائمة العمليات فشلت: %v", err)
	}
	defer procCloseHandle.Call(snap)

	var pe processEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	r, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&pe)))
	if r == 0 {
		return nil, fmt.Errorf("أول عملية في القائمة مش مقروءة")
	}
	type item struct {
		name string
		mb   int
	}
	items := []item{}
	for {
		name := syscall.UTF16ToString(pe.ExeFile[:])
		pid := pe.ProcessID
		// PROCESS_QUERY_INFORMATION | PROCESS_VM_READ
		h, _, _ := procOpenProcess.Call(uintptr(0x0400|0x0010), 0, uintptr(pid))
		if h == 0 {
			// بعض العمليات بترفض الصلاحية دي؛ بنجرب الصلاحية المحدودة.
			h, _, _ = procOpenProcess.Call(uintptr(0x1000), 0, uintptr(pid))
		}
		if h != 0 {
			var pmc processMemoryCounters
			pmc.CB = uint32(unsafe.Sizeof(pmc))
			ok, _, _ := procGetProcessMemoryInfo.Call(h, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.CB))
			if ok != 0 && name != "" {
				items = append(items, item{name: name, mb: int(pmc.WorkingSetSize / (1024 * 1024))})
			}
			procCloseHandle.Call(h)
		}
		pe.Size = uint32(unsafe.Sizeof(pe))
		r, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&pe)))
		if r == 0 {
			break
		}
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("مفيش عملية واحدة اتقرأت")
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].mb > items[j].mb })
	rows := []map[string]any{}
	for i := 0; i < len(items) && i < 8; i++ {
		rows = append(rows, map[string]any{"Name": items[i].name, "MB": float64(items[i].mb)})
	}
	return rows, nil
}

// nativeProbe: بيشتغل القياسات الرخيصة جوه البرنامج. بيرجع (probe, true) لو
// القياس ده بيتم هنا، و(false) لو لسه محتاج PowerShell.
func nativeProbe(key string, timeout time.Duration) (Probe, bool) {
	start := time.Now()
	var rows []map[string]any
	var err error
	switch key {
	case "mem":
		rows, err = nativeMem()
	case "disks":
		rows, err = nativeDisks()
	case "procs":
		rows, err = nativeProcs()
	default:
		return Probe{}, false
	}
	p := Probe{Check: key, Provider: "native", Attempts: 1, Took: time.Since(start)}
	if err != nil {
		p.Err = err.Error()
		p.Detail = err.Error()
		logProbeFail(p)
		return p, true
	}
	p.OK = true
	p.Data = rows
	return p, true
}

// memTotalFree: الرام الكلية والفاضية لترشيح حجم الموديل. نفس النداء اللي
// القياس بيستخدمه، من غير أي عملية جديدة.
func memTotalFree() (int64, int64, bool) {
	var m memoryStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m)))
	if r == 0 || m.TotalPhys == 0 {
		return 0, 0, false
	}
	return int64(m.TotalPhys), int64(m.AvailPhys), true
}
