package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mkTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func withFreeSpace(t *testing.T, free int64, ok bool) {
	t.Helper()
	old := freeBytesFn
	freeBytesFn = func(string) (int64, int64, bool) { return free, 0, ok }
	t.Cleanup(func() { freeBytesFn = old })
}

// المعاينة بتعدّ الملفات والأحجام ومفيش كتابة.
func TestPlanBackupCountsWithoutWriting(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	dst := filepath.Join(base, "backup")
	mkTree(t, src, map[string]string{"a.txt": "hello", "sub/b.txt": strings.Repeat("x", 100)})
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	withFreeSpace(t, 10<<30, true)

	p := planBackup([]string{src}, dst, time.Date(2026, 12, 8, 21, 0, 0, 0, time.UTC))
	if p.Blocked != "" {
		t.Fatalf("المعاينة منعت وهي المفروض تنفع: %s", p.Blocked)
	}
	if p.Files != 2 || p.Bytes != 105 {
		t.Fatalf("العدد أو الحجم غلط: files=%d bytes=%d", p.Files, p.Bytes)
	}
	if !strings.Contains(p.DstDir, "LaptopToolbox-backup-2026-12-08-2100") {
		t.Fatalf("اسم مجلد النسخة مش فيه الوقت: %s", p.DstDir)
	}
	// مفيش أي كتابة في المعاينة
	if entries, _ := os.ReadDir(dst); len(entries) != 0 {
		t.Fatalf("المعاينة كتبت حاجة في الوجهة: %v", entries)
	}
}

// النسخة بتنسخ وبصمة كل ملف بتتحقق من القرص تاني.
func TestRunBackupCopiesAndVerifies(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Pictures")
	dst := filepath.Join(base, "usb")
	mkTree(t, src, map[string]string{
		"one.jpg":        "abc",
		"2026/two.jpg":   strings.Repeat("y", 5000),
		"2026/deep/3.md": "",
	})
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	withFreeSpace(t, 10<<30, true)
	now := time.Date(2026, 12, 8, 21, 0, 0, 0, time.UTC)
	p := planBackup([]string{src}, dst, now)
	rep := runBackup(p, now)
	if !rep.OK || !rep.Verified {
		t.Fatalf("النسخة مش متحققة: %+v", rep)
	}
	if rep.Files != 3 || rep.Bytes != 5003 {
		t.Fatalf("العدد أو الحجم غلط: files=%d bytes=%d", rep.Files, rep.Bytes)
	}
	// المحتوى نفسه في مكانه الجديد
	got, err := os.ReadFile(filepath.Join(rep.DstDir, "Pictures", "2026", "two.jpg"))
	if err != nil || len(got) != 5000 {
		t.Fatalf("ملف مش منسوخ صح: %v len=%d", err, len(got))
	}
	// ملف البصمات فيه كل ملف ببصمته
	b, err := os.ReadFile(rep.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	var mf manifestFile
	if err := json.Unmarshal(b, &mf); err != nil {
		t.Fatal(err)
	}
	if mf.Files != 3 || len(mf.Entries) != 3 {
		t.Fatalf("ملف البصمات ناقص: %+v", mf)
	}
	for _, e := range mf.Entries {
		if len(e.SHA256) != 64 {
			t.Fatalf("بصمة مش سليمة للملف %s: %q", e.Path, e.SHA256)
		}
	}
}

// ممنوع النسخة جوه المكان اللي بناخد منه.
func TestPlanBackupRefusesDestinationInsideSource(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	mkTree(t, src, map[string]string{"a.txt": "x"})
	dst := filepath.Join(src, "backup")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	p := planBackup([]string{src}, dst, time.Now())
	if p.Blocked == "" {
		t.Fatal("المعاينة قبلت نسخة جوه مجلد المصدر")
	}
	rep := runBackup(p, time.Now())
	if rep.OK {
		t.Fatal("التنفيذ مشي رغم إن المعاينة منعت")
	}
}

// المساحة مش كافية: توقف قبل أي كتابة.
func TestPlanBackupRefusesWhenSpaceIsShort(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Videos")
	dst := filepath.Join(base, "usb")
	mkTree(t, src, map[string]string{"big.bin": strings.Repeat("z", 1000)})
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	withFreeSpace(t, 500, true) // أقل من 1000 + الهامش
	p := planBackup([]string{src}, dst, time.Now())
	if p.Blocked == "" || !strings.Contains(p.Blocked, "المساحة") {
		t.Fatalf("لازم يمنع بسبب المساحة: %q", p.Blocked)
	}
	if entries, _ := os.ReadDir(dst); len(entries) != 0 {
		t.Fatal("كتب في الوجهة رغم إن المساحة مش كافية")
	}
}

// ملف مش مقروء: بيتساب باسمه والنسخة بتتعلّم «مش متحققة» مش «تمت».
func TestRunBackupUnreadableFileMarksNotVerified(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("الجذر بيقرا كل حاجة")
	}
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	dst := filepath.Join(base, "usb")
	mkTree(t, src, map[string]string{"ok.txt": "fine", "secret.txt": "no"})
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(src, "secret.txt")
	if err := os.Chmod(bad, 0o000); err != nil {
		t.Skip("مش قادر أمنع القراءة على النظام ده")
	}
	t.Cleanup(func() { os.Chmod(bad, 0o644) })
	// ويندوز: chmod بيغيّر خاصية القراءة فقط ومش بيمنع المالك من القراءة،
	// فبنشوف فعلاً الملف مقفول ولا لأ قبل ما نطالب بالنتيجة.
	if f, err := os.Open(bad); err == nil {
		f.Close()
		t.Skip("النظام ده مش بيمنع القراءة بـchmod (ويندوز): مفيش ملف مش مقروء أصلًا")
	}
	withFreeSpace(t, 10<<30, true)
	now := time.Now()
	p := planBackup([]string{src}, dst, now)
	rep := runBackup(p, now)
	if rep.OK || rep.Verified {
		t.Fatalf("قال إن النسخة متحققة وفيها ملف مش مقروء: %+v", rep)
	}
	if len(rep.Failed) == 0 {
		t.Fatal("مفيش أي فشل مسجل")
	}
	if !strings.Contains(strings.Join(rep.Failed, " "), "secret.txt") {
		t.Fatalf("الملف المش مقروء مش مذكور بالاسم: %v", rep.Failed)
	}
}

// الاختصارات بتتساب ومش بتتنسخ كأنها ملفات.
func TestRunBackupSkipsSymlinks(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Desktop")
	dst := filepath.Join(base, "usb")
	mkTree(t, src, map[string]string{"real.txt": "data"})
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(src, "shortcut.txt")
	if err := os.Symlink(filepath.Join(src, "real.txt"), link); err != nil {
		t.Skip("النظام مش بيسمح بالاختصارات هنا")
	}
	withFreeSpace(t, 10<<30, true)
	now := time.Now()
	p := planBackup([]string{src}, dst, now)
	rep := runBackup(p, now)
	if rep.Files != 1 {
		t.Fatalf("الاختصار اتنسخ كملف: files=%d", rep.Files)
	}
	if !strings.Contains(strings.Join(rep.Skipped, " "), "shortcut.txt") {
		t.Fatalf("الاختصار مش مذكور في المسيَّب: %v", rep.Skipped)
	}
}
