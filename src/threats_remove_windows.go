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
	// النتيجة الحقيقية من السجل نفسه — مش من نجاح الأمر. القرار في
	// threatRemovalVerdict عشان يتختبر على أي نظام.
	return threatRemovalVerdict(id, readThreatHistory(now))
}
