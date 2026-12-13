package main

// 1.3.45: النوم مش خمول.
// الحادثة: ١٠ ديسمبر ١١:٣١ م — تاب اللوحة مفتوح وضغطة «ابحث عن تحديث» رجّعت
// «Failed to fetch» خام، لأن البرنامج قفل نفسه بعد ما الجهاز صحّى من نوم.
// الحلقة كانت بتقيس الفرق بساعة جداريّة، فالنوم كان بيتحسب خمول.

import (
	"testing"
	"time"
)

// الجهاز نام ساعتين والبرنامج لسه شغال: مش خمول، ممنوع يقفل.
func TestSleepIsNotIdle(t *testing.T) {
	// جدارية ساعتين، رتيبة ثانيتين (النوم مش بيعدّي على الساعة الرتيبة).
	if !sleptBetween(2*time.Hour, 2*time.Second) {
		t.Fatal("قفزة ساعتين اتحسبت خمول — البرنامج هيرجع يقفل نفسه بعد النوم")
	}
	// تشغيل عادي: الاتنين متساويين.
	if sleptBetween(2*time.Second, 2*time.Second) {
		t.Fatal("تشغيل عادي اتحسب نوم")
	}
	// فرق صغير (٢٠ ثانية أو أقل) مش نوم.
	if sleptBetween(30*time.Second, 15*time.Second) {
		t.Fatal("فرق ١٥ ثانية اتحسب نوم")
	}
	if sleptBetween(-time.Second, 0) {
		t.Fatal("فرق سالب اتحسب نوم")
	}
}

// تاب حي: النبضة بتوصل بعد ٥ ثواني من المهلة، والبرنامج لازم يستنى لحد ما توصل
// ويسيب القفل. الاختبار بيعدّ الوقت بساعة وهمية، فلو المهلة اتشالت أو اتخطّت
// (رجّع صح فورًا) الاختبار بيفشل — مش بيمرّي نفسه.
func TestIdleExitSparesLiveTab(t *testing.T) {
	clock := time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	sleep := func(d time.Duration) { clock = clock.Add(d) }
	reads := 0
	read := func() int64 {
		reads++
		if clock.Sub(time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)) >= 5*time.Second {
			return 200 // النبضة وصلت
		}
		return 100
	}
	start := clock
	if !waitPingChange(100, 20*time.Second, now, sleep, read) {
		t.Fatal("النبضة وصلت وبرضه البرنامج كان هيقفل")
	}
	if clock.Sub(start) < 5*time.Second {
		t.Fatalf("رجّع «التاب حي» قبل ما النبضة توصل أصلًا (استنى %v)", clock.Sub(start))
	}
	if reads < 2 {
		t.Fatal("مراقبة النبضة محصلتش أكتر من مرة")
	}
}

// تاب مقفول فعلًا: مفيش نبضة → القفل مسموح، وبعد ما المهلة تخلص كاملة.
func TestIdleExitClosesDeadTab(t *testing.T) {
	clock := time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	sleep := func(d time.Duration) { clock = clock.Add(d) }
	start := clock
	got := waitPingChange(100, 20*time.Second, now, sleep, func() int64 { return 100 })
	if got {
		t.Fatal("مفيش نبضة وبرضه اعتبر إن التاب لسه حي")
	}
	if clock.Sub(start) < 20*time.Second {
		t.Fatalf("قفل قبل ما المهلة تخلص (%v)", clock.Sub(start))
	}
}

// الحدود نفسها: ٩٠ ثانية خمول، ومهلة ٢٠ ثانية قبل القفل.
func TestIdleLimits(t *testing.T) {
	if panelIdleLimit != 90*time.Second || panelResumeGrace != 20*time.Second {
		t.Fatalf("حدود الخمول اتغيرت من غير قرار: idle=%v grace=%v", panelIdleLimit, panelResumeGrace)
	}
}
