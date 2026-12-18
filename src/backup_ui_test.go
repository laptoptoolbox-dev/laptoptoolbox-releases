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

// 1.3.49: من غير مكان مختار من المستخدم: بيوقف ويقول السبب، ومفيش مكان تلقائي.
func TestBackupTargetBlocksWithoutChosenPlace(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	mkTree(t, src, map[string]string{"a.txt": "x"})
	blocked, plan, _ := backupTargetWith("", []string{src}, time.Now())
	if blocked == "" || !strings.Contains(blocked, "اختار مكان") {
		t.Fatalf("مرجعش منع واضح: %q (خطة %+v)", blocked, plan)
	}
}

// مكان محفوظ على قرص في قايمة المنع مايتكتبش عليه برضه.
// 1.4.26: D: بقى مسموح بقرار صاحب البرنامج، فالاختبار بيحط قرصًا في القايمة بنفسه
// عشان الآلية تفضل متغطية.
func TestBackupTargetBlocksForbiddenVolume(t *testing.T) {
	old := backupForbiddenVolumes
	backupForbiddenVolumes = []string{"D:"}
	defer func() { backupForbiddenVolumes = old }()
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	mkTree(t, src, map[string]string{"a.txt": "x"})
	blocked, plan, _ := backupTargetWith(`D:\Backups`, []string{src}, time.Now())
	if blocked == "" || !strings.Contains(blocked, "مستثنى") {
		t.Fatalf("مرجعش منع للقرص المستثنى: %q (خطة %+v)", blocked, plan)
	}
}

// المكان اللي اختاره المستخدم بنفسه: الخطة بتتبني عليه بالظبط.
func TestBackupTargetUsesChosenPlace(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "Documents")
	dst := filepath.Join(base, "Backups")
	mkTree(t, src, map[string]string{"a.txt": "12345"})
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	blocked, plan, why := backupTargetWith(dst, []string{src}, time.Now())
	if blocked != "" || plan == nil {
		t.Fatalf("مكان صالح اترفض: %q", blocked)
	}
	if plan.Dst != dst {
		t.Fatalf("الخطة كتبت في %q مش في المكان المختار %q", plan.Dst, dst)
	}
	if !strings.Contains(why, dst) {
		t.Fatalf("وصف المكان مش بيقول إنه اختيار المستخدم: %q", why)
	}
}

// لو مفيش مجلدات مصدر: بيوقف.
func TestBackupTargetBlocksWithoutSources(t *testing.T) {
	blocked, plan, _ := backupTargetWith("", nil, time.Now())
	if blocked == "" || plan != nil {
		t.Fatalf("مرجعش منع: %q", blocked)
	}
}

// الشكل اللي بيوصل للواجهة فيه المسار والحجمين بالعربي.
func TestBackupPlanViewHasNumbers(t *testing.T) {
	p := &BackupPlan{Dst: "/x", DstDir: "/x/one", Files: 3, Bytes: 2048, NeedBytes: 4096, FreeBytes: 1 << 30, FreeKnown: true}
	v := backupPlanView(p, "المكان اللي اختارته إنت", "")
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
