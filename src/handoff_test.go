package main

// اختبارات تسليم التحديث من نسخة مرفوعة لنسخة عادية (1.4.7).

import (
	"os"
	"testing"
	"time"
)

// handoffDataDir: مجلد بيانات معزول لكل اختبار.
func handoffDataDir(t *testing.T) {
	t.Helper()
	old := dataDirPath()
	setDataDir(t.TempDir())
	t.Cleanup(func() { setDataDir(old) })
}

func TestHandoffFreshMarkerWaitsForLock(t *testing.T) {
	handoffDataDir(t)
	if err := writeHandoff(os.Getpid(), time.Now()); err != nil {
		t.Fatalf("كتابة العلامة فشلت: %v", err)
	}
	if !handoffWaiting(time.Now(), 0) {
		t.Fatal("علامة تسليم حديثة مش بتتحسب")
	}
	got := waitHandoffLock(time.Now(), 0, func() bool { return true }, func() {})
	if !got {
		t.Fatal("القفل ماخدش بعد التسليم")
	}
	if readHandoff() != nil {
		t.Fatal("علامة التسليم فضلت بعد ما القفل اتاخد")
	}
}

func TestHandoffStaleMarkerIgnored(t *testing.T) {
	handoffDataDir(t)
	if err := writeHandoff(os.Getpid(), time.Now().Add(-5*time.Minute)); err != nil {
		t.Fatalf("كتابة العلامة فشلت: %v", err)
	}
	if handoffWaiting(time.Now(), 0) {
		t.Fatal("علامة قديمة اتحسبت تسليم جاري")
	}
	if waitHandoffLock(time.Now(), 0, func() bool { return true }, func() {}) {
		t.Fatal("استنى على علامة قديمة")
	}
}

// العلامة بتاعتنا نفسها مش تسليم: إحنا مش بنستنى نفسنا.
func TestHandoffSelfMarkerIgnored(t *testing.T) {
	handoffDataDir(t)
	if err := writeHandoff(os.Getpid(), time.Now()); err != nil {
		t.Fatalf("كتابة العلامة فشلت: %v", err)
	}
	if handoffWaiting(time.Now(), os.Getpid()) {
		t.Fatal("العلامة بتاعتنا اتحسبت تسليم من نسخة تانية")
	}
}

// القفل ما اتفتحش في الوقت: بترجع false بدل ما تفضل معلّقة للأبد.
func TestHandoffGivesUpWhenLockStaysBusy(t *testing.T) {
	handoffDataDir(t)
	if err := writeHandoff(os.Getpid(), time.Now()); err != nil {
		t.Fatalf("كتابة العلامة فشلت: %v", err)
	}
	tries := 0
	got := waitHandoffLock(time.Now(), 0, func() bool { tries++; return false }, func() {})
	if got {
		t.Fatal("رجّع إنه خد القفل وهو ماخدهوش")
	}
	if tries == 0 {
		t.Fatal("ماحاولش ياخد القفل أصلًا")
	}
}
