//go:build windows

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"syscall"
	"unsafe"
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")

	pGetDC        = user32.NewProc("GetDC")
	pReleaseDC    = user32.NewProc("ReleaseDC")
	pGetSysMetric = user32.NewProc("GetSystemMetrics")
	pCreateCDC    = gdi32.NewProc("CreateCompatibleDC")
	pCreateCB     = gdi32.NewProc("CreateCompatibleBitmap")
	pSelectObj    = gdi32.NewProc("SelectObject")
	pBitBlt       = gdi32.NewProc("BitBlt")
	pDeleteObject = gdi32.NewProc("DeleteObject")
	pDeleteDC     = gdi32.NewProc("DeleteDC")
	pGetDIBits    = gdi32.NewProc("GetDIBits")
)

type size struct{ W, H int }

func screenSize() size {
	w, _, _ := pGetSysMetric.Call(0) // SM_CXSCREEN
	h, _, _ := pGetSysMetric.Call(1) // SM_CYSCREEN
	if w == 0 || h == 0 {
		return size{1920, 1080}
	}
	return size{int(w), int(h)}
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// captureJPEG ياخد صورة للشاشة كلها ويصغّرها لأقصى عرض maxW ويرجّعها JPEG.
func captureJPEG(maxW, quality int) ([]byte, error) {
	sz := screenSize()
	hdc, _, _ := pGetDC.Call(0)
	if hdc == 0 {
		return nil, fmt.Errorf("فشل GetDC")
	}
	defer pReleaseDC.Call(0, hdc)
	mdc, _, _ := pCreateCDC.Call(hdc)
	if mdc == 0 {
		return nil, fmt.Errorf("فشل CreateCompatibleDC")
	}
	defer pDeleteDC.Call(mdc)
	bmp, _, _ := pCreateCB.Call(hdc, uintptr(sz.W), uintptr(sz.H))
	if bmp == 0 {
		return nil, fmt.Errorf("فشل CreateCompatibleBitmap")
	}
	defer pDeleteObject.Call(bmp)
	pSelectObj.Call(mdc, bmp)
	const SRCCOPY = 0x00CC0020
	r, _, _ := pBitBlt.Call(mdc, 0, 0, uintptr(sz.W), uintptr(sz.H), hdc, 0, 0, SRCCOPY)
	if r == 0 {
		return nil, fmt.Errorf("فشل BitBlt")
	}
	bi := bitmapInfoHeader{Width: int32(sz.W), Height: -int32(sz.H), Planes: 1, BitCount: 32, Compression: 0 /* BI_RGB */}
	bi.Size = uint32(unsafe.Sizeof(bi))
	buf := make([]byte, sz.W*sz.H*4)
	pGetDIBits.Call(mdc, bmp, 0, uintptr(sz.H), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bi)), 0)
	// BGRA -> RGBA
	for i := 0; i+3 < len(buf); i += 4 {
		buf[i], buf[i+2] = buf[i+2], buf[i]
	}
	img := &image.RGBA{Pix: buf, Stride: sz.W * 4, Rect: image.Rect(0, 0, sz.W, sz.H)}
	var out image.Image = img
	if maxW > 0 && sz.W > maxW {
		nw := maxW
		nh := sz.H * maxW / sz.W
		small := image.NewRGBA(image.Rect(0, 0, nw, nh))
		for y := 0; y < nh; y++ {
			sy := y * sz.H / nh
			for x := 0; x < nw; x++ {
				sx := x * sz.W / nw
				si := sy*sz.W*4 + sx*4
				di := y*nw*4 + x*4
				copy(small.Pix[di:di+4], buf[si:si+4])
			}
		}
		out = small
	}
	var bb bytes.Buffer
	if quality < 20 || quality > 95 {
		quality = 55
	}
	if err := jpeg.Encode(&bb, out, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return bb.Bytes(), nil
}
