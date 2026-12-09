//go:build windows

package main

import (
	"unicode/utf16"
	"unsafe"
)

var pSendInput = user32.NewProc("SendInput")

type mouseInput struct {
	dx, dy    int32
	mouseData uint32
	flags     uint32
	time      uint32
	extraInfo uintptr
}

type keybdInput struct {
	vk, scan  uint16
	flags     uint32
	time      uint32
	extraInfo uintptr
}

type winInput struct {
	typ  uint32
	_    uint32
	data [32]byte
}

const (
	inMouse    = 0
	inKeyboard = 1

	mfMove     = 0x0001
	mfLeftDown = 0x0002
	mfLeftUp   = 0x0004
	mfRightDn  = 0x0008
	mfRightUp  = 0x0010
	mfWheel    = 0x0800
	mfAbsolute = 0x8000
	mfVD       = 0x4000

	kfKeyUp   = 0x0002
	kfUnicode = 0x0004
)

func send(in *winInput) {
	pSendInput.Call(1, uintptr(unsafe.Pointer(in)), unsafe.Sizeof(*in))
}

func mouseEvent(dx, dy int32, data, flags uint32) {
	var in winInput
	in.typ = inMouse
	mi := (*mouseInput)(unsafe.Pointer(&in.data[0]))
	mi.dx, mi.dy, mi.mouseData, mi.flags = dx, dy, data, flags
	send(&in)
}

// moveMouse: nx, ny من 0 إلى 1
func moveMouse(nx, ny float64) {
	if nx < 0 {
		nx = 0
	}
	if nx > 1 {
		nx = 1
	}
	if ny < 0 {
		ny = 0
	}
	if ny > 1 {
		ny = 1
	}
	mouseEvent(int32(nx*65535), int32(ny*65535), 0, mfMove|mfAbsolute|mfVD)
}

func mouseButton(btn int, down bool) {
	switch btn {
	case 0:
		if down {
			mouseEvent(0, 0, 0, mfLeftDown)
		} else {
			mouseEvent(0, 0, 0, mfLeftUp)
		}
	case 2:
		if down {
			mouseEvent(0, 0, 0, mfRightDn)
		} else {
			mouseEvent(0, 0, 0, mfRightUp)
		}
	}
}

func mouseWheel(delta int) {
	mouseEvent(0, 0, uint32(int32(-delta*120)), mfWheel)
}

var vkMap = map[string]uint16{
	"Enter": 0x0D, "Backspace": 0x08, "Tab": 0x09, "Escape": 0x1B, " ": 0x20,
	"ArrowLeft": 0x25, "ArrowUp": 0x26, "ArrowRight": 0x27, "ArrowDown": 0x28,
	"Delete": 0x2E, "Home": 0x24, "End": 0x23, "PageUp": 0x21, "PageDown": 0x22,
	"Control": 0x11, "Shift": 0x10, "Alt": 0x12, "Meta": 0x5B, "CapsLock": 0x14,
	"F1": 0x70, "F2": 0x71, "F3": 0x72, "F4": 0x73, "F5": 0x74, "F6": 0x75,
	"F7": 0x76, "F8": 0x77, "F9": 0x78, "F10": 0x79, "F11": 0x7A, "F12": 0x7B,
}

func keyEvent(vk uint16, down bool) {
	var in winInput
	in.typ = inKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&in.data[0]))
	ki.vk = vk
	if !down {
		ki.flags = kfKeyUp
	}
	send(&in)
}

// keyByName: بيحوّل اسم زرار من المتصفح لكود ويندوز
func keyByName(name string, down bool) bool {
	if vk, ok := vkMap[name]; ok {
		keyEvent(vk, down)
		return true
	}
	if len(name) == 1 {
		ch := name[0]
		if ch >= 'a' && ch <= 'z' {
			keyEvent(uint16(ch-'a')+0x41, down)
			return true
		}
		if ch >= 'A' && ch <= 'Z' {
			keyEvent(uint16(ch-'A')+0x41, down)
			return true
		}
		if ch >= '0' && ch <= '9' {
			keyEvent(uint16(ch), down)
			return true
		}
	}
	return false
}

// typeText: بيكتب نص كامل بأي لغة (عربي كمان) عن طريق Unicode
func typeText(s string) {
	for _, u := range utf16.Encode([]rune(s)) {
		var down, up winInput
		down.typ = inKeyboard
		kd := (*keybdInput)(unsafe.Pointer(&down.data[0]))
		kd.scan = u
		kd.flags = kfUnicode
		send(&down)
		up.typ = inKeyboard
		ku := (*keybdInput)(unsafe.Pointer(&up.data[0]))
		ku.scan = u
		ku.flags = kfUnicode | kfKeyUp
		send(&up)
	}
}
