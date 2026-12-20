package main

// 1.4.10/1.4.11: التحديث الذاتي.
// 1.4.10: اسم الملف التنفيذي مش شرط (المتصفح بينزّل «LaptopToolbox (1).exe»).
// 1.4.11: لكن المسار الحالي لازم يكون الملف الشغال نفسه — من غير الشرط ده
// خطة تحديث موقّعة كانت بتستبدل أي ملف عادي متسمّى في الخطة.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// funcBody: بيرجّع نص دالة من الملف المصدر (من سطر التعريف لحد القوس اللي بيقفلها).
func funcBody(t *testing.T, src, name string) string {
	t.Helper()
	i := strings.Index(src, "func "+name+"(")
	if i < 0 {
		t.Fatalf("الدالة %s مش موجودة", name)
	}
	rest := src[i:]
	j := strings.Index(rest, "\n}\n")
	if j < 0 {
		t.Fatalf("مش قادر أحدد آخر الدالة %s", name)
	}
	return rest[:j]
}

// ١) المسار الحالي لازم يكون الملف الشغال نفسه: أي مسار تاني يترفض.
func TestUpdateRejectsNonRunningPath(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{
		filepath.Join(dir, "victim-notes.txt"),
		filepath.Join(dir, "LaptopToolbox.exe"),
		"  ",
	} {
		if err := checkCurExe(p); err == nil {
			t.Fatalf("مسار مش الملف الشغال اترفض المفروض: %q اتقبل", p)
		}
	}
}

// ٢) الملف الشغال نفسه مقبول.
func TestUpdateAcceptsRunningExe(t *testing.T) {
	ex, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkCurExe(ex); err != nil {
		t.Fatalf("الملف الشغال نفسه اترفض: %v", err)
	}
}

// ٣) مفيش شرط على الاسم جوه checkCurExe، وفيه تحقق من الملف الشغال.
func TestCheckCurExeHasNoNameGate(t *testing.T) {
	b, err := os.ReadFile("update.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	body := funcBody(t, src, "checkCurExe")
	if strings.Contains(body, `"LaptopToolbox.exe"`) || strings.Contains(body, `"LaptopToolbox"`) {
		t.Fatal("لسه فيه شرط على اسم الملف جوه checkCurExe — الاسم مش شرط من 1.4.10")
	}
	if !strings.Contains(body, "exePathOf()") {
		t.Fatal("checkCurExe مش بيتحقق إن المسار هو الملف الشغال — ثغرة استبدال ملف عادي")
	}
	// والقراءة نفسها لازم تكون من os.Executable في الإنتاج.
	if !strings.Contains(src, "var exePathOf = os.Executable") {
		t.Fatal("exePathOf مش مربوط بـ os.Executable")
	}
}

// ٤) رسالة التحذير نفسها: بتتكلم عن المجلد المؤقت، ومش بتتكلم عن الاسم.
func TestPathWarningMessage(t *testing.T) {
	b, err := os.ReadFile("update.go")
	if err != nil {
		t.Fatal(err)
	}
	body := funcBody(t, string(b), "pathWarning")
	if !strings.Contains(body, "مجلد مؤقت") {
		t.Fatal("رسالة التحذير مبقتش تقول إن البرنامج شغال من مجلد مؤقت")
	}
	if strings.Contains(body, "مش اسم البرنامج") {
		t.Fatal("رسالة التحذير لسه بتتكلم عن اسم الملف — اتشال في 1.4.10")
	}
}
