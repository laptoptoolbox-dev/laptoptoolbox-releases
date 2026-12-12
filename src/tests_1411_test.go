package main

// 1.4.11 (بعد رسوب البوابة): المساعد بيشتغل من نسخته هو جوه مجلد التحديث،
// فمقارنة المسار بـ os.Executable جوه المساعد غلط دايمًا وكانت بتقفل التحديث
// الذاتي على كل جهاز. الاختبارات دي بتثبت إن الفحصين منفصلين:
//   - البرنامج نفسه (اللوحة): المسار لازم يكون os.Executable.
//   - المساعد: المسار في الخطة لازم يكون نفس مسار البرنامج اللي شغّله.

import (
	"os"
	"strings"
	"testing"
)

// ١) جوه المساعد: مسار الخطة = مسار البرنامج اللي اشتغل بيه المساعد → مقبول،
// حتى لو المساعد نفسه ملف تاني خالص.
func TestHelperAcceptsPlanPathNotItsOwnExe(t *testing.T) {
	dir := t.TempDir()
	program := dir + "/LaptopToolbox.exe"
	helper := dir + "/updater.exe"

	old := stageFallbackExe
	stageFallbackExe = program
	t.Cleanup(func() { stageFallbackExe = old })

	// المساعد نفسه حاجة تانية تمامًا.
	oldExe := exePathOf
	exePathOf = func() (string, error) { return helper, nil }
	t.Cleanup(func() { exePathOf = oldExe })

	if err := checkPlanExe(program); err != nil {
		t.Fatalf("مسار البرنامج الصح اترفض جوه المساعد: %v", err)
	}
	// ولو الخطة بتشاور على ملف تاني، يترفض.
	if err := checkPlanExe(dir + "/victim-notes.txt"); err == nil {
		t.Fatal("مسار مختلف عن اللي شغّل المساعد لازم يترفض")
	}
}

// ٢) جوه اللوحة: لازم os.Executable بالظبط.
func TestPanelRequiresOwnExe(t *testing.T) {
	dir := t.TempDir()
	oldExe := exePathOf
	exePathOf = func() (string, error) { return dir + "/LaptopToolbox.exe", nil }
	t.Cleanup(func() { exePathOf = oldExe })

	if err := checkCurExe(dir + "/LaptopToolbox.exe"); err != nil {
		t.Fatalf("الملف الشغال نفسه اترفض: %v", err)
	}
	if err := checkCurExe(dir + "/victim-notes.txt"); err == nil {
		t.Fatal("مسار مش الملف الشغال لازم يترفض جوه اللوحة")
	}
}

// ٣) القناة المفتوحة بتمنع الخروج بالخمول، وبتقفل البرنامج لما تتقفل.
func TestChannelKeepsProcessAlive(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, "idle := now.Sub(time.Unix(0, lastPing.Load()))")
	if i < 0 {
		t.Fatal("مراقب الخمول مش موجود")
	}
	chunk := s[i:]
	if j := strings.Index(chunk, "rStop(\"app-exit\")"); j > 0 {
		chunk = chunk[:j]
	}
	if !strings.Contains(chunk, "channelEnabled()") {
		t.Fatal("مراقب الخمول مش بيسأل عن القناة — العملية هتموت والقناة معاها")
	}

	c, err := os.ReadFile("channel.go")
	if err != nil {
		t.Fatal(err)
	}
	cs := string(c)
	k := strings.Index(cs, `setChannelOn(false)`)
	if k < 0 {
		t.Fatal("مسار إغلاق القناة مش موجود")
	}
	tail := cs[k:]
	if !strings.Contains(tail[:2000], "channel-closed") {
		t.Fatal("إغلاق القناة مش بيقفل البرنامج — «بيقفل لما تقفلها» ادعاء مش متحقق")
	}
}
