package main

// 1.4.48: خروج كامل تلقائي عند عدم الاستخدام — طلب المستخدم: «مش كل مرة هعمل
// كيل للنسخة، اعملها بتقفل تلقائي بشكل كامل مدام مش مستخدمة».
//
// القواعد: ١٥ دقيقة من غير أي نشاط (مفيش أمر من القناة، مفيش نداء للوحة،
// مفيش مهمة شغالة) → إشعار قبلها بدقيقة، وبعدها خروج كامل. لو فيه مهمة شغالة
// (تحديث/نقطة استعادة/تفعيل حماية/نسخة احتياطية/جلسة تحكم) مفيش خروج.
// ومفتاح «خليك شغال» في اللوحة بيوقف الخروج تمامًا، لأن البرنامج المقفول
// مش بيستقبل أوامر عن بُعد.

import (
	"sync/atomic"
	"time"
)

// 1.4.50: متغيّرات مش ثوابت، عشان الاختبار الحقيقي يشغّل البرنامج بثوابت
// وقت مضغوطة (بناء بـ-tags idleshort) ويقيس الخروج بالفعل.
var (
	idleExitAfter = 15 * time.Minute
	idleNoticeAt  = 14 * time.Minute // إشعار قبل الخروج بدقيقة على الأقل
	idleTickEvery = 30 * time.Second
)

var (
	lastActivity = atomic.Int64{} // unix nano
	idleNotified = atomic.Bool{}
)

// touchActivity: أي نشاط حقيقي — أمر قناة، أو نداء من اللوحة على نفس الجهاز.
func touchActivity() {
	lastActivity.Store(time.Now().UnixNano())
	idleNotified.Store(false)
}

// idleSince: قد إيه من غير نشاط. صفر لو لسه مافيش نشاط مسجّل.
func idleSince() time.Duration {
	t := lastActivity.Load()
	if t == 0 {
		return 0
	}
	return time.Since(time.Unix(0, t))
}

// idleBusyCore: الشغل اللي بيتقري من غير أي قفل بيتعارض مع rMu.
// (rState بيمسك rMu وبيقرا الحالة، فممنوع ننده remoteBusy من جوّه.)
// التغطية لازم تكون زي appBusy() وزيادة: تحديث، تنظيف/تسريع (cleanMu)،
// فحص الجهاز (scanBusy)، نسخة احتياطية (bkRunning)، تحديث ويندوز، نقطة
// استعادة، تفعيل حماية، إصلاح مكوّنات.
func idleBusyCore() bool {
	// 1.4.53: مسار الإصلاح الشغال وأي أمر مستني موافقة بيمنعوا الخروج التلقائي.
	// الليلة اللي فاتت البرنامج قفل نفسه وسط sfc، والكارت المستني ضاع.
	if flowRunning() || pendingCount() > 0 {
		return true
	}
	if updating.Load() || dismRunning() {
		return true
	}
	if lcuRunning() || restoreRunning() || restoreEnableSnapshot().Phase == "running" {
		return true
	}
	if !cleanMu.TryLock() {
		return true
	}
	cleanMu.Unlock()
	if scanBusy() || backupRunning() {
		return true
	}
	return false
}

// idleBusy: فيه شغل شغال، فالخروج ممنوع. بيتنده من حلقة الخروج بس (مفيش قفل ممسوك).
func idleBusy() bool {
	if idleBusyCore() {
		return true
	}
	return remoteBusy()
}

// idleLeft: الثواني الباقية قبل الخروج. صفر = مستحق.
func idleLeft(idle time.Duration) int {
	left := int((idleExitAfter - idle).Seconds())
	if left < 0 {
		return 0
	}
	return left
}

// idleExitLine: السطر اللي بيتعرض في اللوحة. مفيش رقم مخترع: الثواني مقيسة.
func idleExitLine(keep bool, idle time.Duration) string {
	if keep {
		return "البرنامج هيفضل شغال لحد ما تقفله إنت، عشان الأوامر عن بُعد توصلك."
	}
	if idle >= idleNoticeAt {
		return "مفيش استخدام من " + itoa64(int64(idle.Minutes())) + " دقيقة — البرنامج هيقفل خلال " +
			itoa64(int64(idleLeft(idle))) + " ثانية. لو عايز الأوامر عن بُعد توصلك، فعّل «خليك شغال»."
	}
	return "البرنامج بيقفل لوحده بعد ١٥ دقيقة من غير استخدام. البرنامج المقفول مش بيستقبل أوامر عن بُعد."
}

// idleNotifyText: نص الإشعار اللي بيظهر على الشاشة قبل الخروج.
func idleNotifyText(left int) string {
	if left < 0 {
		left = 0
	}
	return "البرنامج هيقفل خلال " + itoa64(int64(left)) + " ثانية لأن مفيش استخدام.\n\n" +
		"لو عايزه يفضل شغال عشان الأوامر عن بُعد توصلك، افتح اللوحة وفعّل «خليك شغال عشان الأوامر توصلك»."
}

// periodicPaths: نداءات دورية من اللوحة بتيجي بفعل POST ومش فعل مستخدم.
// أي نداء دوري جديد لازم يتضاف هنا، والتست بيتأكد إن دي كل النداءات الدورية
// اللي في الواجهة.
var periodicPaths = map[string]bool{"/api/ping": true}

// activityRequest: النشاط الحقيقي = فعل من المستخدم (POST/PUT/PATCH/DELETE)
// على مسار مش نداء دوري. كل قراءة (GET/HEAD) مش نشاط، لأن اللوحة بتقرا
// كل شوية من غير ما حد يلمسها.
func activityRequest(method, path string) bool {
	if periodicPaths[path] {
		return false
	}
	switch method {
	case "POST", "PUT", "PATCH", "DELETE":
		return true
	}
	return false
}

// activityPath: توافق للخلف — الفحص بقى بالنوع والمسار.
func activityPath(path string) bool { return activityRequest("POST", path) }

// idleExitState: الحالة للوحة.
func idleExitState() map[string]any {
	keep := appCfg.KeepRunning
	idle := idleSince()
	return map[string]any{
		"keep":     keep,
		"idleSecs": int(idle.Seconds()),
		"leftSecs": idleLeft(idle),
		"notice":   !keep && idle >= idleNoticeAt,
		"busy":     idleBusyCore(),
		"line":     idleExitLine(keep, idle),
	}
}

// idleExitLoop: الفحص الدوري. بيخرج من البرنامج بالكامل، ومش بيخرج وفيه شغل.
func idleExitLoop() {
	for {
		time.Sleep(idleTickEvery)
		if appCfg.KeepRunning {
			continue
		}
		if idleBusy() {
			touchActivity()
			continue
		}
		idle := idleSince()
		if idle >= idleExitAfter {
			logEv("idle-exit", map[string]any{"idleSecs": int(idle.Seconds())})
			opsExit()
			return
		}
		if idle >= idleNoticeAt && idleNotified.CompareAndSwap(false, true) {
			left := idleLeft(idle)
			logEv("idle-notice", map[string]any{"idleSecs": int(idle.Seconds()), "leftSecs": left})
			// 1.4.49: إشعار حقيقي على الشاشة، مش سطر في السجل بس.
			notifyIdleExit(left)
		}
	}
}
