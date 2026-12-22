package main

// 1.3.19: كل فشل في زرار «شغّلني كمسؤول» لازم يطلع بسبب محدد وكود،
// مش رسالة عامة. الرسائل هنا مبنية على تفاصيل المحاولة نفسها.

import (
	"encoding/json"
	"fmt"
	"time"
)

// errCancelled: كود ويندوز لما المستخدم يلغي نافذة الصلاحيات (ERROR_CANCELLED).
const errCancelled = 1223

// elevationAttempt: تفاصيل محاولة الرفع.
type elevationAttempt struct {
	Exe      string
	Started  bool
	ShellErr uintptr // GetLastError بعد ShellExecuteExW
	InstApp  uintptr // hInstApp لما يكون ≤ 32
	Pid      int
	Exited   bool
	ExitCode uintptr
	LogEv    string
	LogAr    string
	WaitedMs int
}

// elevationMessage: رسالة عربية محددة لكل مسار فشل — مفيش «فشل» مبهمة.
func elevationMessage(a elevationAttempt) string {
	if !a.Started {
		switch {
		case a.ShellErr == errCancelled:
			return "نافذة الصلاحيات اتلغت (كود 1223). دوس «شغّلني كمسؤول» تاني واختار «نعم»."
		case a.InstApp != 0 && a.InstApp <= 32:
			return fmt.Sprintf("ويندوز رفض يفتح النسخة المرفوعة (كود %d) من الملف: %s. جرّب تشغّل الملف نفسه كمسؤول.", a.InstApp, a.Exe)
		default:
			return fmt.Sprintf("نداء فتح النسخة المرفوعة فشل (كود %d) للملف: %s.", a.ShellErr, a.Exe)
		}
	}
	if a.Exited {
		if a.LogAr != "" {
			return fmt.Sprintf("النسخة المرفوعة قامت وخرجت بكود %d. السبب اللي سجّلته: %s.", a.ExitCode, a.LogAr)
		}
		return fmt.Sprintf("النسخة المرفوعة قامت وخرجت بكود %d قبل ما ترد، ومفيش سبب مسجل عندها — غالبًا برنامج حماية منعها. اسمح للملف في برنامج الحماية وجرّب تاني.", a.ExitCode)
	}
	sec := a.WaitedMs / 1000
	if sec <= 0 {
		sec = 30
	}
	return fmt.Sprintf("النسخة المرفوعة شغالة (العملية %d) بس ما ردتش على اللوحة في %d ثانية. اقفل البرنامج من عندها وافتحه تاني، ولو اتكرر ابعت السجل.", a.Pid, sec)
}

// elevFailReasons: أسباب فشل النسخة المرفوعة اللي بتتكتب في السجل، بالعربي.
var elevFailReasons = map[string]string{
	"port-busy":                "البورت المفضل كان مش متاح (برنامج تاني واخده)",
	"port-busy-after-takeover": "البورت المفضل ما تحررش بعد قفل النسخة القديمة",
	"priv-mismatch":            "كانت فيه نسخة تانية شغالة بصلاحية مختلفة",
	"app-second-copy-silent":   "كانت فيه نسخة تانية ماسكة اللوحة",
	"older-instance-running":   "كانت فيه نسخة أقدم ماسكة اللوحة",
}

// elevationLogReason: سبب الفشل من سجل البرنامج، للأحداث المعروفة بس وبعد وقت المحاولة.
func elevationLogReason(since time.Time) (string, string) {
	for _, l := range tailLog(200) {
		var m struct{ T, Ev string }
		if json.Unmarshal([]byte(l), &m) != nil || m.Ev == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339, m.T)
		if err != nil || ts.Before(since) {
			continue
		}
		if ar, ok := elevFailReasons[m.Ev]; ok {
			return m.Ev, ar
		}
	}
	return "", ""
}
