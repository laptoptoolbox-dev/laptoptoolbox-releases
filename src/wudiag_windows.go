//go:build windows

package main

// 1.4.41: جمع قراءات تشخيص تحديث ويندوز — ويندوز بس، وقراءة فقط.

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

func collectWUDiag() wuDiag {
	d := wuDiag{}

	// ١) الحزم المثبتة: dism قراءة بس.
	if isElevated() {
		r := runCmdTimeout("dism.exe", []string{"/online", "/get-packages"}, nil, 4*time.Minute)
		pkgs := parseDismPackages(r.Out)
		d.Packages = len(pkgs)
		if p, ok := pickSSUPackage(pkgs); ok {
			d.SSU, d.SSUOK = p, true
		} else if r.TimedOut {
			d.Notes = append(d.Notes, "قراءة الحزم: وقفت بعد المهلة، فمفيش بيانات.")
		} else if len(pkgs) == 0 {
			d.Notes = append(d.Notes, "قراءة الحزم: dism مارجّعش صفوف مفهومة.")
		}
	} else {
		d.Why = "البرنامج مش مرفوع بصلاحية مسؤول، فقايمة الحزم مش مقروءة"
	}

	// ٢) آخر محاولة تثبيت من سجل البرنامج نفسه (فيه كود dism ونصه).
	if b, err := os.ReadFile(filepath.Join(dataDirPath(), "app.log")); err == nil {
		code, text, at, ok := lastLCUFailure(string(b))
		if ok {
			d.FailCode, d.FailText, d.FailAt, d.FailOK = code, text, at, true
		}
	}

	// ٣) آخر سطور خطأ من سجل CBS (آخر ٤٠٠ كيلو بس، مش الملف كله).
	d.CBSTail = lastCBSErrors(400 * 1024)
	if len(d.CBSTail) == 0 {
		d.Notes = append(d.Notes, "سجل CBS: مفيش سطور خطأ في آخر جزء منه، أو الملف مش مقروء.")
	}
	return d
}

// lastCBSErrors: آخر جزء من CBS.log، وأسطر الخطأ فيه.
func lastCBSErrors(maxBytes int64) []string {
	p := filepath.Join(os.Getenv("windir"), "Logs", "CBS", "CBS.log")
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	off := int64(0)
	if st.Size() > maxBytes {
		off = st.Size() - maxBytes
	}
	if _, err := f.Seek(off, 0); err != nil {
		return nil
	}
	buf := make([]byte, st.Size()-off)
	n, _ := f.Read(buf)
	txt := string(buf[:n])
	if off > 0 {
		// أول سطر مقطوع، بنشيله.
		if i := strings.Index(txt, "\n"); i >= 0 {
			txt = txt[i+1:]
		}
	}
	return cbsInteresting(txt, 5)
}
