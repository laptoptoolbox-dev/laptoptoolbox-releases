//go:build windows

package main

// «امسحه»: بيطلب من Defender يشيل التهديد، وبعدها بيقرا السجل تاني عشان
// النتيجة تبقى من الجهاز نفسه، مش من نجاح الأمر بس.

import (
	"strconv"
	"time"
)

func removeThreatFromDevice(id int64, now time.Time) map[string]any {
	if _, err := hiddenOut("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command",
		"Remove-MpThreat -ThreatID "+strconv.FormatInt(id, 10)+" -ErrorAction Stop"); err != nil {
		return map[string]any{"ok": false, "why": "أمر الإزالة رجع خطأ: " + err.Error(),
			"note": "مفيش تأكيد إن التهديد اتشال. اقرا السجل تاني وشوف حالته."}
	}
	// النتيجة الحقيقية: نقرا السجل من جديد ونشوف التهديد لسه موجود ولا لأ.
	rep := readThreatHistory(now)
	for _, r := range rep.Rows {
		if r.ThreatID == id {
			return map[string]any{"ok": false, "stillThere": true, "row": r,
				"why": "أمر الإزالة اتنفّذ، لكن التهديد لسه مسجّل في سجل Defender بحالة: " + r.Status + " (كود " + strconv.Itoa(r.StatusID) + ")."}
		}
	}
	return map[string]any{"ok": true, "gone": true,
		"msg": "التهديد رقم " + strconv.FormatInt(id, 10) + " مبقاش مسجّل في سجل Defender بعد الإزالة."}
}
