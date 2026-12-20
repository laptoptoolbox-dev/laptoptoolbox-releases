package main

// 1.4.60: قايمة الملفات المتخطاة من القناة — الاختبارات دي بتحمي الحاجات
// اللي بتفرق فعليًا: الترتيب بالأكبر، الصفحات، إن مفيش مسار بيطلع، وإن
// «مش مقاس» مش بتتحول لصفر.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRowsFixture(t *testing.T, f cleanRowsFile) {
	t.Helper()
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	t.Cleanup(func() { setDataDir(old) })
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatalf("مش قادر أجهّز الملف: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "clean-results-last.json"), b, 0o600); err != nil {
		t.Fatalf("مش قادر أكتب الملف: %v", err)
	}
}

func TestCleanSkipsSortedAndPaged(t *testing.T) {
	rows := []cleanRow{
		{Path: `C:\Users\Ahmed Ali\AppData\Local\Temp\small.tmp`, Name: "small.tmp", Size: 2 * MB, SizeOK: true, Status: rowFailed, Reason: "الملف مستخدم دلوقتي"},
		{Path: `C:\Users\Ahmed Ali\AppData\Local\Temp\big.iso`, Name: "big.iso", Size: 900 * MB, SizeOK: true, Status: rowFailed, Reason: "الملف مستخدم دلوقتي"},
		{Path: `C:\Users\Ahmed Ali\AppData\Local\Temp\mid.bin`, Name: "mid.bin", Size: 40 * MB, SizeOK: true, Status: rowFailed, Reason: "مجلد برنامج/نظام — مش بنلمسه"},
		{Path: `C:\Users\Ahmed Ali\AppData\Local\Temp\gone.tmp`, Name: "gone.tmp", Size: 10 * MB, SizeOK: true, Status: rowDeleted},
	}
	for i := 0; i < 8; i++ {
		rows = append(rows, cleanRow{Name: "filler" + string(rune('a'+i)) + ".tmp", Size: int64(i) * MB, SizeOK: true,
			Status: rowFailed, Reason: "الملف مستخدم دلوقتي"})
	}
	writeRowsFixture(t, cleanRowsFile{At: "2026-12-18T22:00:00Z", Item: "batch", ItemName: "دفعة تنظيف",
		Total: len(rows), Logged: len(rows), Rows: rows})

	p1, err := cleanSkipsPayload("")
	if err != nil {
		t.Fatalf("القراءة فشلت: %v", err)
	}
	// الملف اللي اتمسح مش داخل القايمة.
	if p1["n"] != 11 {
		t.Fatalf("عدد المتخطى %v بدل 11", p1["n"])
	}
	items := p1["items"].([]map[string]any)
	if len(items) != cleanSkipsPageSize {
		t.Fatalf("الصفحة فيها %d بدل %d", len(items), cleanSkipsPageSize)
	}
	// الأكبر الأول.
	if items[0]["name"] != "big.iso" {
		t.Fatalf("أول صف %v بدل big.iso", items[0]["name"])
	}
	if items[0]["mb"] != 900 {
		t.Fatalf("حجم أول صف %v", items[0]["mb"])
	}
	// مفيش مسار كامل ولا اسم مستخدم بيطلع.
	for _, it := range items {
		s, _ := it["name"].(string)
		if strings.ContainsAny(s, `\/`) || strings.Contains(s, "Ahmed") {
			t.Fatalf("الصف فيه مسار: %q", s)
		}
	}
	if p1["pages"] != 2 {
		t.Fatalf("عدد الصفحات %v بدل 2", p1["pages"])
	}
	if p1["left"] != 1 {
		t.Fatalf("الباقي %v بدل 1", p1["left"])
	}
	// الصفحة التانية.
	p2, err := cleanSkipsPayload("2")
	if err != nil {
		t.Fatalf("الصفحة التانية فشلت: %v", err)
	}
	if got := p2["page"]; got != 2 {
		t.Fatalf("الصفحة %v بدل 2", got)
	}
	if len(p2["items"].([]map[string]any)) != 1 {
		t.Fatalf("الصفحة التانية فيها %d", len(p2["items"].([]map[string]any)))
	}
	// الأسباب مجمّعة بالعدد.
	if why, _ := p1["why"].(string); !strings.Contains(why, "الملف مستخدم دلوقتي") {
		t.Fatalf("الأسباب مش موجودة: %q", why)
	}
}

func TestCleanSkipsUnknownSizeStaysUnknown(t *testing.T) {
	writeRowsFixture(t, cleanRowsFile{At: "2026-12-18T22:00:00Z", Item: "batch", ItemName: "دفعة تنظيف",
		Total: 1, Logged: 1, Rows: []cleanRow{{Name: "locked.dat", SizeOK: false, Status: rowFailed, Reason: "الملف مستخدم دلوقتي"}}})
	p, err := cleanSkipsPayload("1")
	if err != nil {
		t.Fatalf("القراءة فشلت: %v", err)
	}
	it := p["items"].([]map[string]any)[0]
	if it["size_unknown"] != true {
		t.Fatalf("الحجم الغير مقاس اتعرض كرقم: %v", it)
	}
	if _, ok := it["bytes"]; ok {
		t.Fatalf("الحجم الغير مقاس طلع كبايتس: %v", it)
	}
	// 1.4.60 (رفض الجودة): مفيش mb خالص، ومفيش إجمالي صفر كداب.
	if _, ok := it["mb"]; ok {
		t.Fatalf("الحجم الغير مقاس طلع كـmb: %v", it)
	}
	if _, ok := p["total_mb"]; ok {
		t.Fatalf("إجمالي اتحسب وفيه ملف مش مقاس: %v", p["total_mb"])
	}
	if p["unmeasured"] != 1 {
		t.Fatalf("عدد الغير مقاس %v بدل 1", p["unmeasured"])
	}
}

func TestCleanSkipsNoRun(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	t.Cleanup(func() { setDataDir(old) })
	if _, err := cleanSkipsPayload(""); err == nil {
		t.Fatal("لازم يرفض لو مفيش تنفيذ متسجل")
	}
}

// 1.4.60 (رفض الجودة): السبب نفسه بيتنقّى، فمفيش مسار بيطلع من حقل why.
func TestCleanSkipsWhyIsScrubbed(t *testing.T) {
	writeRowsFixture(t, cleanRowsFile{At: "2026-12-18T22:00:00Z", Item: "batch", ItemName: "دفعة تنظيف",
		Total: 1, Logged: 1, Rows: []cleanRow{{Name: "locked.dat", Size: 5 * MB, SizeOK: true, Status: rowFailed,
			Reason: `فشل الحذف: C:\Users\Ahmed Ali\AppData\Local\Temp\locked.dat مستخدم`}}})
	p, err := cleanSkipsPayload("1")
	if err != nil {
		t.Fatalf("القراءة فشلت: %v", err)
	}
	it := p["items"].([]map[string]any)[0]
	why, _ := it["why"].(string)
	if strings.Contains(why, "Ahmed") || strings.Contains(why, `C:\`) {
		t.Fatalf("السبب فيه مسار أو اسم مستخدم: %q", why)
	}
	sum, _ := p["why"].(string)
	if strings.Contains(sum, "Ahmed") || strings.Contains(sum, `C:\`) {
		t.Fatalf("ملخص الأسباب فيه مسار: %q", sum)
	}
}
