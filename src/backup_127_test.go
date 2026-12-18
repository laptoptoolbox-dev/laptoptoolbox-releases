package main

// 1.4.27: الوعد المكتوب في كارت الموافقة «النسخ بيكتب ملفات في مجلد جديد،
// ومابيمسحش ومابيغيّرش أي ملف موجود» لازم يبقى محمي بتست:
//   - ملف بنفس الاسم في مكان النسخة مايتكتبش فوقه.
//   - مجلد نسخة قديم مايتعادش استخدامه (نسختين في نفس الدقيقة).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ملف بنفس الاسم في الوجهة: ممنوع يتكتب فوقه، والمحتوى القديم يفضل زي ما هو.
func TestCopyWithHashNeverOverwrites(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "src.txt")
	dst := filepath.Join(base, "dst.txt")
	writeFile(t, src, "الجديد")
	writeFile(t, dst, "القديم")

	sum, n, err := copyWithHash(src, dst)
	if err == nil {
		t.Fatalf("النسخ فوق ملف موجود عدّى من غير رفض (بصمة %q، %d بايت)", sum, n)
	}
	if !strings.Contains(err.Error(), "مش بنكتب فوقه") {
		t.Fatalf("سبب الرفض مش واضح: %q", err.Error())
	}
	if got := readFile(t, dst); got != "القديم" {
		t.Fatalf("الملف القديم اتغيّر: %q", got)
	}
	if got := readFile(t, src); got != "الجديد" {
		t.Fatalf("الملف الأصلي اتغيّر: %q", got)
	}
}

// مجلد نسخة قديم بنفس اسم الدقيقة: النسخة الجديدة تروح مجلد تاني، والقديم مايتلمسش.
func TestRunBackupUsesFreshFolderNeverReuses(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	dst := filepath.Join(base, "Backups")
	writeFile(t, filepath.Join(src, "a.txt"), "نسختي")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()

	// أول نسخة
	plan := planBackup([]string{src}, dst, now)
	if plan.Blocked != "" {
		t.Fatalf("الخطة اتمنعت: %s", plan.Blocked)
	}
	first := runBackup(plan, now)
	if !first.Verified {
		t.Fatalf("النسخة الأولى مش متحققة: %+v", first)
	}
	firstFile := filepath.Join(first.DstDir, "Documents", "a.txt")
	if got := readFile(t, firstFile); got != "نسختي" {
		t.Fatalf("النسخة الأولى غلط: %q", got)
	}

	// النسخة التانية في نفس اللحظة (نفس اسم الدقيقة)
	plan2 := planBackup([]string{src}, dst, now)
	if plan2.DstDir == first.DstDir {
		t.Fatalf("المعاينة اختارت نفس مجلد النسخة القديم: %q", plan2.DstDir)
	}
	second := runBackup(plan2, now)
	if !second.Verified {
		t.Fatalf("النسخة التانية مش متحققة: %+v", second)
	}
	if second.DstDir == first.DstDir {
		t.Fatalf("النسخة التانية كتبت في نفس المجلد: %q", second.DstDir)
	}
	// ملف النسخة الأولى مااتغيّرش، وملف البصمات بتاعها موجود زي ما هو.
	if got := readFile(t, firstFile); got != "نسختي" {
		t.Fatalf("ملف النسخة الأولى اتغيّر بعد النسخة التانية: %q", got)
	}
	if _, err := os.Stat(filepath.Join(first.DstDir, "manifest.json")); err != nil {
		t.Fatalf("ملف بصمات النسخة الأولى ضاع: %v", err)
	}
	if _, err := os.Stat(filepath.Join(second.DstDir, "manifest.json")); err != nil {
		t.Fatalf("ملف بصمات النسخة التانية مش موجود: %v", err)
	}
}

