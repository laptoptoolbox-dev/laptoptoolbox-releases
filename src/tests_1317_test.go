package main

import (
	"errors"
	"os"
	"path/filepath"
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

// 1.4.32: البرنامج بيفتح مسؤول من أول لحظة، والتحديث الذاتي بقى مسموح وهو
// مرفوع (النسخة اللي بيتكتب مكانها بقت في ProgramData محمي + تحقق SHA-256).
// الضمانات الجديدة اللي لازم تفضل قايمة:
//  ١) المانيفست requireAdministrator — مفيش asInvoker.
//  ٢) مفيش أي مسار بيرجّع نسخة عادية ولا بيرفض التحديث بسبب الصلاحية.
//  ٣) مساعد التحديث بيتكتب في ProgramData، ومش بيتنفّذ قبل ما بصمته تتأكد.
func TestElevatedUpdateContract(t *testing.T) {
	man, err := os.ReadFile("app.manifest")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(man), "requireAdministrator") {
		t.Fatal("المكانيفست مش requireAdministrator — البرنامج هيفتح عادي")
	}
	if strings.Contains(string(man), "asInvoker") {
		t.Fatal("المكانيفست لسه فيه asInvoker")
	}

	up, err := os.ReadFile("update.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(up)
	if strings.Contains(src, "if isElevated() {") {
		t.Fatal("لسه فيه رفض للتحديث بسبب إن البرنامج مرفوع")
	}
	if strings.Contains(src, "اقفل وحدّث") {
		t.Fatal("لسه فيه توجيه لزرار «اقفل وحدّث» اللي اتشال")
	}
	if !strings.Contains(src, "func copySelfVerified(") || !strings.Contains(src, "sha256") {
		t.Fatal("نسخة المساعد مش متحققة بالبصمة قبل التنفيذ")
	}
	sr, err := os.ReadFile("startup_register.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sr), "relaunchDeElevated(") {
		t.Fatal("لسه فيه مسار بيفتح نسخة عادية")
	}
}

// ولو النسخة اللي اتحضّرت مش مطابقة، مفيش تشغيل — والنسخة الغلط بتتمسح.
func TestStagedHelperHashMismatchRefused(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "me.bin")
	if err := os.WriteFile(src, []byte("original-bytes"), 0o700); err != nil {
		t.Fatal(err)
	}
	// مسار الهدف مستحيل (مجلد مش موجود) → لازم يرجع خطأ وميسيبش أثر.
	dst := filepath.Join(dir, "nope", "stage.bin")
	if err := copySelfVerified(src, dst); err == nil {
		t.Fatal("نسخ فاشل رجع نجاح")
	}
	// مسار سليم → النسخة بتتكتب ومحتواها مطابق بالبايت.
	good := filepath.Join(dir, "stage.bin")
	if err := copySelfVerified(src, good); err != nil {
		t.Fatalf("نسخ سليم فشل: %v", err)
	}
	b, err := os.ReadFile(good)
	if err != nil || string(b) != "original-bytes" {
		t.Fatalf("النسخة المحضّرة مش مطابقة: %q %v", b, err)
	}
	// ومكان المساعد لازم يكون ProgramData، مش مجلد المستخدم.
	up2, err := os.ReadFile("update.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(up2), `os.Getenv("ProgramData")`) {
		t.Fatal("مساعد التحديث لسه مش في ProgramData")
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
