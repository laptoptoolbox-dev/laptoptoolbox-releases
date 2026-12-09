package main

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// 1) التسجيل مع بدء ويندوز: الكتابة لوحدها مش دليل — لازم نقرأ المفتاح بعدها.
func TestRegisterStartupVerifiesReadBack(t *testing.T) {
	okWrite := func(string) error { return nil }
	if ok, why := registerStartupAndVerify(`C:\a\LaptopToolbox.exe`, okWrite, func() (string, bool) { return "", false }); ok || why == "" {
		t.Fatal("الكتابة رجعت نجاح والقيمة مش موجودة، وبرضه اتقال إن التسجيل تم")
	}
	if ok, _ := registerStartupAndVerify(`C:\a\LaptopToolbox.exe`, okWrite, func() (string, bool) { return `"C:\a\LaptopToolbox.exe"`, true }); !ok {
		t.Fatal("القيمة موجودة ومطابقة واتقال فشل")
	}
	if ok, _ := registerStartupAndVerify(`C:\a\LaptopToolbox.exe`, okWrite, func() (string, bool) { return `C:\other\x.exe`, true }); ok {
		t.Fatal("قيمة مختلفة اتحسبت تسجيل ناجح")
	}
	if ok, why := registerStartupAndVerify(`C:\a\LaptopToolbox.exe`, func(string) error { return errors.New("blocked") }, func() (string, bool) { return "", false }); ok || why == "" {
		t.Fatal("فشل الكتابة مرّ من غير رسالة")
	}
}

// 2) الرسالة بتسمّي برنامج الحماية بالاسم وتقول يعمل استثناء لمين.
func TestStartupBlockedMsgNamesAV(t *testing.T) {
	m := startupBlockedMsg([]string{"360 Total Security"})
	if !strings.Contains(m, "360 Total Security") {
		t.Fatalf("الرسالة مش بتسمّي برنامج الحماية: %q", m)
	}
	if !strings.Contains(m, "استثناء") || !strings.Contains(m, "LaptopToolbox.exe") {
		t.Fatalf("الرسالة مش بتقول يعمل إيه: %q", m)
	}
	if strings.TrimSpace(startupBlockedMsg(nil)) == "" {
		t.Fatal("مفيش رسالة لما مفيش برنامج حماية معروف")
	}
}

// 3) ترتيب إعادة التشغيل: تحرير القفل ومسح الملف قبل فتح النسخة الجديدة.
func TestRestartOrElevateOrder(t *testing.T) {
	var seq []string
	mk := func(failSpawn, failWait bool) restartOps {
		return restartOps{
			release: func() { seq = append(seq, "release") },
			remove:  func() { seq = append(seq, "remove") },
			spawn: func() error {
				seq = append(seq, "spawn")
				if failSpawn {
					return errors.New("spawn failed")
				}
				return nil
			},
			acquire: func() { seq = append(seq, "acquire") },
			wait: func(int) error {
				seq = append(seq, "wait")
				if failWait {
					return errors.New("wait failed")
				}
				return nil
			},
		}
	}
	seq = nil
	if err := restartOrElevate(7, mk(false, false)); err != nil {
		t.Fatalf("فشل غير متوقع: %v", err)
	}
	if strings.Join(seq, ",") != "release,remove,spawn,wait" {
		t.Fatalf("الترتيب غلط: %v", seq)
	}
	seq = nil
	if err := restartOrElevate(7, mk(true, false)); err == nil {
		t.Fatal("فشل الفتح مر من غير خطأ")
	}
	if strings.Join(seq, ",") != "release,remove,spawn,acquire" {
		t.Fatalf("بعد فشل الفتح مارجّعناش القفل: %v", seq)
	}
	seq = nil
	if err := restartOrElevate(7, mk(false, true)); err == nil {
		t.Fatal("النسخة الجديدة ما ردّتش وبرضه نجح")
	}
	if !strings.Contains(strings.Join(seq, ","), "acquire") {
		t.Fatalf("بعد فشل الانتظار مارجّعناش القفل: %v", seq)
	}
}

// 4) التشخيص الكامل ليه مهلة أطول من المهلة العامة، وإلا بيرجع «فشل» بدون نتيجة.
func TestDiagHasLongerDeadline(t *testing.T) {
	if cmdDeadline(&command{Cmd: "diag"}) <= cmdExecMax {
		t.Fatalf("مهلة التشخيص %v مش أطول من العامة %v", cmdDeadline(&command{Cmd: "diag"}), cmdExecMax)
	}
	if cmdDeadline(&command{Cmd: "ping"}) != cmdExecMax {
		t.Fatal("المهلة العامة اتغيّرت لأمر عادي")
	}
	if cmdDeadline(&command{Cmd: "diag"}) < 240*time.Second {
		t.Fatal("مهلة التشخيص لسه قصيرة")
	}
}

// 5) رسالة البورت المشغول بتقول رقم العملية اللي ماسك.
func TestPortBusyMsgShowsPid(t *testing.T) {
	m := portBusyMsg(16060, 8099)
	if !strings.Contains(m, "16060") || !strings.Contains(m, "8099") {
		t.Fatalf("الرسالة مش بتقول مين ماسك البورت: %q", m)
	}
	if !strings.Contains(m, "ريستارت") && !strings.Contains(m, "تخرج بنفسها") {
		t.Fatalf("الرسالة مش بتقول يعمل إيه: %q", m)
	}
}

// 1.3.18 (قرار أمني): التحديث الذاتي مرفوض والبرنامج مرفوع، والرسالة بتوجّه
// لزرار «اقفل وحدّث».
func TestUpdateRefusedWhenElevatedWithClearMessage(t *testing.T) {
	b, err := os.ReadFile("update.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if strings.Count(src, "if isElevated() {") < 2 {
		t.Fatal("مانع التحديث وهو مرفوع مش موجود في المسارين")
	}
	if !strings.Contains(src, "اقفل وحدّث") {
		t.Fatal("رسالة الرفض مش بتوجّه لزرار «اقفل وحدّث»")
	}
}

// 1.3.18: ممنوع أي رسالة تطلب من المستخدم يفتح إدارة المهام.
func TestNoMessageSendsUserToTaskManager(t *testing.T) {
	for _, f := range []string{"startup.go", "main.go", "clean.go", "instance.go", "update.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "إدارة المهام") {
			t.Fatalf("%s لسه بيبعت المستخدم لإدارة المهام", f)
		}
	}
}
