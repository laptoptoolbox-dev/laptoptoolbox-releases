package main

// 1.3.47: تاب السجل سطح للمستخدم — مفيش JSON خام ولا مفاتيح إنجليزية.
// كل سطر بيتحوّل لعربي: الوقت، نوع الحدث، والقيم اللي ليها معنى.

import (
	"strings"
	"testing"
	"unicode"
)

func TestLogTabSpeaksArabic(t *testing.T) {
	lines := []string{
		`{"t":"2026-12-10T23:10:00+02:00","ev":"app-start","version":"1.3.47","port":8099,"lan":"192.168.1.5"}`,
		`{"t":"2026-12-10T23:12:00+02:00","ev":"clean-job-done","files":12,"ok":true}`,
		`{"t":"2026-12-10T23:13:00+02:00","ev":"update-check-fail","stage":"manifest","why":"الخادم ما ردّش في الوقت المحدد"}`,
		`{"t":"2026-12-10T23:14:00+02:00","ev":"handler-panic","path":"/api/x","err":"runtime error: index out of range"}`,
		`{"t":"2026-12-10T23:15:00+02:00","ev":"weird-internal-thing","x":1}`,
		`{"t":"2026-12-10T23:16:00+02:00","ev":"remote-session-start","inputs":0}`,
	}
	for _, l := range lines {
		out := logLineForUser(l)
		if strings.ContainsAny(out, "{}[]\"") {
			t.Errorf("السطر لسه فيه JSON خام: %q", out)
		}
		for _, r := range out {
			if unicode.IsLetter(r) && r < 0x0600 {
				t.Errorf("السطر فيه حروف إنجليزية: %q", out)
				break
			}
		}
	}
	// القيم اللي ليها معنى بتظهر، واللي مالوش معنى بيتشال.
	out := logLineForUser(`{"t":"2026-12-10T23:12:00+02:00","ev":"clean-job-done","files":12,"ok":true}`)
	if !strings.Contains(out, "خلصت عملية تنظيف") || !strings.Contains(out, "عدد الملفات 12") {
		t.Errorf("السطر مش مقروء: %q", out)
	}
}

// كل مسار طويل لازم يكون له سقف مهلة أكبر من الافتراضي في اللوحة.
func TestPanelTimeoutsCoverLongRoutes(t *testing.T) {
	s := readUI(t, "app.js")
	for _, need := range []string{
		"'/api/update/apply', 300000", "'/api/advisor/run', 150000", "'/api/diag/run', 180000",
		"'/api/scan', 180000", "'/api/backup/run', 900000", "'/api/install/iso', 600000",
	} {
		if !strings.Contains(s, need) {
			t.Errorf("مهلة المسار ناقصة: %s", need)
		}
	}
	if !strings.Contains(s, "postTimeoutMs(u)") {
		t.Error("post() مابيستخدمش جدول المهل")
	}
}
