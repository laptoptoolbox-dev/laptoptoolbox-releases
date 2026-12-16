package main

// 1.3.19: النسخة المرفوعة بتستلم اللوحة بدل ما تقفل بديالوج.
// الاختبارات دي بتمشي على نفس الترتيب اللي الجهاز بيمشيه: طلب خروج، استنى ٥
// ثواني، أنهِ لو لزم، وبعدها اخدم — وبالترتيب ده بالظبط.

import (
	"errors"
	"strings"
	"testing"
	"time"
)

type takeOverFake struct {
	steps     []string
	lockAt    int // القفل بيتفتح بعد كام محاولة TryLock (0 = من أول مرة، -1 = أبدًا)
	lockCalls int
	termErr   error
	exitErr   error
	inst      *instInfo
}

func (f *takeOverFake) env() takeOverEnv {
	return takeOverEnv{
		Instance:    func() *instInfo { return f.inst },
		RequestExit: func(int, string) error { f.steps = append(f.steps, "exit"); return f.exitErr },
		TryLock: func() bool {
			f.lockCalls++
			if f.lockAt < 0 {
				return false
			}
			if f.lockAt == 0 || f.lockCalls >= f.lockAt {
				f.steps = append(f.steps, "lock")
				return true
			}
			return false
		},
		Terminate: func(int) error { f.steps = append(f.steps, "terminate"); return f.termErr },
		Sleep:     func(time.Duration) {},
	}
}

// ١) لو القديمة قفلت لوحدها: بنستلم من غير ما ننهيها.
func TestTakeOverWinsWithoutTerminating(t *testing.T) {
	f := &takeOverFake{lockAt: 2, inst: &instInfo{Pid: 42, Port: 8099, Secret: "s"}}
	ok, why := takeOverRunning(f.env())
	if !ok {
		t.Fatalf("الاستلام فشل: %s", why)
	}
	for _, s := range f.steps {
		if s == "terminate" {
			t.Fatal("أنهيت النسخة القديمة رغم إنها قفلت لوحدها")
		}
	}
	if f.steps[0] != "exit" {
		t.Fatalf("أول خطوة لازم تكون طلب خروج، طلعت %v", f.steps)
	}
}

// ٢) لو ما قفلتش: بننهيها بعد الاستناه، وبنخدم.
func TestTakeOverTerminatesWhenOldDoesNotQuit(t *testing.T) {
	f := &takeOverFake{lockAt: -1, inst: &instInfo{Pid: 42, Port: 8099, Secret: "s"}}
	// القفل بيتفتح بعد التنهية
	env := f.env()
	env.TryLock = func() bool {
		for _, s := range f.steps {
			if s == "terminate" {
				return true
			}
		}
		return false
	}
	ok, why := takeOverRunning(env)
	if !ok {
		t.Fatalf("الاستلام فشل بعد التنهية: %s", why)
	}
	if len(f.steps) != 2 || f.steps[0] != "exit" || f.steps[1] != "terminate" {
		t.Fatalf("الترتيب غلط: %v", f.steps)
	}
}

// ٣) لو التنهية نفسها فشلت: بنقفل بسبب واضح فيه رقم العملية.
func TestTakeOverFailsWithReasonWhenTerminateFails(t *testing.T) {
	f := &takeOverFake{lockAt: -1, termErr: errors.New("access denied"), inst: &instInfo{Pid: 777, Port: 8099, Secret: "s"}}
	ok, why := takeOverRunning(f.env())
	if ok {
		t.Fatal("قال استلم وهو ما استلمش")
	}
	if !strings.Contains(why, "777") || !strings.Contains(why, "access denied") {
		t.Fatalf("السبب مش واضح: %q", why)
	}
	// 1.4.43: آخر حل بقى أمر إغلاق يدوي واضح بدل «اعمل ريستارت».
	if !strings.Contains(takeOverFailedMsg(why, 777, false), "taskkill") {
		t.Fatal("رسالة الفشل لازم تقول آخر حل")
	}
}

// ٤) مفيش ملف نسخة شغالة: بنستنى القفل برضه، ونخدم لو اتفتح.
func TestTakeOverWithoutInstanceFile(t *testing.T) {
	f := &takeOverFake{lockAt: 2, inst: nil}
	ok, why := takeOverRunning(f.env())
	if !ok {
		t.Fatalf("لازم نخدم لما القفل يبقى فاضي: %s", why)
	}
	if len(f.steps) != 1 || f.steps[0] != "lock" {
		t.Fatalf("مفيش داعي لطلب خروج من غير ملف نسخة: %v", f.steps)
	}
}

// ٥) رسالة الفشل ما تقولش «تم» ولا توعد بحاجة.
func TestTakeOverFailedMsgIsHonest(t *testing.T) {
	m := takeOverFailedMsg("النسخة القديمة مشغولة (409)", 777, false)
	if !strings.Contains(m, "409") {
		t.Fatalf("الرسالة لازم فيها السبب: %q", m)
	}
	if strings.Contains(m, "تم") {
		t.Fatalf("الرسالة بتقول تم وهي فاشلة: %q", m)
	}
}

// ٦) نتيجة تحديث قديمة «new_running» والنسخة الشغالة هي نفسها: تتشال، مفيش بانر.
func TestStaleUpdateResultIsCleared(t *testing.T) {
	if !staleUpdateResult("1.3.18", updateResult{OK: false, State: "new_running", Version: "1.3.18"}) {
		t.Fatal("النتيجة القديمة ما اتشالتش — البانر المتناقض هيفضل")
	}
	if staleUpdateResult("1.3.18", updateResult{OK: false, State: "new_running", Version: "1.3.19"}) {
		t.Fatal("نتيجة بتتكلم عن نسخة تانية اتشالت غلط")
	}
	if staleUpdateResult("1.3.18", updateResult{OK: true, State: "installed", Version: "1.3.18"}) {
		t.Fatal("نتيجة نجاح اتشالت")
	}
}
