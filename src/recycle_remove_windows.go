//go:build windows

package main

// 1.3.24: ملف في السلة مرفوض بالصلاحية (حزم appx محمية مثلًا) بيتاخد ملكيته
// وتتوسّع صلاحيته ثم يتعاد الحذف — وكل خطوة بتتسجل باسمها. الرفع شرط:
// takeown محتاج صلاحية مدير، ففي النسخة العادية بنسجل «محتاج مدير» وبيرجع
// الخطأ الأصلي بكوده.

import (
	"errors"
	"io/fs"
	"os"
)

func recycleRemove(p string) error {
	err := os.Remove(p)
	if err == nil {
		return nil
	}
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	if !isElevated() {
		logEv("recycle-need-admin", nil)
		return err
	}
	logEv("recycle-takeown-try", nil)
	if out, e := hiddenOut("takeown.exe", "/F", p); e != nil {
		logEv("recycle-takeown-fail", map[string]any{"why": firstN(out, 160)})
	} else {
		logEv("recycle-takeown-ok", nil)
	}
	// صلاحية كاملة للمستخدم الحالي، ولو اسمه مش مقروء نوسّعها للمدراء.
	who := os.Getenv("USERNAME")
	granted := false
	if who != "" {
		if out, e := hiddenOut("icacls.exe", p, "/grant", who+":F"); e != nil {
			logEv("recycle-icacls-fail", map[string]any{"why": firstN(out, 160)})
		} else {
			logEv("recycle-icacls-ok", nil)
			granted = true
		}
	}
	if !granted {
		if out, e := hiddenOut("icacls.exe", p, "/grant", "*S-1-5-32-544:F"); e != nil {
			logEv("recycle-icacls-admin-fail", map[string]any{"why": firstN(out, 160)})
		} else {
			logEv("recycle-icacls-admin-ok", nil)
		}
	}
	if err2 := os.Remove(p); err2 != nil {
		logEv("recycle-retry-fail", map[string]any{"why": firstN(err2.Error(), 160)})
		return permAfterTakeownErr{err: err2}
	}
	logEv("recycle-retry-ok", nil)
	return nil
}

// init: توسيع الصلاحية على فولدر SID مرة واحدة (takeown /R ثم icacls /T).
// بيشتغل بصلاحية مدير بس؛ غير كده بيرجّع «محتاج صلاحية مدير» ويسجّلها.
func init() {
	recyclePrepFolder = func(dir string) (string, string) {
		if !isElevated() {
			logEv("recycle-prep-skip", nil)
			return "محتاج صلاحية مدير", "محتاج صلاحية مدير"
		}
		tk := "تم"
		if out, e := hiddenOut("takeown.exe", "/F", dir, "/R", "/A", "/D", "Y"); e != nil {
			tk = "فشل: " + firstN(out, 140)
			if c, ok := errWinCode(e); ok {
				tk += " " + wcCode(c)
			}
			logEv("recycle-takeown-folder-fail", map[string]any{"why": firstN(tk, 200)})
		}
		ic := "تم"
		if out, e := hiddenOut("icacls.exe", dir, "/grant", "*S-1-5-32-544:F", "/T", "/C", "/Q"); e != nil {
			ic = "فشل: " + firstN(out, 140)
			if c, ok := errWinCode(e); ok {
				ic += " " + wcCode(c)
			}
			logEv("recycle-icacls-folder-fail", map[string]any{"why": firstN(ic, 200)})
		}
		return tk, ic
	}
}
