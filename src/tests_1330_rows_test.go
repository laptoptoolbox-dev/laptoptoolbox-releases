package main

// قايمة الملفات (1.3.30): كل ملف بحالته وحجمه وسببه، والملف المحفوظ اللي
// المستخدم بيفتحه بدبل كليك.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCleanRowsCountAndCap(t *testing.T) {
	resetCleanRows()
	addCleanRow("/x/a.tmp", 10, true, rowDeleted, "")
	addCleanRow("/x/b.tmp", 20, true, rowFailed, "محتاج صلاحية مدير")
	addCleanRow("/x/c.tmp", 0, false, rowSkipped, "خد أكتر من ٥ ثواني")
	rs, total, counts := cleanRowsSnapshot()
	if total != 3 || len(rs) != 3 {
		t.Fatalf("العدّ: total=%d rows=%d", total, len(rs))
	}
	if counts[rowDeleted] != 1 || counts[rowFailed] != 1 || counts[rowSkipped] != 1 {
		t.Fatalf("العدّادات غلط: %v", counts)
	}
	if rs[1].Name != "b.tmp" || rs[1].Reason == "" {
		t.Fatalf("الصف مش كامل: %+v", rs[1])
	}
	// السقف: العدّاد الحقيقي بيفضل صح حتى لو الصفوف اتقصّت.
	resetCleanRows()
	for i := 0; i < cleanRowCap+5; i++ {
		addCleanRow("/x/f"+itoa(i)+".tmp", 1, true, rowDeleted, "")
	}
	rs, total, counts = cleanRowsSnapshot()
	if len(rs) != cleanRowCap {
		t.Fatalf("السقف مش شغال: %d", len(rs))
	}
	if total != cleanRowCap+5 || counts[rowDeleted] != cleanRowCap+5 {
		t.Fatalf("العدّاد اتقص مع الصفوف: total=%d counts=%v", total, counts)
	}
}

func TestCleanRowsCSV(t *testing.T) {
	resetCleanRows()
	addCleanRow(`C:\$Recycle.Bin\S-1-5-21\ملف, فيه فاصلة.txt`, 2*1024*1024, true, rowDeleted, "")
	addCleanRow(`C:\$Recycle.Bin\S-1-5-21\ب.txt`, 512*1024, true, rowFailed, `محتاج صلاحية مدير ("TrustedInstaller")`)
	rs, total, counts := cleanRowsSnapshot()
	f := cleanRowsFile{At: time.Now().Format(time.RFC3339), Item: "recycle", ItemName: "سلة المحذوفات",
		Counts: counts, Total: total, Logged: len(rs), Rows: rs}
	b, err := rowsCSV(f)
	if err != nil {
		t.Fatalf("CSV: %v", err)
	}
	s := string(b)
	if !strings.HasPrefix(s, "\ufeff") {
		t.Fatal("مفيش BOM — إكسل هيعرض العربي متكسّر")
	}
	if !strings.Contains(s, "الحالة,الاسم,المسار") {
		t.Fatalf("العناوين ناقصة: %s", s[:120])
	}
	// اللي فشل بيتكتب الأول.
	if strings.Index(s, "فشل") > strings.Index(s, "اتمسح") {
		t.Fatal("الترتيب غلط: الفشل لازم يبقى الأول")
	}
	// الفاصلة والاقتباس داخل المسار لازم يتعاملوا صح (سطر واحد لكل صف).
	lines := strings.Split(strings.TrimRight(s, "\r\n"), "\r\n")
	if len(lines) != 3 {
		t.Fatalf("عدد السطور %d، المفروض 3 (عنوان + صفين):\n%s", len(lines), s)
	}
	if !strings.Contains(s, "2.00 ميجا") || !strings.Contains(s, "512.0 كيلو") {
		t.Fatalf("الحجم بالميجا مش مظبوط:\n%s", s)
	}
}

