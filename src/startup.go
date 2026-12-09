package main

// قرار بدء التشغيل، منفصل عن أي أثر جانبي عشان يتختبر من غير ما نشغّل نسخ
// ولا نفتح بورتات. ده اللي بيمنع الحالة اللي حصلت: نسختين بيخدموا في نفس الوقت.

type startAction int

const (
	// actServe: إحنا النسخة الوحيدة، نفتح اللوحة.
	actServe startAction = iota
	// actExitFocused: فيه نسخة شغالة وردّت وفتحت تابها — نقفل إحنا.
	actExitFocused
	// actExitOtherRunning: فيه نسخة ماسكة القفل بس مش بترد — نقفل ونقول السبب على الشاشة.
	actExitOtherRunning
)

func planStartup(gotLock bool, reopen func() bool) startAction {
	if gotLock {
		return actServe
	}
	if reopen() {
		return actExitFocused
	}
	return actExitOtherRunning
}
