package main

// 1.4.49 (ملاحظات البوابة): الخروج التلقائي لازم يشوف كل مهمة شغالة،
// ومايتصفّرش بالنبضة الدورية، والإشعار قبل الخروج يوصل للمستخدم فعلًا.

import (
	"strings"
	"testing"
	"time"
)

// ١) التنظيف/التسريع شغال = مفيش خروج (cleanMu ممسوك).
func Test1449IdleBusySeesClean(t *testing.T) {
	if idleBusyCore() {
		t.Skip("فيه مهمة شغالة في بيئة الاختبار — مش هنقيس")
	}
	cleanMu.Lock()
	busy := idleBusyCore()
	cleanMu.Unlock()
	if !busy {
		t.Fatal("التنظيف شغال ومفيش خروج لازم يمنع")
	}
}

// ٢) الفحص شغال = مفيش خروج.
func Test1449IdleBusySeesScan(t *testing.T) {
	markRunning("idle-test", true)
	busy := idleBusyCore()
	markRunning("idle-test", false)
	if !busy {
		t.Fatal("فحص الجهاز شغال ومفيش خروج لازم يمنع")
	}
}

// ٣) النسخة الاحتياطية شغالة = مفيش خروج.
func Test1449IdleBusySeesBackup(t *testing.T) {
	bkMu.Lock()
	old := bkRunning
	bkRunning = true
	bkMu.Unlock()
	busy := idleBusyCore()
	bkMu.Lock()
	bkRunning = old
	bkMu.Unlock()
	if !busy {
		t.Fatal("نسخة احتياطية شغالة ومفيش خروج لازم يمنع")
	}
}

// ٤) النبضة الدورية مش نشاط — وإلا العدّاد يتصفّر كل ٤ ثواني والبرنامج مايقفلش أبدًا.
func Test1449PingIsNotActivity(t *testing.T) {
	if activityPath("/api/ping") {
		t.Fatal("/api/ping مش المفروض يبقى نشاط")
	}
	for _, p := range []string{"/api/scan", "/api/r/keepalive", "/api/update/apply", "/api/log"} {
		if !activityPath(p) {
			t.Fatalf("%s المفروض يبقى نشاط", p)
		}
	}
	// نبضة واحدة بعد ١٦ دقيقة سكون مابترجّعش العدّاد: السكون بيتقاس بالساعة
	// اللي بتتظبط في touchActivity، والـping مابيندهاش خلاص.
	lastActivity.Store(time.Now().Add(-16 * time.Minute).UnixNano())
	if idleSince() < 15*time.Minute {
		t.Fatal("السكون اتصفّر من غير نشاط حقيقي")
	}
	touchActivity()
	if idleSince() > time.Minute {
		t.Fatal("النشاط الحقيقي مابيرجّعش العدّاد")
	}
}

// ٥) الإشعار نصه واضح وفيه المدة والمفتاح.
func Test1449IdleNoticeText(t *testing.T) {
	s := idleNotifyText(60)
	if !strings.Contains(s, "60") || !strings.Contains(s, "هيقفل خلال") {
		t.Fatalf("الإشعار مش بيقول هيقفل امتى: %s", s)
	}
	if !strings.Contains(s, "خليك شغال") {
		t.Fatalf("الإشعار مش بيدل على المفتاح: %s", s)
	}
	if strings.Contains(idleNotifyText(-5), "-") {
		t.Fatal("مدة سالبة في الإشعار")
	}
}
