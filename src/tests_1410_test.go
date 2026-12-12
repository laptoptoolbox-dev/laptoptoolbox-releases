package main

// 1.4.10: اسم الملف التنفيذي مش شرط للتحديث الذاتي.
// المتصفح بينزّل الملف باسم «LaptopToolbox (1).exe» أو «Unconfirmed 356503.exe»،
// وكان الاسم بيرفض التحديث من غير سبب حقيقي: الاستبدال بيمشي على مسار الملف
// نفسه، والأمان جاي من توقيع المانيفست والبصمة. الاختبارات دي بتقفل الباب
// على رجوع الشرط.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ١) أي اسم ملف مقبول، طول ما هو مش جوه مجلد التحديث.
func TestUpdateAcceptsAnyExeName(t *testing.T) {
	names := []string{
		"LaptopToolbox.exe",
		"LaptopToolbox (1).exe",
		"Unconfirmed 356503.exe",
		"أدوات اللابتوب.exe",
	}
	for _, n := range names {
		p := filepath.Join(t.TempDir(), n)
		if err := checkCurExe(p); err != nil {
			t.Fatalf("الاسم %q اترفض وده غلط: %v", n, err)
		}
	}
}

// ٢) مجلد التحديث نفسه لسه مرفوض، والمسار الفاضي مرفوض.
func TestUpdateStillRejectsUpdateDirAndEmpty(t *testing.T) {
	p := filepath.Join(updateDir(), "LaptopToolbox.exe")
	if err := checkCurExe(p); err == nil {
		t.Fatal("مسار جوه مجلد التحديث لازم يترفض")
	}
	if err := checkCurExe("  "); err == nil {
		t.Fatal("مسار فاضي لازم يترفض")
	}
}

// ٣) شريط التحذير مبقاش بيتكلم عن الاسم، ولسه بيتكلم عن المجلد المؤقت.
func TestPathWarningNoNameBranch(t *testing.T) {
	b, err := os.ReadFile("update.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "والاسم ده مش اسم البرنامج") {
		t.Fatal("لسه فيه تحذير عن اسم الملف — اتشال في 1.4.10")
	}
	if !strings.Contains(s, "مجلد مؤقت") {
		t.Fatal("تحذير المجلد المؤقت اتشال بالغلط")
	}
}
