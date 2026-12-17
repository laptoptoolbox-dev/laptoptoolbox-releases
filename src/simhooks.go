package main

import "time"

// 1.4.51: نقاط استبدال للاختبار الحقيقي — الدوال الحقيقية هي الافتراضي،
// والبناء العادي مابيغيّرهاش. البناء بـ-tags simshort بيستبدلها عشان يشغّل
// السيناريو كامل من غير ويندوز ومن غير لمس النظام.

var (
	createRestorePointFn = createRestorePoint
	runDismStepFn        = runDismStep
	// simHook: لو اتحط، main بينده قبل أي تشغيل عادي (بناء الاختبار بس).
	simHook func() bool
)

// useSimHooks: بيتنده من ملف البناء التجريبي.
func useSimHooks(cr func(string, time.Time) (restoreResult, error), rd func(string) (int, string, string), hook func() bool) {
	createRestorePointFn = cr
	runDismStepFn = rd
	simHook = hook
}
