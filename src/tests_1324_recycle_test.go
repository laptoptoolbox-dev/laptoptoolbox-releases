package main

// 1.3.19: اختبارات بند سلة المحذوفات على كل الأقراص وكل فولدر مستخدم (SID)،
// وعلى أقراص حقيقية مؤقتة على القرص نفسه — مش على دوال وهمية.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mkRecycleTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, "$Recycle.Bin", rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// ١) الفحص بيعدّ كل فولدرات الـSID، مش أول واحد بس.
func TestRecycleScanCountsEverySID(t *testing.T) {
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{
		"S-1-5-21-111/$R1.txt":     "0123456789",
		"S-1-5-21-111/sub/$R2.txt": "01234",
		"S-1-5-21-222/$R3.txt":     "0123456789abcdef",
		"S-1-5-21-333/desktop.ini": "x",
	})
	got := recycleDriveScan(root)
	if got.Err != "" {
		t.Fatalf("فحص رجع خطأ: %s", got.Err)
	}
	if got.Files != 4 || got.Bytes != 32 {
		t.Fatalf("العدد/الحجم غلط: %d ملف، %d بايت (المتوقع ٤ و٣٢)", got.Files, got.Bytes)
	}
	if len(got.SIDs) != 3 {
		t.Fatalf("عدد فولدرات الـSID %d مش ٣", len(got.SIDs))
	}
	byID := map[string]recycleSIDCount{}
	for _, s := range got.SIDs {
		byID[s.SID] = s
	}
	if s := byID["S-1-5-21-111"]; s.Files != 2 || s.Bytes != 15 {
		t.Fatalf("SID الأول غلط: %+v", s)
	}
}

// ٢) التفريغ بيمسح من كل الـSID، وكل ملف رفض بيتسجّل باسمه وسببه بالعربي.
func TestRecycleEmptyDeletesAcrossSIDsAndNamesFailures(t *testing.T) {
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{
		"S-1-5-21-111/$R1.txt": "abc",
		"S-1-5-21-222/$R2.txt": "defg",
	})
	locked := filepath.Join(root, "$Recycle.Bin", "S-1-5-21-222", "$R2.txt")
	remove := func(p string) error {
		if p == locked {
			return errors.New("The process cannot access the file because it is being used by another process")
		}
		return os.Remove(p)
	}
	res := recycleDriveEmpty(root, func(string) error { return nil }, remove)
	if res.Deleted != 1 || res.Failed != 1 {
		t.Fatalf("المتوقع اتمسح ١ وفشل ١، طلع اتمسح %d وفشل %d", res.Deleted, res.Failed)
	}
	if len(res.Fails) != 1 || res.Fails[0].Path != locked {
		t.Fatalf("الفشل مش مسجّل بمسار الملف: %+v", res.Fails)
	}
	if !strings.Contains(res.Fails[0].Reason, "مستخدم من برنامج تاني") {
		t.Fatalf("السبب مش عربي مفهوم: %q", res.Fails[0].Reason)
	}
	if _, err := os.Stat(locked); err != nil {
		t.Fatal("الملف اللي رفض اتمسح رغم الرفض")
	}
	if _, err := os.Stat(filepath.Join(root, "$Recycle.Bin", "S-1-5-21-111", "$R1.txt")); err == nil {
		t.Fatal("الملف التاني ما اتمسحش")
	}
}

// ٣) الجدول فيه سطر للقرص وسطر لكل SID فيه حركة، بالعربي وبالأرقام.
func TestRecycleTableShowsDriveAndSIDs(t *testing.T) {
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{
		"S-1-5-21-111/$R1.txt": "abc",
		"S-1-5-21-222/$R2.txt": "defg",
	})
	res := recycleDriveEmpty(root, func(string) error { return nil }, os.Remove)
	rows := recycleTableResult([]recycleDriveResult{res})
	if len(rows) < 3 {
		t.Fatalf("الجدول لازم سطر قرص + سطر لكل SID، طلع %d سطر: %+v", len(rows), rows)
	}
	if rows[0].Drive != root || rows[0].Deleted != 2 {
		t.Fatalf("سطر القرص غلط: %+v", rows[0])
	}
	seen := map[string]bool{}
	for _, r := range rows[1:] {
		seen[r.SID] = true
		if r.Deleted != 1 {
			t.Fatalf("سطر SID مفيهوش عدد الملفات اللي اتمسحت: %+v", r)
		}
	}
	if !seen["S-1-5-21-111"] || !seen["S-1-5-21-222"] {
		t.Fatalf("الجدول مش فيه كل الـSID: %+v", rows)
	}
}

