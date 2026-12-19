package main

// qa-1323: بعد الاستيلاء، البورت مش بيتحرر في نفس اللحظة. الاختبارات دي بتقيس
// الحجز على بورت ماسكاه عملية بتتقفل، مش على دالة وهمية.

import (
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestBindRetryWaitsForPortToFreeUp: البورت ماسكاه عملية بتتقفل بعد شوية.
// المحاولة الأولى بتفشل، وإعادة المحاولة بتنجح.
func TestBindRetryWaitsForPortToFreeUp(t *testing.T) {
	port := freePort(t)
	holder, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("مش قادر أمسك البورت: %v", err)
	}
	if _, _, err := bindLocal(port); err == nil {
		t.Fatal("حجز البورت نجح وهو ماسكاه حد تاني")
	}
	go func() { time.Sleep(500 * time.Millisecond); holder.Close() }()

	start := time.Now()
	ln, got, err := bindLocalRetry(port, 3*time.Second)
	if err != nil {
		t.Fatalf("إعادة المحاولة فشلت والبورت اتحرر: %v", err)
	}
	defer ln.Close()
	if got != port {
		t.Fatalf("اتحجز على بورت %d بدل %d", got, port)
	}
	if time.Since(start) < 300*time.Millisecond {
		t.Fatal("نجح من أول محاولة: الاختبار مش بيقيس إعادة المحاولة")
	}
}

// TestBindRetryFailsWhenPortStaysHeld: البورت ماسكاه برنامج تاني فعلًا.
func TestBindRetryFailsWhenPortStaysHeld(t *testing.T) {
	port := freePort(t)
	holder, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("مش قادر أمسك البورت: %v", err)
	}
	defer holder.Close()
	if _, _, err := bindLocalRetry(port, 400*time.Millisecond); err == nil {
		t.Fatal("ادّعى إنه حجز بورت ماسكاه برنامج تاني")
	}
}

// TestTakeoverFailureMessageTellsTheTruth: بعد الاستيلاء، الرسالة ما تقولش
// للمستخدم يقفل برنامج إحنا نفسنا قافلينه.
func TestTakeoverFailureMessageTellsTheTruth(t *testing.T) {
	msg := portBusyAfterTakeoverMsg(8099, os.ErrPermission)
	for _, bad := range []string{"اقفل البرنامج اللي واخد البورت", "برنامج تاني على الجهاز"} {
		if strings.Contains(msg, bad) {
			t.Fatalf("الرسالة بتحوّل المستخدم على برنامج غلط: %q", msg)
		}
	}
	if !strings.Contains(msg, "8099") || !strings.Contains(msg, "مقدرتش أحجز") {
		t.Fatalf("الرسالة مش بتقول الحقيقة وكود الخطأ: %q", msg)
	}
}

// TestBindPanelAfterTakeoverFallsBackToAnotherPort: البورت مش بيتحرر خالص.
// لازم نفضل شغالين على بورت تاني بدل ما الجهاز يقعد من غير لوحة.
func TestBindPanelAfterTakeoverFallsBackToAnotherPort(t *testing.T) {
	port := freePort(t)
	holder, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("مش قادر أمسك البورت: %v", err)
	}
	defer holder.Close()

	ln, got, err := bindPanel(port, true)
	if err != nil {
		t.Fatalf("ساب الجهاز من غير لوحة والبورت التاني فاضي: %v", err)
	}
	defer ln.Close()
	if got == port {
		t.Fatal("قال إنه حجز البورت الماسكاه حد")
	}
	if got <= port || got > port+8 {
		t.Fatalf("بورت الاحتياطي %d بعيد عن %d", got, port)
	}
	if !portAnswers(got) {
		t.Fatalf("بورت الاحتياطي %d مش بيرد", got)
	}
}

// TestBindPanelFallsBackToFreePort: 1.4.36 — البورت ديناميكي. لو البورت
// المفضّل ماسكاه برنامج تاني (مش نسختنا)، البرنامج بيفتح على أول بورت فاضي
// بدل ما يقف برسالة «البورت مشغول». ده السيناريو اللي حصل على جهاز سبكي:
// 8099 كان واخده برنامج تاني، واللوحة ما فتحتش خالص.
func TestBindPanelFallsBackToFreePort(t *testing.T) {
	port := freePort(t)
	holder, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("مش قادر أمسك البورت: %v", err)
	}
	defer holder.Close()

	ln, got, err := bindPanel(port, false)
	if err != nil {
		t.Fatalf("وقف بدل ما ياخد بورت فاضي: %v", err)
	}
	defer ln.Close()
	if got == port {
		t.Fatal("قال إنه حجز البورت الماسكاه حد")
	}
	if got <= port || got > port+60 {
		t.Fatalf("البورت البديل %d بره المدى المتوقع حول %d", got, port)
	}
	if !portAnswers(got) {
		t.Fatalf("البورت البديل %d مش بيرد", got)
	}
}

// ومفيش أي رسالة «البورت مشغول من برنامج تاني» في البرنامج — مفيش سيناريو
// تظهر فيه بعد ما البورت بقى ديناميكي.
func TestNoPortBusyMessageAnywhere(t *testing.T) {
	for _, f := range []string{"main.go", "instance.go", "startup.go", "elevate_attempt.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "مشغول من برنامج تاني") {
			t.Fatalf("%s لسه فيه رسالة «البورت مشغول من برنامج تاني»", f)
		}
	}
}

// TestPanelReopensAfterFailedHandoff: لو التسليم فشل، البورت لازم يرجع يرد
// حتى لو البورت الأساسي ماسكاه حد.
func TestPanelReopensAfterFailedHandoff(t *testing.T) {
	dir, port, restore := handoffTestEnv(t)
	defer restore()
	_ = dir

	holder, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("مش قادر أمسك البورت: %v", err)
	}
	defer holder.Close()
	panelMux = http.NotFoundHandler()
	if err := reopenPanelListener(); err != nil {
		t.Fatalf("مش قادر أرجّع اللوحة: %v", err)
	}
	if panelPort == port {
		t.Fatal("ادّعى إنه فتح على البورت الماسكاه حد")
	}
	if !portAnswers(panelPort) {
		t.Fatalf("اللوحة مش بترد على %d", panelPort)
	}
	closePanelListener()
}

// TestMainUsesTakeoverBindPath: المسار في main لازم يعدّي على bindPanel بالعلامة.
func TestMainUsesTakeoverBindPath(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, "bindPanel(prefPort, killedOther)") {
		t.Fatal("main مش بيستخدم مسار الحجز بعد الاستيلاء")
	}
	if !strings.Contains(src, "noFreePortMsg(prefPort)") {
		t.Fatal("رسالة الفشل بعد الاستيلاء مش موصولة")
	}
	if strings.Count(src, "killedOther = true") < 2 {
		t.Fatal("الاستيلاء مش بيسجّل إنه قفل نسخة، فالحجز مش هيعيد المحاولة")
	}
}