func TestCleanRowsSavedAndReloaded(t *testing.T) {
	withDataDir(t)
	resetCleanRows()
	addCleanRow("/x/a.tmp", 5, true, rowDeleted, "")
	p, total, logged, trunc := saveCleanRows("recycle", "سلة المحذوفات")
	if p == "" || total != 1 || logged != 1 || trunc {
		t.Fatalf("الحفظ: p=%q total=%d logged=%d trunc=%v", p, total, logged, trunc)
	}
	// القايمة بتتقرا تاني كأن البرنامج اتقفل واتفتح.
	f, ok := loadCleanRows()
	if !ok || len(f.Rows) != 1 || f.Item != "recycle" {
		t.Fatalf("القراءة بعد الحفظ: ok=%v %+v", ok, f)
	}
	if !strings.Contains(cleanRowsSummary(f), "اتمسح 1") {
		t.Fatalf("الملخص: %q", cleanRowsSummary(f))
	}
	// والملف المحفوظ اللي المستخدم بيفتحه.
	out, err := saveRowsCSV(f)
	if err != nil || out == "" {
		t.Fatalf("حفظ CSV: %v", err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("ملف CSV مش موجود: %v", err)
	}
	if filepath.Ext(out) != ".csv" {
		t.Fatalf("الامتداد غلط: %s", out)
	}
}

// TestRecycleRunRecordsEveryFile: التنفيذ الحقيقي بيسجّل صف لكل ملف — اتمسح
// وفشل واتخطى — بالحجم، مش أرقام بس.
func TestRecycleRunRecordsEveryFile(t *testing.T) {
	withDataDir(t)
	root := t.TempDir()
	bin := filepath.Join(root, "$Recycle.Bin")
	sid := filepath.Join(bin, "S-1-5-21-1-2-3-1001")
	if err := os.MkdirAll(sid, 0o755); err != nil {
		t.Fatal(err)
	}
	good := []string{"a.txt", "b.txt", "c.txt"}
	for _, n := range good {
		if err := os.WriteFile(filepath.Join(sid, n), []byte("1234567890"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bad := filepath.Join(sid, "denied.txt")
	if err := os.WriteFile(bad, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	resetCleanRows()
	remove := func(p string) error {
		if strings.HasSuffix(p, "denied.txt") {
			return os.ErrPermission
		}
		return os.Remove(p)
	}
	_ = recycleDriveEmpty(root, nil, remove)
	rs, total, counts := cleanRowsSnapshot()
	if total != 4 {
		t.Fatalf("عدد الصفوف %d، المفروض 4: %+v", total, rs)
	}
	if counts[rowDeleted] != 3 || counts[rowFailed] != 1 {
		t.Fatalf("العدّادات: %v", counts)
	}
	var failedRow, deletedRow *cleanRow
	for i := range rs {
		if strings.HasSuffix(rs[i].Name, "denied.txt") {
			failedRow = &rs[i]
		}
		if rs[i].Status == rowDeleted && deletedRow == nil {
			deletedRow = &rs[i]
		}
	}
	if failedRow == nil || failedRow.Reason == "" {
		t.Fatalf("صف الفشل ناقص السبب: %+v", rs)
	}
	if deletedRow == nil || !deletedRow.SizeOK || deletedRow.Size != 10 {
		t.Fatalf("صف النجاح ناقص الحجم: %+v", deletedRow)
	}
}

// TestSaveEmptyRunKeepsPreviousList: تنفيذ مامسحش حاجة مايستبدلش القايمة الأخيرة.
func TestSaveEmptyRunKeepsPreviousList(t *testing.T) {
	withDataDir(t)
	resetCleanRows()
	addCleanRow("/x/a.tmp", 5, true, rowDeleted, "")
	addCleanRow("/x/b.tmp", 6, true, rowDeleted, "")
	if _, total, _, _ := saveCleanRows("recycle", "سلة المحذوفات"); total != 2 {
		t.Fatalf("الحفظ الأول: %d", total)
	}
	before, ok := loadCleanRows()
	if !ok || before.Total != 2 {
		t.Fatalf("القايمة الأولانية مش موجودة")
	}
	// تنفيذ تاني مالوش صفوف (بند بيتشال كوحدة واحدة، أو مجلد مش موجود).
	resetCleanRows()
	p, total, logged, _ := saveCleanRows("wold", "Windows.old")
	if p != "" || total != 0 || logged != 0 {
		t.Fatalf("تنفيذ فاضي ادّعى قايمة: p=%q total=%d", p, total)
	}
	after, ok := loadCleanRows()
	if !ok || after.Total != 2 || after.Item != "recycle" {
		t.Fatalf("القايمة الأخيرة اتمسحت بتنفيذ فاضي: %+v", after)
	}
}

// TestCleanArchiveRetention: آخر ١٠ نسخ بس.
func TestCleanArchiveRetention(t *testing.T) {
	withDataDir(t)
	for i := 0; i < 14; i++ {
		name := "clean-results-20261209-0000" + itoa(10+i) + "-recycle.json"
		if err := os.WriteFile(filepath.Join(dataDirPath(), name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	resetCleanRows()
	addCleanRow("/x/a.tmp", 5, true, rowDeleted, "")
	saveCleanRows("recycle", "سلة المحذوفات")
	all, _ := filepath.Glob(filepath.Join(dataDirPath(), "clean-results-*.json"))
	arch := 0
	for _, p := range all {
		if filepath.Base(p) != "clean-results-last.json" {
			arch++
		}
	}
	if arch != cleanArchiveKeep {
		t.Fatalf("عدد النسخ المؤرشفة %d، المفروض %d", arch, cleanArchiveKeep)
	}
}

// TestSizeCellUsesKilobytes: الملف الصغير بيتعرض بالكيلو مش «0.00 ميجا».
func TestSizeCellUsesKilobytes(t *testing.T) {
	if got := sizeCell(4096); got != "4.0 كيلو" {
		t.Fatalf("4096 بايت = %q", got)
	}
	if got := sizeCell(512); got != "512 بايت" {
		t.Fatalf("512 بايت = %q", got)
	}
	if got := sizeCell(3 * 1024 * 1024); got != "3.00 ميجا" {
		t.Fatalf("3 ميجا = %q", got)
	}
}

// TestUIRowsWiring: الواجهة بتحترم البند الوحدوي وتحمّل القايمة بعد تنفيذ مسح حقيقي.
func TestUIRowsWiring(t *testing.T) {
	b, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"بايت",
		"كيلوبايت",
		"res.unit",
		"res.rowsTotal > 0",
		"مفيش قايمة ملفات. النتيجة: ",
		"مقدرتش أنفّذ: ",
		"else if (CLEANLIST && CLEANLIST.ok && !CLEANLIST.unit) {",
		"CLEANLIST.unit)",
		"/api/clean/results",
		"/api/clean/save-list",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("الواجهة ناقصة: %q", want)
		}
	}
}
