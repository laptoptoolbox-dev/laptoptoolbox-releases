//go:build windows

package main

// نسخة واحدة، مفروضة من نظام التشغيل نفسه: قفل باسم واحد على مستوى الجلسة.
// القفل بيتمسك مع العملية وبيتحرّر تلقائيًا لو العملية ماتت أو اتقفلت — مفيش ملف
// قفل بيفضل ورا النسخة لو وقعت. الاسم مشتق من مجلد البيانات، يعني لكل مستخدم قفله.

import (
	"hash/fnv"
	"syscall"
	"unsafe"
)

var (
	// modkernel32 معرّف في proc_windows.go — بنعيد استخدامه بدل ما نعرّفه تاني.
	procCreateMutexW         = modkernel32.NewProc("CreateMutexW")
	moduser32                = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW          = moduser32.NewProc("MessageBoxW")
	singleH          uintptr = 0
)

func singleName() string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(dataDirPath()))
	return `Local\LaptopToolbox-panel-` + u32hex(h.Sum32())
}

func u32hex(v uint32) string {
	const d = "0123456789abcdef"
	b := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		b[i] = d[v&0xf]
		v >>= 4
	}
	return string(b)
}

// acquireSingle: true يعني إحنا النسخة الوحيدة اللي تخدم اللوحة.
// لو ما قدرناش ننشئ القفل أصلًا، بنكمّل (فشل آمن: مانمنعش التشغيل بسبب خطأ غامض).
func acquireSingle() bool {
	name, err := syscall.UTF16PtrFromString(singleName())
	if err != nil {
		return true
	}
	h, _, e := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return true
	}
	if e == syscall.ERROR_ALREADY_EXISTS {
		syscall.CloseHandle(syscall.Handle(h))
		return false
	}
	singleH = h
	return true
}

func releaseSingle() {
	if singleH != 0 {
		syscall.CloseHandle(syscall.Handle(singleH))
		singleH = 0
	}
}

// fatalBox: رسالة على الشاشة. البرنامج مالوش console، فأي سبب منع التشغيل
// لازم يتقال في نافذة المستخدم يشوفها، مش يتكتب في الفراغ.
func fatalBox(msg string) {
	t, err := syscall.UTF16PtrFromString("أدوات اللابتوب")
	if err != nil {
		return
	}
	m, err := syscall.UTF16PtrFromString(msg)
	if err != nil {
		return
	}
	const mbIconWarning, mbTopmost = 0x30, 0x00040000
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbIconWarning|mbTopmost)
}
