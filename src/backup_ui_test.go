package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// بيجمع الحجم وعدد الملفات من غير ما يكتب حاجة.
func TestBackupEstimateCountsFiles(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	mkTree(t, src, map[string]string{"a.txt": "12345", "b.txt": "1234567890"})
	total, n := backupEstimate([]string{src})
	if n != 2 || total != 15 {
		t.Fatalf("عدّ %d ملف بحجم %d، والمفروض 2 و15", n, total)
	}
}

// لو مفيش قرص غير قرص النظام: بيوقف ويقول السبب.
func TestBackupTargetBlocksWithoutSecondDisk(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	mkTree(t, src, map[string]string{"a.txt": "x"})
	blocked, plan, _ := backupTargetWith([]autoDisk{{Letter: "C:", Total: 237, Free: 100}}, []string{src}, "C:", time.Now())
	if blocked == "" || !strings.Contains(blocked, "مفيش قرص تاني") {
		t.Fatalf("مرجعش منع واضح: %q (خطة %+v)", blocked, plan)
	}
}

// لو مفيش مجلدات مصدر: بيوقف.
func TestBackupTargetBlocksWithoutSources(t *testing.T) {
	blocked, plan, _ := backupTargetWith([]autoDisk{{Letter: "D:", Total: 465, Free: 200}}, nil, "C:", time.Now())
	if blocked == "" || plan != nil {
		t.Fatalf("مرجعش منع: %q", blocked)
	}
}

// الشكل اللي بيوصل للواجهة فيه المسار والحجمين بالعربي.
func TestBackupPlanViewHasNumbers(t *testing.T) {
	p := &BackupPlan{Dst: "/x", DstDir: "/x/one", Files: 3, Bytes: 2048, NeedBytes: 4096, FreeBytes: 1 << 30, FreeKnown: true}
	v := backupPlanView(p, "أكبر قرص", "")
	if v["ok"] != true || v["files"] != 3 || v["bytesText"] == "" || v["needText"] == "" || v["freeText"] == "" {
		t.Fatalf("الشكل ناقص: %+v", v)
	}
	if v := backupPlanView(nil, "", "مفيش"); v["ok"] != false || v["blocked"] != "مفيش" {
		t.Fatalf("المنع مش ظاهر: %+v", v)
	}
}

// ملف مش مقروء أو مجلد مش موجود مابيوقفش العدّ.
func TestBackupEstimateSurvivesMissingDir(t *testing.T) {
	total, n := backupEstimate([]string{filepath.Join(os.TempDir(), "definitely-not-here-ltb")})
	if total != 0 || n != 0 {
		t.Fatalf("عدّ حاجة مش موجودة: %d %d", total, n)
	}
}
