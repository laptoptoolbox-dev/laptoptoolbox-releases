package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 1.3.49: مفيش اختيار تلقائي لمكان النسخة. المكان الفاضي مرفوض، ومفيش استنتاج.
func TestBackupDstRefusesEmpty(t *testing.T) {
	why := backupDstProblem("", nil)
	if why == "" || !strings.Contains(why, "اختار مكان") {
		t.Fatalf("المكان الفاضي ما اترفضش بسبب واضح: %q", why)
	}
	if why := backupDstProblem("   ", nil); why == "" {
		t.Fatal("المسافات بس لازم تترفض كمان")
	}
}

// D: مستثنى دائمًا، حتى لو الطلب جه بمساره صريح.
func TestBackupDstRefusesForbiddenVolume(t *testing.T) {
	for _, dst := range []string{`D:\Backups`, `d:\`, `D:`} {
		why := backupDstProblem(dst, nil)
		if why == "" || !strings.Contains(why, "D:") || !strings.Contains(why, "مستثنى") {
			t.Fatalf("المسار %q ما اترفضش كقرص مستثنى: %q", dst, why)
		}
	}
}

// حرف القرص بيتقرا صح على أي نظام (الاختبارات بتشتغل على لينكس).
func TestVolumeOfPath(t *testing.T) {
	cases := map[string]string{
		`C:\Backups`:     "C:",
		`d:\x\y`:         "D:",
		`E:`:             "E:",
		"/home/sandbox":  "",
		"":               "",
		`1:\x`:           "",
		`  f:\backups  `: "F:",
	}
	for in, want := range cases {
		if got := volumeOfPath(in); got != want {
			t.Fatalf("volumeOfPath(%q) = %q، المفروض %q", in, got, want)
		}
	}
}

// المكان لازم يكون موجود ومجلد، ومش جوه مجلد بيتنسخ.
func TestBackupDstValidatesFolder(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	mkTree(t, src, map[string]string{"a.txt": "x"})

	if why := backupDstProblem(filepath.Join(base, "not-here"), []string{src}); why == "" {
		t.Fatal("مجلد مش موجود ما اترفضش")
	}
	if why := backupDstProblem(src, []string{src}); why == "" || !strings.Contains(why, "جوه") {
		t.Fatalf("مكان جوه المصدر ما اترفضش: %q", why)
	}
	dst := filepath.Join(base, "Backups")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if why := backupDstProblem(dst, []string{src}); why != "" {
		t.Fatalf("مكان صالح اترفض: %q", why)
	}
	if why := backupDstProblem("relative\\dir", []string{src}); why == "" {
		t.Fatal("مسار نسبي ما اترفضش")
	}
}

// اسم مجلد النسخة ثابت ومفهوم.
func TestBackupFolderNameUnchanged(t *testing.T) {
	if backupFolderName() != "LaptopToolbox-backup" {
		t.Fatalf("اسم مجلد النسخة اتغير: %q", backupFolderName())
	}
}
