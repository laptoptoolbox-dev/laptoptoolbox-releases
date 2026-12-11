package main

// قايمة الملفات (1.3.30): سبكي طلب صريح إنه يشوف إيه اللي اتمسح وإيه اللي متمسحش،
// مش أرقام بس. كل ملف بيتسجل بمساره وحجمه وحالته (اتمسح / فشل / اتخطى) وسبب
// الفشل بالعربي. القايمة بتتحفظ على القرص وتفضل موجودة بعد إغلاق البرنامج،
// وبتتصدّر ملف CSV يفتح على طول في إكسل.
//
// قاعدة الصدق: الحجم اللي ما اتقاسش بيتسجل صفر ومكتوب جنبه إنه مش متقاس،
// ومفيش صف بيتكتب قبل ما الملف يتعامل معاه فعلًا.

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// حالات الصف. ثابتة، ومفيش حالة تانية.
const (
	rowDeleted = "deleted"
	rowFailed  = "failed"
	rowSkipped = "skipped"
)

// cleanRow: صف واحد في القايمة.
type cleanRow struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SizeOK bool   `json:"sizeOk"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// cleanRowCap: أقصى عدد صفوف بيتحفظ. العدّادات نفسها مش مربوطة بالسقف ده،
// فلو زاد العدد بنقول «القايمة فيها أول N من أصل M» بدل ما نكدب.
const cleanRowCap = 20000

var (
	rowMu     sync.Mutex
	rows      []cleanRow
	rowsTotal int
	rowCounts = map[string]int{}
)

// resetCleanRows: بداية تنفيذ جديد.
func resetCleanRows() {
	rowMu.Lock()
	rows = nil
	rowsTotal = 0
	rowCounts = map[string]int{}
	rowMu.Unlock()
}

// addCleanRow: تسجيل ملف واحد. بيتنادى بعد التعامل مع الملف، مش قبله.
func addCleanRow(path string, size int64, sizeOK bool, status, reason string) {
	rowMu.Lock()
	rowsTotal++
	rowCounts[status]++
	if len(rows) < cleanRowCap {
		rows = append(rows, cleanRow{Path: path, Name: filepath.Base(path),
			Size: size, SizeOK: sizeOK, Status: status, Reason: reason})
	}
	rowMu.Unlock()
}

// cleanRowsSnapshot: نسخة من القايمة الحالية مع العدّادات.
func cleanRowsSnapshot() (out []cleanRow, total int, counts map[string]int) {
	rowMu.Lock()
	defer rowMu.Unlock()
	out = append(out, rows...)
	total = rowsTotal
	counts = map[string]int{}
	for k, v := range rowCounts {
		counts[k] = v
	}
	return out, total, counts
}

// cleanRowsFile: ملف آخر قايمة (بيتقرا بعد إعادة تشغيل البرنامج).
type cleanRowsFile struct {
	At        string         `json:"at"`
	Item      string         `json:"item"`
	ItemName  string         `json:"itemName"`
	Counts    map[string]int `json:"counts"`
	Total     int            `json:"total"`
	Logged    int            `json:"logged"`
	Truncated bool           `json:"truncated"`
	Rows      []cleanRow     `json:"rows"`
}

func cleanRowsPath() string { return filepath.Join(dataDirPath(), "clean-results-last.json") }

// cleanArchiveKeep: عدد النسخ المؤرشفة اللي بتتحفظ. كل تنفيذ بيسيب نسخة،
// ومن غير سقف الملفات بتتراكم (رفضته الجودة في 1.3.30).
const cleanArchiveKeep = 10

// saveCleanRows: بيحفظ القايمة الحالية كآخر نتيجة، ونسخة بتاريخ كمان.
//
// 1.3.30-fix: تنفيذ مامسحش حاجة وماسجّلش أي صف مايستبدلش القايمة الأخيرة —
// كانت قايمة فيها صفوف ناجحة تتمسح لما بند فاضي يتنفّذ بعده.
func saveCleanRows(item, itemName string) (path string, total, logged int, truncated bool) {
	rs, tot, counts := cleanRowsSnapshot()
	if tot == 0 {
		return "", 0, 0, false
	}
	f := cleanRowsFile{At: time.Now().Format(time.RFC3339), Item: item, ItemName: itemName,
		Counts: counts, Total: tot, Logged: len(rs), Truncated: tot > len(rs), Rows: rs}
	b, err := json.Marshal(f)
	if err != nil {
		return "", tot, len(rs), tot > len(rs)
	}
	if err := os.MkdirAll(dataDirPath(), 0o700); err != nil {
		return "", tot, len(rs), tot > len(rs)
	}
	p := cleanRowsPath()
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return "", tot, len(rs), tot > len(rs)
	}
	stamped := filepath.Join(dataDirPath(), "clean-results-"+time.Now().Format("20060102-150405")+"-"+item+".json")
	_ = os.WriteFile(stamped, b, 0o600)
	pruneCleanArchive()
	return p, tot, len(rs), f.Truncated
}

// pruneCleanArchive: بيسيب آخر cleanArchiveKeep نسخ بس، وبيمسح الأقدم.
func pruneCleanArchive() {
	all, err := filepath.Glob(filepath.Join(dataDirPath(), "clean-results-*.json"))
	if err != nil {
		return
	}
	arch := []string{}
	for _, p := range all {
		if filepath.Base(p) == "clean-results-last.json" {
			continue
		}
		arch = append(arch, p)
	}
	// الاسم فيه التاريخ، فالترتيب النصي تنازلي = الأحدث الأول.
	sort.Sort(sort.Reverse(sort.StringSlice(arch)))
	for i, p := range arch {
		if i >= cleanArchiveKeep {
			_ = os.Remove(p)
		}
	}
}

// loadCleanRows: آخر قايمة محفوظة (بتفضل بعد إغلاق البرنامج).
func loadCleanRows() (cleanRowsFile, bool) {
	b, err := os.ReadFile(cleanRowsPath())
	if err != nil {
		return cleanRowsFile{}, false
	}
	var f cleanRowsFile
	if json.Unmarshal(b, &f) != nil {
		return cleanRowsFile{}, false
	}
	return f, true
}

// rowStatusArabic: اسم حالة الصف بالعربي زي ما بيظهر في الجدول.
func rowStatusArabic(s string) string {
	switch s {
	case rowDeleted:
		return "اتمسح"
	case rowFailed:
		return "فشل"
	case rowSkipped:
		return "اتخطى"
	}
	return "غير معروف"
}

// cleanRowsSummary: سطر الملخص اللي فوق الجدول — أرقام حقيقية من التنفيذ.
func cleanRowsSummary(f cleanRowsFile) string {
	d, fl, sk := f.Counts[rowDeleted], f.Counts[rowFailed], f.Counts[rowSkipped]
	s := "اتمسح " + strconv.Itoa(d) + " · فشل " + strconv.Itoa(fl) + " · اتخطى " + strconv.Itoa(sk)
	if f.Truncated {
		s += " · القايمة فيها أول " + strconv.Itoa(f.Logged) + " صف من أصل " + strconv.Itoa(f.Total)
	}
	return s
}

// rowsCSV: القايمة كـ CSV بترميز UTF-8 مع BOM عشان إكسل يفتح العربي صح،
// وبترتيب: اللي فشل الأول (ده اللي بيهم المستخدم)، وبعده اللي اتمسح.
func rowsCSV(f cleanRowsFile) ([]byte, error) {
	rs := append([]cleanRow(nil), f.Rows...)
	rank := func(s string) int {
		switch s {
		case rowFailed:
			return 0
		case rowSkipped:
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(rs, func(i, j int) bool {
		if rank(rs[i].Status) != rank(rs[j].Status) {
			return rank(rs[i].Status) < rank(rs[j].Status)
		}
		return rs[i].Path < rs[j].Path
	})
	var b strings.Builder
	b.WriteString("\ufeff")
	w := csv.NewWriter(&b)
	w.UseCRLF = true
	_ = w.Write([]string{"الحالة", "الاسم", "المسار", "الحجم", "السبب"})
	for _, r := range rs {
		size := "مش متقاس"
		if r.SizeOK {
			size = sizeCell(r.Size)
		}
		_ = w.Write([]string{rowStatusArabic(r.Status), r.Name, r.Path, size, r.Reason})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// saveRowsCSV: بيحفظ القايمة في ملف على سطح المكتب (أو التنزيلات) ويرجّع مساره.
func saveRowsCSV(f cleanRowsFile) (string, error) {
	b, err := rowsCSV(f)
	if err != nil {
		return "", err
	}
	name := "قايمة-التنظيف-" + time.Now().Format("20060102-150405") + ".csv"
	for _, dir := range csvDirs() {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			continue
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			continue
		}
		return p, nil
	}
	return "", fmt.Errorf("مقدرتش أكتب الملف في أي مجلد معروف")
}

// csvDirs: سطح المكتب الأول (الملف يتفتح بدبل كليك)، وبعده التنزيلات، وبعده مجلد البيانات.
func csvDirs() []string {
	dirs := []string{}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		dirs = append(dirs, filepath.Join(h, "Desktop"), filepath.Join(h, "Downloads"))
	}
	return append(dirs, dataDirPath())
}

// sizeCell: الحجم كما يظهر في القايمة. الملف الصغير بيتعرض بالكيلو — «0.00 ميجا»
// لملف ٤ كيلو رقم صحيح بس مش مفهوم (رفضته الجودة في 1.3.30).
func sizeCell(n int64) string {
	if n < 1024 {
		return strconv.FormatInt(n, 10) + " بايت"
	}
	if n < 1024*1024 {
		return strconv.FormatFloat(float64(n)/1024, 'f', 1, 64) + " كيلو"
	}
	return strconv.FormatFloat(float64(n)/(1024*1024), 'f', 2, 64) + " ميجا"
}