// ٤) البند بيمشي على كل الأقراص اللي بترجع من recycleRoots، مش أول قرص بس.
func TestRecycleEmptyDrivesCoversAllRoots(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	mkRecycleTree(t, a, map[string]string{"S-1-5-21-111/$R1.txt": "abc"})
	mkRecycleTree(t, b, map[string]string{"S-1-5-21-222/$R2.txt": "de"})
	freed, deleted, failed, fails, rows, err := recycleEmptyDrives([]string{a, b}, func(string) error { return nil }, os.Remove)
	if err != nil || failed != 0 {
		t.Fatalf("فشل مش متوقع: %v %v", err, fails)
	}
	if deleted != 2 || freed != 5 {
		t.Fatalf("المتوقع ٢ ملف و٥ بايت، طلع %d و%d", deleted, freed)
	}
	if len(rows) != 4 { // سطر لكل قرص + سطر لكل SID
		t.Fatalf("الجدول مش مغطي القرصين: %+v", rows)
	}
	for _, d := range []string{a, b} {
		// فولدر $Recycle.Bin نفسه بيفضل (ويندوز بينشئه من جديد)، لكن لازم يبقى فاضي.
		if got := recycleDriveScan(d); got.Files != 0 || got.Bytes != 0 {
			t.Fatalf("على %s لسه فيه %d ملف و%d بايت", d, got.Files, got.Bytes)
		}
	}
}

// ٥) recycleRoots بيرجّع كل الأقراص الثابتة اللي النظام بيقولها.
func TestRecycleRootsUsesEveryFixedDrive(t *testing.T) {
	old := listFixedDriveRoots
	defer func() { listFixedDriveRoots = old }()
	listFixedDriveRoots = func() []string { return []string{`C:\`, `D:\`} }
	got := recycleRoots()
	if len(got) != 2 || got[1] != `D:\` {
		t.Fatalf("recycleRoots مش بيرجّع كل الأقراص: %+v", got)
	}
}

// ٦) كود ويندوز 0x1 (S_FALSE) نجاح مش فشل.
func TestRecycleEmptyResultTreatsSFalseAsSuccess(t *testing.T) {
	if err := recycleEmptyResult(0); err != nil {
		t.Fatalf("0 لازم يكون نجاح: %v", err)
	}
	if err := recycleEmptyResult(1); err != nil {
		t.Fatalf("S_FALSE لازم يكون نجاح: %v", err)
	}
	if err := recycleEmptyResult(0x80070005); err == nil {
		t.Fatal("كود رفض لازم يكون خطأ")
	}
}

// ٧) قاعدة الصدق: «تم» ممنوع مع مساحة صفر. أي بند اتمسح فيه حاجة يقول تم،
// وأي بند صفر يقول مفيش حاجة اتشالت.
func TestFinishCleanVerdictRefusesZeroSuccess(t *testing.T) {
	if ok, why, nothing := finishCleanVerdict(true, 0, 0); ok || !nothing || !strings.Contains(why, "مفيش حاجة اتشالت") {
		t.Fatalf("صفر مساحة وصفر ملفات لازم تكون «مفيش حاجة اتشالت»: ok=%v why=%q nothing=%v", ok, why, nothing)
	}
	if ok, _, _ := finishCleanVerdict(true, 1024, 0); !ok {
		t.Fatal("بند حرر مساحة لازم يكون نجاح")
	}
	if ok, _, _ := finishCleanVerdict(true, 0, 3); !ok {
		t.Fatal("بند مسح ملفات (بمساحة صغيرة مستديرة لصفر) لازم يكون نجاح")
	}
	if ok, _, _ := finishCleanVerdict(false, 0, 0); ok {
		t.Fatal("بند فشل اتحول لنجاح")
	}
}
