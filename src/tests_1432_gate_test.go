package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 2) اختلاف بصمة مساعد التحديث — اختبار حقيقي على ملفين مختلفين، مش على فشل نسخ.
func TestStagedHelperRejectsDifferentHash(t *testing.T) {
	dir := t.TempDir()
	cur := filepath.Join(dir, "current.exe")
	staged := filepath.Join(dir, "staged.exe")
	if err := os.WriteFile(cur, []byte("النسخة الشغالة"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("نسخة تانية خالص"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := stagedHelperOK(staged, cur); err == nil {
		t.Fatal("مساعد ببصمة مختلفة عدّى من غير ما يترفض")
	}
	if _, err := os.Stat(staged); err == nil {
		t.Fatal("المساعد المرفوض اتساب على القرص")
	}
	if err := os.WriteFile(staged, []byte("النسخة الشغالة"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := stagedHelperOK(staged, cur); err != nil {
		t.Fatalf("نسخة مطابقة اترفضت: %v", err)
	}
}

// 3) مفيش أي مسار بيفتح نسخة مرفوعة تانية.
func TestNoRouteSpawnsSecondCopy(t *testing.T) {
	for _, f := range []string{"startup_register.go", "clean.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "elevateSelf()") {
			t.Fatalf("%s لسه بيفتح نسخة مرفوعة تانية", f)
		}
	}
}

// 4) حذف قيمة Run القديمة لازم يتقرا تاني — مفيش «حذف مفترض».
func TestRunKeyDeletionIsVerified(t *testing.T) {
	b, err := os.ReadFile("startup_register.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, "runDeleteAndVerify()") {
		t.Fatal("taskWrite مش بيتحقق من حذف قيمة Run")
	}
	i := strings.Index(src, "func runDeleteAndVerify()")
	if i < 0 {
		t.Fatal("مفيش دالة تحقق من حذف قيمة Run")
	}
	tail := src[i:]
	if !strings.Contains(tail[:600], "regReadRun()") {
		t.Fatal("الحذف مش بيتقرا تاني بعد التنفيذ")
	}
}
