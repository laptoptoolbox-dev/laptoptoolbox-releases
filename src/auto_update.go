package main

// 1.4.63 (طلب سبكي، عن طريق main): تحديث من غير أي ضغطة.
//
// سبكي مش بيدوس أزرار، فالتحديث مايقفش على كارت: البرنامج بيقرا المانيفست
// الموقّع في الخلفية، بينزّل النسخة الجديدة ويتحقق من توقيعها وبصمتها، وبيطبّقها
// لوحده في أول لحظة أمان — إما وهو شغال وساكن، وإما على أول تشغيل جاي لو كان
// نزّل التحديث قبل ما يقفل.
//
// اللي مابيتغيّرش: التحقق. مفيش تنزيل ولا تشغيل لأي ملف مش موقّع ومطابق للبصمة،
// ومفيش تنفيذ والتحديث شغال، والرجوع للنسخة القديمة لسه زي ما هو.
//
// إمتى ممنوع يطبّق (بيستنى الدورة الجاية):
//   • فيه جلسة تحكم من الهاتف.
//   • فيه تنظيف أو فحص أو تحديث ويندوز أو تنزيل نسخة شغال.
//   • فيه أمر مستني موافقة على الشاشة.
//   • اللوحة مفتوحة أو اتلمست في آخر autoUpdateIdle.

import (
	"encoding/json"
	"os"
	"time"
)

const (
	// autoUpdateFirst: أول فحص بعد الإقلاع — بعد ما البرنامج يستقر.
	autoUpdateFirst = 2 * time.Minute
	// autoUpdateEvery: كل قد إيه يعيد الفحص.
	autoUpdateEvery = 3 * time.Hour
	// autoUpdateIdle: لازم تعدّي المدة دي من غير لمس للوحة قبل التطبيق.
	autoUpdateIdle = 10 * time.Minute
)

// autoUpdateBusyWhy: سبب الانتظار، وفاضي معناه «مفيش مانع».
func autoUpdateBusyWhy(now time.Time) string {
	if remoteBusy() {
		return "فيه جلسة تحكم من الهاتف"
	}
	if cleanRunningNow() {
		return "فيه تنظيف شغال"
	}
	// 1.4.64 (رفض الجودة): الفحص الشامل كان ناقص من البوابة.
	if scanBusy() {
		return "فيه فحص شغال"
	}
	if lcuRunning() {
		return "فيه تحديث ويندوز شغال"
	}
	if st := isoSnapshot(); st.Active {
		return "فيه تنزيل نسخة ويندوز شغال"
	}
	if pendingCount() > 0 {
		return "فيه أمر مستني موافقة على الشاشة"
	}
	if lp := lastPing.Load(); lp > 0 && now.Sub(time.Unix(0, lp)) < autoUpdateIdle {
		return "اللوحة مفتوحة أو اتلمست قريب"
	}
	return ""
}

// autoUpdateTick: دورة واحدة. بترجّع وصف اللي حصل (بيتسجل).
func autoUpdateTick(now time.Time) string {
	if updateManifestURL() == "" {
		return ""
	}
	n, err := checkUpdateOnce(now)
	if err != nil {
		// فحص فاشل مش مشكلة للمستخدم: بيتسجل وبيستنى الدورة الجاية.
		logEv("auto-update-check-fail", map[string]any{"why": firstN(err.Error(), 120)})
		return ""
	}
	if cmp, cerr := compareVersion(n.Version, version); cerr != nil || cmp <= 0 {
		return ""
	}
	if why := autoUpdateBusyWhy(now); why != "" {
		logEv("auto-update-deferred", map[string]any{"version": n.Version, "why": why})
		return "deferred: " + why
	}
	v, err := selfUpdate(now)
	if err != nil {
		logEv("auto-update-fail", map[string]any{"version": n.Version, "why": firstN(err.Error(), 160)})
		return "fail: " + firstN(err.Error(), 120)
	}
	logEv("auto-update-apply", map[string]any{"from": version, "to": v})
	return "applied: " + v
}

// autoUpdateStagedOnStart: لو فيه تحديث اتنزّل في جلسة سابقة واتأجّل تطبيقه،
// بيتطبّق هنا قبل أي حاجة تانية — يعني «على أول تشغيل جاي».
// بيرجّع true لو بدأ التطبيق (وساعتها البرنامج لازم يقفل فورًا).
func autoUpdateStagedOnStart(now time.Time) bool {
	// نسخة تانية شغالة = مش دورنا. القفل نفسه بيتاخد بعد شوية، والفحص ده
	// عشان ما نبدأش تطبيق واحنا مش النسخة اللي بتخدم.
	if in := readInstance(); in != nil && !procGone(in.Pid) {
		return false
	}
	b, err := os.ReadFile(planPath())
	if err != nil {
		return false
	}
	var pl updatePlan
	if json.Unmarshal(b, &pl) != nil {
		return false
	}
	// 1.4.64 (رفض الجودة): الحكم على الخطة بنفس دالة المساعد (توقيع، صلاحية،
	// أرضية، أحدث). وكانت checkPlanExe بترفض أي مسار جوه مجلد التحديث، والخطة
	// الحقيقية دايمًا هناك، فالخطة كانت بتتمسح في صمت.
	m, err := stageVerdict(pl, now, version)
	if err != nil {
		// 1.4.65 (رفض الجودة): لو نسخة الخطة = نسختنا الشغالة، يبقى دي الخطة
		// اللي جابتنا. ممنوع تتمسح — writeStartupMarker بتقرا نفس الملف عشان
		// تكتب علامة «النسخة الجديدة قامت»، ومسحها كان بيخلي التحديث يفشل
		// ويرجع القديمة كل مرة.
		if planBroughtUsHere(pl, version) {
			return false
		}
		cleanupUpdateDir()
		return false
	}
	if !insideDir(pl.NewExe, updateDir()) {
		cleanupUpdateDir()
		return false
	}
	if insideDir(pl.CurExe, updateDir()) {
		cleanupUpdateDir()
		return false
	}
	helper := stageHelperPath()
	if stagedHelperOKFn(helper, pl.CurExe) != nil {
		cleanupUpdateDir()
		return false
	}
	if _, err := spawnHelper(helper, "--apply-update", pl.CurExe); err != nil {
		logEv("auto-update-start-fail", map[string]any{"why": firstN(err.Error(), 120)})
		return false
	}
	logEv("auto-update-apply-staged", map[string]any{"from": version, "to": m.Version})
	return true
}

// planBroughtUsHere: هل الخطة دي هي اللي جابت النسخة الشغالة؟
func planBroughtUsHere(pl updatePlan, cur string) bool {
	var m Manifest
	if json.Unmarshal(pl.Manifest, &m) != nil {
		return false
	}
	return m.Version == cur
}

// updateStartup: إحنا بداية تحديث؟ الخطة اللي في مجلد التحديث نسختها = نسختنا،
// يعني النسخة دي هي اللي المساعد حطّها والخطة لسه موجودة عشان تكتب العلامة.
func updateStartup() bool {
	b, err := os.ReadFile(planPath())
	if err != nil {
		return false
	}
	var pl updatePlan
	if json.Unmarshal(b, &pl) != nil {
		return false
	}
	return planBroughtUsHere(pl, version)
}

// startAutoUpdateLoop: الحلقة الدورية. مابتلمسش حاجة لو مفيش تحديث.
func startAutoUpdateLoop() {
	go func() {
		t := time.NewTimer(autoUpdateFirst)
		defer t.Stop()
		for {
			<-t.C
			autoUpdateTick(time.Now())
			t.Reset(autoUpdateEvery)
		}
	}()
}
