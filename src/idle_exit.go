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
	// 1.4.56: مفيش قفل ذاتي — السطر بيقول الحقيقة في كل الحالات.
	return "البرنامج بيفضل شغال لحد ما تقفله إنت — مفيش قفل تلقائي في أي حالة."
}

// 1.4.56: نص الإشعار «هيقفل خلال ... ثانية» اتشال مع القفل الذاتي نفسه.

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
	_ = keep
	_ = idle
	return map[string]any{
		"keep":     true,
		"idleSecs": int(idleSince().Seconds()),
		"leftSecs": 0,
		"notice":   false,
		"busy":     idleBusyCore(),
		"line":     idleExitLine(keep, idle),
	}
}

// 1.4.56: مفيش خروج ذاتي خلاص. كان فيه idleExitLoop بيقفل البرنامج بعد ١٥
// دقيقة خمول، والمستخدم اشتكى إنه بيرجع يلاقيه مقفول والأوامر مش بترد. الحلقة
// اتشالت بالكامل، ومفيش أي مسار في البرنامج بينده opsExit من الخمول.
// الشغل اللي على الجهاز (تحديث/إصلاح/نسخة احتياطية) بيمنع أي خروج زي الأول،
// بس دلوقتي مفيش خروج أصلًا.

// resumeGap: هل الفرق بين قراءتين كبير لدرجة إن الجهاز كان نايم؟ (١.٤.٥٦)
// الساعة بتبدأ تقفز للأمام بعد النوم، فبنستخدمها كإشارة إن القناة محتاجة
// تتبعت من جديد قبل ما الأوامر تضيع.
func resumeGap(prev, now time.Time) bool {
	if prev.IsZero() {
		return false
	}
	return now.Sub(prev) > 2*time.Minute
}

// resumeWatch: بيراقب قفزة الوقت. لو الجهاز نام وصحي، القناة بتتبعت من جديد
// فورًا بدل ما تستنى الفحص الدوري.
func resumeWatch() {
	prev := time.Now()
	for {
		time.Sleep(30 * time.Second)
		now := time.Now()
		if resumeGap(prev, now) {
			logEv("resume", map[string]any{"gapSecs": int(now.Sub(prev).Seconds())})
			touchActivity()
			stopChannel()
			startChannel()
		}
		prev = now
	}
}
