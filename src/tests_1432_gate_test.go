package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 1) المانيفست المدمج — من الـsyso نفسه، مش من الملف النصي.
// البوابة رفضت 1.4.32 الأولى بسبب ده بالظبط: app.manifest اتغيّر والـsyso فضل
// asInvoker، فكل البرنامج فتح عادي وكل المسارات الإدارية اتعطلت.
func TestEmbeddedManifestRequiresAdministrator(t *testing.T) {
	b, err := os.ReadFile("resource_windows_amd64.syso")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if strings.Contains(src, `level="asInvoker"`) {
		t.Fatal("الـsyso المدمج لسه asInvoker — البرنامج هيفتح عادي")
	}
	if !strings.Contains(src, `level="requireAdministrator"`) {
		t.Fatal("الـsyso المدمج مش requireAdministrator")
	}
	start := strings.Index(src, "<?xml")
	end := strings.Index(src, "</assembly>")
	if start < 0 || end < 0 {
		t.Fatal("المانيفست مش موجود في الـsyso")
	}
	var asm struct {
		XMLName xml.Name
	}
	if err := xml.Unmarshal([]byte(src[start:end+len("</assembly>")]), &asm); err != nil {
		t.Fatalf("المانيفست المدمج مش XML سليم: %v", err)
	}
	for _, f := range []string{"resource_windows_386.syso", "resource_windows_arm.syso", "resource_windows_arm64.syso"} {
		bb, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(bb), `level="asInvoker"`) || !strings.Contains(string(bb), `level="requireAdministrator"`) {
			t.Fatalf("%s مش requireAdministrator", f)
		}
	}
}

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
