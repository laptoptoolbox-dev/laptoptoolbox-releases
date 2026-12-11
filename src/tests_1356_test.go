package main

// 1.3.56: الفحص لازم يفضل مفيد على جهاز ذاكرته ممتلئة.
// ١) الذاكرة والأقراص والبرامج الثقيلة بتتقري جوه البرنامج، مش بعملية PowerShell.
// ٢) قياسات PowerShell بقت واحدة واحدة مش ثمانية مع بعض.
// ٣) فشل البطارية ليه سبب من قاموس ثابت.
// ٤) الأمر اللي بيترفض بسبب النسخة بيبان في اللوحة بكلام واضح.

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCheapProbesRunInProcess(t *testing.T) {
	b, err := os.ReadFile("probe_native_windows.go")
	if err != nil {
		t.Fatalf("مفيش قياسات مباشرة: %v", err)
	}
	src := string(b)
	for _, must := range []string{"GlobalMemoryStatusEx", "GetProcessMemoryInfo", "fixedDriveRoots", "CreateToolhelp32Snapshot"} {
		if !strings.Contains(src, must) {
			t.Fatalf("القياس المباشر ناقص: %s", must)
		}
	}
	for _, banned := range []string{"psCommand(", "runPSWith(", "exec.Command"} {
		if strings.Contains(src, banned) {
			t.Fatalf("القياس المباشر لسه بينفّذ عملية: %s", banned)
		}
	}
	// التوزيع: الرخيص بيتجرب الأول، وبعده PowerShell.
	m, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	ms := string(m)
	i := strings.Index(ms, "func probeDispatch(")
	if i < 0 {
		t.Fatal("مفيش probeDispatch: القياسات الرخيصة ممكن ترجع لـPowerShell")
	}
	tail := ms[i:]
	j := strings.Index(tail, "nativeProbe(key, timeout)")
	k := strings.Index(tail, "runPSWith(key, timeout)")
	if j < 0 || k < 0 || j > k {
		t.Fatal("الترتيب غلط: لازم nativeProbe الأول وبعده runPSWith")
	}
}

func TestPSProbesRunOneAtATime(t *testing.T) {
	if scanProbeConcurrency != 1 {
		t.Fatalf("عدد قياسات PowerShell المتوازية = %d، المفروض 1 على جهاز ممتلئ الذاكرة", scanProbeConcurrency)
	}
}

func TestBatteryReasonIsFixedVocabulary(t *testing.T) {
	allowed := map[string]bool{
		"": true,
		"مفيش بطارية على الجهاز":                true,
		"تعريف البطارية رفض الاستعلام":          true,
		"الاستعلام عن البطارية فشل":             true,
		"الاستعلام عن البطارية اتأخر عن المهلة": true,
		"تعريف البطارية مش مدعوم على النسخة دي": true,
	}
	cases := []Probe{
		{TimedOut: true},
		{Unsupported: true, Err: "غير مدعوم"},
		{OK: true, Data: nil},
		{Err: "غير متاح", Detail: "Invalid class"},
		{Err: "غير متاح", Detail: "Access is denied"},
		{Err: "غير متاح", Detail: "something else entirely"},
	}
	for _, c := range cases {
		got := batteryReason(c)
		if !allowed[got] {
			t.Fatalf("سبب غير ثابت: %q", got)
		}
	}
	if got := batteryReason(Probe{Err: "x", Detail: "Invalid class"}); got != "تعريف البطارية رفض الاستعلام" {
		t.Fatalf("خطأ التعريف اتقرا غلط: %q", got)
	}
	// الفشل لازم يظهر في تفاصيل الفحص بسبب مفهوم، مش بكلمة «خطأ» بس.
	m, _ := os.ReadFile("main.go")
	if !strings.Contains(string(m), "batteryReason(p.Pr)") {
		t.Fatal("سبب البطارية مش داخل في تفاصيل الفحص")
	}
}

func TestVersionMismatchIsVisible(t *testing.T) {
	c, err := os.ReadFile("channel.go")
	if err != nil {
		t.Fatal(err)
	}
	cs := string(c)
	if !strings.Contains(cs, "func noteChanReject(") || !strings.Contains(cs, "chanRejectGet()") {
		t.Fatal("رفض الأمر مش متسجل، فممكن يترفض في صمت تاني")
	}
	if !strings.Contains(cs, `"reject":`) || !strings.Contains(cs, `chanRejectGet()`) {
		t.Fatal("الرفض مش خارج في حالة القناة اللي اللوحة بتقراها")
	}
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "chanRejectLine") {
		t.Fatal("اللوحة مش بتعرض سبب رفض الأمر")
	}
	// الرسالة لازم تقول النسختين، عشان تبقى مفهومة من غير سؤال.
	if !strings.Contains(cs, "الأمر جاي من نسخة ") {
		t.Fatal("رسالة رفض النسخة مش صريحة")
	}
}

func TestRejectSentenceNamesBothVersions(t *testing.T) {
	chanRejectMu.Lock()
	chanLastReject = nil
	chanRejectMu.Unlock()
	noteChanReject(&command{Cmd: "ping", Ver: "1.3.55"}, errVerMismatch())
	rj := chanRejectGet()
	if rj == nil {
		t.Fatal("مفيش رفض متسجل")
	}
	why, _ := rj["why"].(string)
	if !strings.Contains(why, "1.3.55") || !strings.Contains(why, version) {
		t.Fatalf("الرسالة مش بتقول النسختين: %q", why)
	}
	if rj["runs"] != version {
		t.Fatalf("نسخة البرنامج الشغال مش في الرفض: %v", rj["runs"])
	}
}

func errVerMismatch() error {
	return errors.New("الأمر متوقع لنسخة أخرى من البرنامج")
}

func TestNumReadsNativeNumbers(t *testing.T) {
	if got := num(map[string]any{"x": int64(7)}, "x"); got != 7 {
		t.Fatalf("num مش بيقرا int64: %v", got)
	}
	if got := num(map[string]any{"x": float64(3.5)}, "x"); got != 3.5 {
		t.Fatalf("num كسر float64: %v", got)
	}
	_ = time.Second
}
