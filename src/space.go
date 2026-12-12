package main

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"
)

// needSpace is the gate every future install / update / ISO-download step must call first.
// It refuses plainly when the target drive has less free space than required (+ 10% margin).
func needSpace(path string, required int64) (ok bool, msg string) {
	free, _, got := freeBytes(path)
	if !got {
		return false, "لم أستطع معرفة المساحة الفارغة، فلن أُكمل."
	}
	if free < required+required/10 {
		return false, "المساحة الفاضية " + fmtB(float64(free)) + " ومحتاج " + fmtB(float64(required)) + " على الأقل. أفرغ مساحة أولًا."
	}
	return true, ""
}

type Consumer struct {
	Name    string `json:"name"`
	Bytes   int64  `json:"bytes"`
	Partial bool   `json:"partial"`
	Note    string `json:"note"`
}

// sizes only (never contents), time-boxed per folder. Read-only.
func dirSize(root string, limit time.Duration) (int64, bool, bool) {
	if _, err := os.Stat(root); err != nil {
		return 0, false, false
	}
	var n int64
	partial := false
	start := time.Now()
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if time.Since(start) > limit {
			partial = true
			return filepath.SkipAll
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			if i, e := d.Info(); e == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n, partial, true
}

func registerSpace(mux *http.ServeMux) {
	// 1.4.0: أكبر المجلدات على القرص — نفس القراءة اللي على القناة، بس في اللوحة.
	// السؤال «فين راحت المساحة» ما كانش ليه جواب في اللوحة لأنها بتقيس عشر
	// مجلدات معروفة بس؛ ده بيمشي على مستوى القرص الأول وملفات النظام الكبيرة.
	mux.HandleFunc("/api/space/top", guard(func(w http.ResponseWriter, r *http.Request) {
		// 1.4.1: مش بنخلي القراية دي تزاحم فحص شغال — الاتنين بيمشوا على نفس
		// القرص، والمستخدم كان بيستنى ٣٢ ثانية من غير ما يعرف ليه.
		scanMu.Lock()
		busy := len(scanRunning) > 0
		scanMu.Unlock()
		if busy {
			js(w, map[string]any{"ok": false, "busy": true, "why": "في فحص شغال دلوقتي — استنى يخلص وبعدها اضغط تاني."})
			return
		}
		logEv("space-top", nil)
		js(w, topFoldersPayload())
	}))
	mux.HandleFunc("/api/space", guard(func(w http.ResponseWriter, r *http.Request) {
		logEv("space-check", nil)
		home, _ := os.UserHomeDir()
		win := os.Getenv("SystemRoot")
		sd := os.Getenv("SystemDrive")
		if sd == "" {
			sd = "C:"
		}
		cands := []struct{ name, path, note string }{
			{"ملفات المستخدم المؤقتة", os.TempDir(), "آمن غالبًا. ستُنقل إلى محذوفات التطبيق بموافقتك."},
			{"مؤقت ويندوز", filepath.Join(win, "Temp"), "يحتاج صلاحية مدير للتنظيف."},
			{"Windows.old (نسخة ويندوز القديمة)", sd + `\Windows.old`, "يمكن إزالته من «تنظيف القرص» بعد التأكد من أنك لا تحتاج العودة. فهو يمنع العودة إلى النسخة القديمة."},
			{"ملفات تحديثات محمّلة", filepath.Join(win, "SoftwareDistribution", "Download"), "يعيد ويندوز تنزيلها إن احتاجها."},
			{"التنزيلات (Downloads)", filepath.Join(home, "Downloads"), "ملفاتك. ننقلها إلى قرص D بموافقتك، ولا تُحذف."},
			{"المستندات (Documents)", filepath.Join(home, "Documents"), "ملفاتك. النقل إلى قرص D بموافقتك فقط."},
			{"سطح المكتب (Desktop)", filepath.Join(home, "Desktop"), "ملفاتك."},
			{"الفيديوهات (Videos)", filepath.Join(home, "Videos"), "ملفاتك."},
			{"الصور (Pictures)", filepath.Join(home, "Pictures"), "ملفاتك."},
			{"سلة المحذوفات", sd + `\$Recycle.Bin`, "قد لا تُقاس كاملة دون صلاحية مدير."},
		}
		out := []Consumer{}
		for _, c := range cands {
			b, part, ok := dirSize(c.path, 12*time.Second)
			if ok {
				out = append(out, Consumer{c.name, b, part, c.note})
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Bytes > out[j].Bytes })
		f, t, got := freeBytes(sd + `\`)
		js(w, map[string]any{"platform": runtime.GOOS, "consumers": out, "free": f, "total": t, "freeOk": got})
	}))
}
