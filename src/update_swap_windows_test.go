//go:build windows

package main

// اختبارات استبدال الملف على ويندوز الحقيقي: نفس الدالة اللي المساعد بيستخدمها.
// في CI على windows-latest بتتشغيل مع LTB_E2E=1 فبتنزّل النسخة المنشورة فعليًا
// وتتحقق من بصمتها وتحطها مكان نسخة قديمة — نفس مسار التحديث الذاتي.

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

func TestSwapExeReplacesAndRollsBack(t *testing.T) {
	dir := t.TempDir()
	cur := filepath.Join(dir, "LaptopToolbox.exe")
	newExe := filepath.Join(dir, "LaptopToolbox-1.3.3.exe")
	if err := os.WriteFile(cur, []byte("OLD-BUILD"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newExe, []byte("NEW-BUILD"), 0o700); err != nil {
		t.Fatal(err)
	}
	rollback, err := swapExe(newExe, cur)
	if err != nil {
		t.Fatalf("swapExe: %v", err)
	}
	got, err := os.ReadFile(cur)
	if err != nil {
		t.Fatalf("الملف الحالي مش موجود بعد الاستبدال: %v", err)
	}
	if string(got) != "NEW-BUILD" {
		t.Fatalf("المحتوى بعد الاستبدال غلط: %q", string(got))
	}
	if _, err := os.Stat(cur + ".old"); err != nil {
		t.Fatalf("النسخة القديمة لازم تتحفظ: %v", err)
	}
	if _, err := os.Stat(newExe); !os.IsNotExist(err) {
		t.Fatalf("الملف الجديد المفروض اتحرك مكان القديم")
	}
	if err := rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	back, err := os.ReadFile(cur)
	if err != nil {
		t.Fatalf("بعد الرجوع: %v", err)
	}
	if string(back) != "OLD-BUILD" {
		t.Fatalf("الرجوع رجّع محتوى غلط: %q", string(back))
	}
}

func TestSwapExeMissingNewFileKeepsOld(t *testing.T) {
	dir := t.TempDir()
	cur := filepath.Join(dir, "LaptopToolbox.exe")
	if err := os.WriteFile(cur, []byte("OLD"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := swapExe(filepath.Join(dir, "nope.exe"), cur); err == nil {
		t.Fatal("ملف جديد مش موجود لازم يفشل")
	}
	back, err := os.ReadFile(cur)
	if err != nil || string(back) != "OLD" {
		t.Fatalf("النسخة القديمة لازم تفضل مكانها: %q %v", string(back), err)
	}
}

// TestUpdateEndToEndOnWindows: نزول المانيفست المنشور + تنزيل الملف + التحقق من
// البصمة + الاستبدال الفعلي. بيتشغّل لما LTB_E2E=1 (في CI على ويندوز).
func TestUpdateEndToEndOnWindows(t *testing.T) {
	// اختبار شبكة اختياري: بيتشغّل بـ LTB_E2E=1 فقط، عشان مايبطّأش CI
	// ومايتعارضش مع اختبارات PowerShell اللي بتشتغل في نفس اللحظة.
	if os.Getenv("LTB_E2E") != "1" {
		t.Skip("بيتشغّل بـ LTB_E2E=1")
	}
	withDataDir(t)
	// package_test.go بيستبدل updatePubKey بمفتاح عشوائي في الاختبارات،
	// فلازم نرجّع المفتاح المشحون من المصدر قبل أي تحقق.
	src, err := os.ReadFile("update.go")
	if err != nil {
		t.Fatalf("قراءة update.go: %v", err)
	}
	mm := regexp.MustCompile(`var updatePubKey = "([^"]+)"`).FindSubmatch(src)
	if mm == nil {
		t.Fatal("مفيش مفتاح عام في المصدر")
	}
	oldKey := updatePubKey
	t.Cleanup(func() { updatePubKey = oldKey })
	updatePubKey = string(mm[1])
	if len(updatePubKey) != 44 {
		t.Fatalf("المفتاح العام المشحون غير متوقع: %q", updatePubKey)
	}
	const live = "https://raw.githubusercontent.com/laptoptoolbox-dev/laptoptoolbox-releases/main/manifest.json"
	m, err := fetchManifest(live)
	if err != nil {
		t.Fatalf("fetchManifest: %v", err)
	}
	if err := verifyManifest(m, time.Now(), "1.3.1"); err != nil {
		t.Fatalf("verifyManifest(1.3.1): %v", err)
	}
	dir := t.TempDir()
	dst := filepath.Join(dir, "downloaded.exe")
	if err := downloadUpdate(m, dst); err != nil {
		t.Fatalf("downloadUpdate: %v", err)
	}
	sum, err := fileSHA256(dst)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if sum != m.SHA256 {
		t.Fatalf("البصمة بعد التنزيل مختلفة: %s != %s", sum, m.SHA256)
	}
	// نحط الملف المنزّل مكان نسخة قديمة وهمية — نفس دالة المساعد.
	cur := filepath.Join(dir, "LaptopToolbox.exe")
	if err := os.WriteFile(cur, []byte("OLD-BUILD"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := swapExe(dst, cur); err != nil {
		t.Fatalf("swapExe على الملف المنزّل: %v", err)
	}
	after, err := fileSHA256(cur)
	if err != nil {
		t.Fatalf("hash بعد الاستبدال: %v", err)
	}
	if after != m.SHA256 {
		t.Fatalf("الملف بعد الاستبدال مش هو المنزّل: %s", after)
	}
	st, err := os.Stat(cur)
	if err != nil || st.Size() != m.Size {
		t.Fatalf("الحجم بعد الاستبدال غلط: %v %v", st, err)
	}
	t.Logf("E2E OK version=%s size=%d", m.Version, m.Size)
}
