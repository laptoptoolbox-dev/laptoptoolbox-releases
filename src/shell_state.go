package main

import (
	"net/http"
	"os"
	"time"
)

// shellState: البيانات اللي الهيكل العام (الشريط + صف العنوان) بيحتاجها.
// قاعدة الصدق: أي رقم مش مقيس بيتشال من الرد، ومكانه بيقول السبب — مفيش صفر كدّاب.
func shellState(now time.Time) map[string]any {
	out := map[string]any{"ok": true, "version": version}
	if h, err := os.Hostname(); err == nil && h != "" {
		out["host"] = h
	} else {
		out["hostWhy"] = "مش قادر أقرا اسم الجهاز"
	}
	if free, total, ok := freeBytes(`C:\`); ok {
		out["freeC"] = free
		out["totalC"] = total
	} else {
		out["freeWhy"] = "مش قادر أقيس مساحة C: من هنا"
	}
	sess := map[string]any{"active": false}
	if info, ok := readHelperInfo(); ok && helperLive(info, now) {
		if st, err := helperAsk(info); err == nil {
			sess["active"] = true
			if v, ok := numFromAny(st["remaining_sec"]); ok {
				sess["remaining_sec"] = v
			} else {
				sess["why"] = "الجلسة شغالة بس مش قادر أقرا الوقت الباقي"
			}
		} else {
			sess["why"] = err.Error()
		}
	}
	out["sess"] = sess
	return out
}

// numFromAny: الرد بيوصل من JSON، فالأرقام بتبقى float64؛ ولو جاي من الكود مباشرة بتبقى int.
func numFromAny(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		return int64(n), true
	}
	return 0, false
}

// shellHandler: المسار اللي الواجهة بتناديه بعد التحميل وكل ٣٠ ثانية لعدّاد الجلسة.
func shellHandler(w http.ResponseWriter, r *http.Request) {
	js(w, shellState(time.Now()))
}