// مجلد فيه ملفات بنفس الأسماء: البرنامج بيفتح مجلد نسخة جديد، والملف القديم
// مايتغيّرش. يعني القرار إما مجلد جديد أو رفض — مش كتابة فوق ملف موجود.
func TestRunBackupRefusesCollidingFileAndKeepsOld(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	dst := filepath.Join(base, "Backups")
	writeFile(t, filepath.Join(src, "a.txt"), "الجديد")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	plan := planBackup([]string{src}, dst, now)
	// نحضّر نفس مجلد الهدف اللي الخطة هتستخدمه، ونحط فيه ملف بنفس الاسم.
	if err := os.MkdirAll(filepath.Join(plan.DstDir, "Documents"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(plan.DstDir, "Documents", "a.txt")
	writeFile(t, old, "القديم")

	rep := runBackup(plan, now)
	if rep.DstDir == plan.DstDir {
		t.Fatalf("النسخة كتبت في نفس المجلد القديم: %q", rep.DstDir)
	}
	if got := readFile(t, old); got != "القديم" {
		t.Fatalf("الملف القديم اتغيّر: %q", got)
	}
	if !rep.Verified {
		t.Fatalf("النسخة الجديدة مش متحققة: %+v", rep)
	}
	if got := readFile(t, filepath.Join(rep.DstDir, "Documents", "a.txt")); got != "الجديد" {
		t.Fatalf("الملف الجديد مش في مكانه: %q", got)
	}
}

// المعاينة بتختار اسمًا فاضي، ومابتخلطش بين مجلدين.
func TestFreeBackupDirNameSkipsExisting(t *testing.T) {
	base := filepath.Join(t.TempDir(), "LaptopToolbox-backup-2026-12-14-0200")
	if got := freeBackupDirName(base); got != base {
		t.Fatalf("اسم فاضي اترفض: %q", got)
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	got := freeBackupDirName(base)
	if got == base {
		t.Fatalf("اختار اسم مجلد موجود: %q", got)
	}
	if !strings.HasPrefix(got, base+"-") {
		t.Fatalf("الاسم الجديد مش واضح: %q", got)
	}
}

// ملف بصمات قديم في مكان النسخة: ممنوع يتكتب فوقه، والنسخة ماتتعلّمش «متحققة».
// (البوابة كسرت الحماية دي والسويت فضلت خضراء — ده التست اللي كان ناقص.)
func TestRunBackupManifestNeverOverwritten(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	dst := filepath.Join(base, "Backups")
	writeFile(t, filepath.Join(src, "a.txt"), "الجديد")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(dst, "LaptopToolbox-backup-2026-12-14-0200")
	writeFile(t, filepath.Join(dir, "manifest.json"), "بصمات قديمة")

	old := newBackupDirFn
	newBackupDirFn = func(string) (string, error) { return dir, nil }
	defer func() { newBackupDirFn = old }()

	plan := planBackup([]string{src}, dst, time.Now())
	rep := runBackup(plan, time.Now())
	if rep.Verified || rep.OK {
		t.Fatalf("نسخة اتعلّمت متحققة وملف بصمات قديم في مكانها: %+v", rep)
	}
	if got := readFile(t, filepath.Join(dir, "manifest.json")); got != "بصمات قديمة" {
		t.Fatalf("ملف البصمات القديم اتغيّر: %q", got)
	}
	if rep.Manifest != "" {
		t.Fatalf("التقرير ادّعى إن ملف بصمات اتكتب: %q", rep.Manifest)
	}
}

// وكتابة ملف جديد بنفس الاسم بترفض من غير ما تلمس المحتوى القديم.
func TestWriteFileExclRefusesExisting(t *testing.T) {
	p := filepath.Join(t.TempDir(), "manifest.json")
	if err := writeFileExcl(p, []byte("الأول"), 0o644); err != nil {
		t.Fatalf("الكتابة الأولى فشلت: %v", err)
	}
	if err := writeFileExcl(p, []byte("التاني"), 0o644); err == nil {
		t.Fatal("الكتابة التانية عدّت من غير رفض")
	}
	if got := readFile(t, p); got != "الأول" {
		t.Fatalf("المحتوى القديم اتغيّر: %q", got)
	}
}
