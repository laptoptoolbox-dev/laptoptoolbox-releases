package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mk(t *testing.T, p string, age time.Duration) {
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("data1234"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-age)
	os.Chtimes(p, old, old)
}

func TestCleanSafety(t *testing.T) {
	oldTmp := os.Getenv("TMPDIR")
	defer os.Setenv("TMPDIR", oldTmp)
	base := t.TempDir()
	home := filepath.Join(base, "home")
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	tmp := filepath.Join(home, "AppData", "Local", "Temp")
	setTempAll(t, tmp)
	os.MkdirAll(tmp, 0o755)
	doc := filepath.Join(home, "Documents", "important.docx")
	mk(t, doc, 1000*time.Hour)
	outside := filepath.Join(base, "outside")
	victim := filepath.Join(outside, "victim.txt")
	mk(t, victim, 1000*time.Hour)
	mk(t, filepath.Join(tmp, "old.tmp"), 100*time.Hour)
	mk(t, filepath.Join(tmp, "new.tmp"), 1*time.Hour)
	mk(t, filepath.Join(tmp, "sub", "deep", "old2.tmp"), 100*time.Hour)
	mk(t, filepath.Join(tmp, "keep", "new3.tmp"), 1*time.Hour)
	mk(t, filepath.Join(tmp, "keep", "old4.tmp"), 100*time.Hour)
	// على ويندوز عمل symlink محتاج صلاحية؛ لو مش متاح بنسيب اختبار الرابط بس.
	linkOK := os.Symlink(outside, filepath.Join(tmp, "link")) == nil
	if !linkOK {
		t.Log("مش قادر أعمل symlink في المكان ده — اختبار الرابط هيتساب")
	}
	it, _ := findItem("usertemp")
	f, left, err := cleanDir(it.Root, it.MinAge, false)
	if err != nil {
		t.Fatal(err)
	}
	exists := func(p string) bool { _, e := os.Lstat(p); return e == nil }
	if exists(filepath.Join(tmp, "old.tmp")) || exists(filepath.Join(tmp, "sub")) || exists(filepath.Join(tmp, "keep", "old4.tmp")) {
		t.Error("old files should be gone")
	}
	// 1.4.58 (طلب المستخدم): مفيش شرط عمر — الجديد بيتمسح كمان.
	if exists(filepath.Join(tmp, "new.tmp")) || exists(filepath.Join(tmp, "keep", "new3.tmp")) {
		t.Error("الملفات الجديدة لازم تتمسح كمان — شرط العمر اتشال")
	}
	if !exists(victim) || !exists(doc) {
		t.Fatal("DATA OUTSIDE ROOT WAS TOUCHED")
	}
	if linkOK && !exists(filepath.Join(tmp, "link")) {
		t.Error("symlink must be left alone")
	}
	if f != 40 {
		t.Errorf("freed=%d want 40 (كل الملفات ماعدا الرابط والمجلدات المشغولة)", f)
	}
	t.Logf("freed=%d left=%d", f, left)
	// rejections
	for _, bad := range []string{filepath.Join(home, "Documents"), filepath.Join(home, "Documents", "x"), home, outside, "/", base, filepath.Join(home, "Downloads"), filepath.Join(home, "OneDrive", "Temp")} {
		if _, _, err := cleanDir(bad, 0, false); err == nil {
			t.Errorf("must refuse %s", bad)
		}
	}
	if !exists(doc) || !exists(victim) {
		t.Fatal("data touched by refused call")
	}
	// TEMP pointing at the home folder or Documents is refused
	setTempAll(t, filepath.Join(home, "Documents"))
	it2, _ := findItem("usertemp")
	if _, _, err := cleanDir(it2.Root, 0, false); err == nil {
		t.Error("TEMP=Documents must be refused")
	}
	setTempAll(t, home)
	it3, _ := findItem("usertemp")
	if _, _, err := cleanDir(it3.Root, 0, false); err == nil {
		t.Error("TEMP=home must be refused")
	}
	if !exists(doc) {
		t.Fatal("doc touched")
	}
	if _, ok := findItem("../../Documents"); ok {
		t.Error("unknown id accepted")
	}
}

func TestRunItemUserTemp(t *testing.T) {
	oldTmp := os.Getenv("TMPDIR")
	defer os.Setenv("TMPDIR", oldTmp)
	base := t.TempDir()
	home := filepath.Join(base, "home")
	os.MkdirAll(home, 0o755)
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	tmp := filepath.Join(home, "AppData", "Local", "Temp")
	setTempAll(t, tmp)
	mk(t, filepath.Join(tmp, "a", "old.bin"), 100*time.Hour)
	mk(t, filepath.Join(tmp, "fresh.bin"), time.Hour)
	outside := filepath.Join(base, "keep", "mine.txt")
	mk(t, outside, 100*time.Hour)
	it, ok := findItem("usertemp")
	if !ok {
		t.Fatal("item missing")
	}
	freed, _, err := runItem(it)
	if err != nil {
		t.Fatal(err)
	}
	if freed != 16 {
		t.Errorf("freed=%d want 16 (الملف القديم والجديد)", freed)
	}
	if _, e := os.Stat(filepath.Join(tmp, "a", "old.bin")); e == nil {
		t.Error("old file should be gone")
	}
	if _, e := os.Stat(filepath.Join(tmp, "fresh.bin")); e == nil {
		t.Error("الملف الجديد المفروض يتمسح كمان — مفيش شرط عمر")
	}
	if _, e := os.Stat(outside); e != nil {
		t.Fatal("file outside TEMP was deleted")
	}
	for _, bad := range []string{"", "Documents", "../usertemp", "usertemp ", "USERTEMP"} {
		if _, ok := findItem(bad); ok {
			t.Errorf("must reject id %q", bad)
		}
	}
}

// setTempAll: ويندوز بيقرا TMP وTEMP مش TMPDIR، فلازم نتلاتة مع بعض
// وإلا الاختبار بيمسح مجلد TEMP الحقيقي بتاع اللي بيشغّله.
func setTempAll(t *testing.T, p string) {
	t.Helper()
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
		old, had := os.LookupEnv(k)
		os.Setenv(k, p)
		k := k
		t.Cleanup(func() {
			if had {
				os.Setenv(k, old)
			} else {
				os.Unsetenv(k)
			}
		})
	}
}
