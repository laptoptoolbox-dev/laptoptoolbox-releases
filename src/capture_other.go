//go:build !windows

package main

// نسخة للتجربة على غير ويندوز: بتولّد صورة اختبار عشان نجرّب الواجهة والبث.
import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"time"
)

type size struct{ W, H int }

func screenSize() size { return size{1280, 720} }

func captureJPEG(maxW, quality int) ([]byte, error) {
	w, h := 640, 360
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x / 3), uint8(y / 2), 90, 255})
		}
	}
	for y := 140; y < 220; y++ {
		for x := 180; x < 460; x++ {
			img.Set(x, y, color.RGBA{240, 240, 240, 255})
		}
	}
	var bb bytes.Buffer
	if err := jpeg.Encode(&bb, img, &jpeg.Options{Quality: 60}); err != nil {
		return nil, err
	}
	return append(bb.Bytes(), []byte(fmt.Sprintf("|%d", time.Now().Unix()%1000))...), nil
}
