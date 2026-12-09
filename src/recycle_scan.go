package main

// 1.3.19: سلة المحذوفات بتتفحص وتتفضّى على كل الأقراص، وبتعدّ فولدرات كل
// مستخدم (SID) جوه $Recycle.Bin — مش فولدر المستخدم الحالي بس. وأي ملف يرفض
// يتمسح بيتسجّل باسمه وسببه بالعربي بدل ما يعدّي في صمت.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// recycleSIDCount: عدد وحجم ملفات فولدر SID واحد.
type recycleSIDCount struct {
	SID     string `json:"sid"`
	Files   int    `json:"files"`
	Bytes   int64  `json:"bytes"`
	Deleted int    `json:"deleted"`
	Failed  int    `json:"failed"`
	Skipped int    `json:"skipped"`
}

// recycleDriveScanResult: نتيجة فحص قرص واحد.
type recycleDriveScanResult struct {
	Root  string            `json:"root"`
	Files int               `json:"files"`
	Bytes int64             `json:"bytes"`
	SIDs  []recycleSIDCount `json:"sids"`
	Err   string            `json:"err,omitempty"`
}

// recycleFileFail: ملف رفض يتمسح، باسمه وسببه.
type recycleFileFail struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// recycleDriveResult: نتيجة تفريغ قرص واحد.
type recycleDriveResult struct {
	Root    string            `json:"root"`
	Files   int               `json:"files"`
	Bytes   int64             `json:"bytes"`
	Deleted int               `json:"deleted"`
	Failed  int               `json:"failed"`
	Freed   int64             `json:"freed"`
	SIDs    []recycleSIDCount `json:"sids"`
	Fails   []recycleFileFail `json:"fails"`
	Err     string            `json:"err,omitempty"`
}

func recycleBinDir(root string) string { return filepath.Join(root, "$Recycle.Bin") }

// recycleErrArabic: سبب عربي مفهوم للمستخدم بدل نص الخطأ الإنجليزي.
func recycleErrArabic(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, fs.ErrPermission) {
		return "مرفوض: مفيش صلاحية على الملف"
	}
	if errors.Is(err, fs.ErrNotExist) {
		return "الملف مش موجود خلاص"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "being used by another process"), strings.Contains(msg, "used by another process"), strings.Contains(msg, "sharing violation"):
		return "الملف مستخدم من برنامج تاني"
	case strings.Contains(msg, "access is denied"), strings.Contains(msg, "permission denied"):
		return "مرفوض: مفيش صلاحية على الملف"
	case strings.Contains(msg, "cannot find"), strings.Contains(msg, "not found"), strings.Contains(msg, "no such file"):
		return "الملف مش موجود خلاص"
	}
	// 1.3.23: أي خطأ مش معروف بيتحوّل لكود ثابت. النص الخام ممكن يكون فيه مسار
	// أو اسم ملف، وممنوع يطلع بره الجهاز.
	logEv("recycle-err-unknown", map[string]any{"raw": firstN(err.Error(), 200)})
	return "خطأ غير معروف (كود R-01)"
}

// recycleDriveScan: بيعدّ ملفات وحجم سلة المحذوفات على قرص، لكل SID.
func recycleDriveScan(root string) recycleDriveScanResult {
	res := recycleDriveScanResult{Root: root}
	base := recycleBinDir(root)
	entries, err := os.ReadDir(base)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			res.Err = recycleErrArabic(err)
		}
		return res
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		s := recycleSIDCount{SID: e.Name()}
		_ = filepath.WalkDir(filepath.Join(base, e.Name()), func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				s.Skipped++
				return nil
			}
			if d.IsDir() {
				return nil
			}
			fi, ierr := d.Info()
			if ierr != nil {
				s.Skipped++
				return nil
			}
			s.Files++
			s.Bytes += fi.Size()
			return nil
		})
		res.SIDs = append(res.SIDs, s)
		res.Files += s.Files
		res.Bytes += s.Bytes
	}
	return res
}

// recycleDriveEmpty: بيفضّي قرص واحد. الأول بالـAPI الرسمية (سلة المستخدم
// الحالي)، وبعدها بيمسح أي ملف فاضل في فولدرات أي SID ويسجّل كل رفض باسمه وسببه.
func recycleDriveEmpty(root string, official func(string) error, remove func(string) error) recycleDriveResult {
	before := recycleDriveScan(root)
	out := recycleDriveResult{Root: root, Files: before.Files, Bytes: before.Bytes, Err: before.Err}
	if official != nil {
		if err := official(root); err != nil {
			// 1.3.23: فشل أمر ويندوز الرسمي كان بيتسجل من غير ما يتعدّ في «فشل»،
			// فالبند كان يبان كأنه محاولش.
			out.Failed++
			out.Fails = append(out.Fails, recycleFileFail{Path: root, Name: root, Reason: recycleErrArabic(err)})
		}
	}
	base := recycleBinDir(root)
	entries, err := os.ReadDir(base)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		out.Err = recycleErrArabic(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sidPath := filepath.Join(base, e.Name())
		paths := []string{}
		_ = filepath.WalkDir(sidPath, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil || d.IsDir() {
				return nil
			}
			paths = append(paths, p)
			return nil
		})
		// الأعمق الأول، عشان الفولدرات تفضل فاضية وتتشال.
		sort.Slice(paths, func(i, j int) bool { return len(paths[i]) > len(paths[j]) })
		for _, p := range paths {
			if rerr := remove(p); rerr != nil {
				out.Failed++
				out.Fails = append(out.Fails, recycleFileFail{Path: p, Name: filepath.Base(p), Reason: recycleErrArabic(rerr)})
			} else {
				out.Deleted++
			}
		}
		// فولدرات فاضية بتتشال كمان.
		_ = filepath.WalkDir(sidPath, func(p string, d fs.DirEntry, werr error) error {
			if werr == nil && d.IsDir() && p != sidPath {
				_ = os.Remove(p)
			}
			return nil
		})
		_ = os.Remove(sidPath)
	}
	after := recycleDriveScan(root)
	out.Freed = before.Bytes - after.Bytes
	if out.Freed < 0 {
		out.Freed = 0
	}
	// تفصيل كل SID بعد التنفيذ.
	for _, s := range before.SIDs {
		// البداية صفر: لو فولدر الـSID اختفى خالص (الحالة اللي بنتمناها) يبقى
		// اتمسح كله، مش «اتمسح صفر» — ده اللي كان بيخلي الجدول يقول صفر.
		left := recycleSIDCount{SID: s.SID}
		for _, a := range after.SIDs {
			if a.SID == s.SID {
				left.Files = a.Files
				left.Bytes = a.Bytes
			}
		}
		left.Deleted = s.Files - left.Files
		left.Failed = 0
		for _, f := range out.Fails {
			if strings.HasPrefix(f.Path, filepath.Join(base, s.SID)) {
				left.Failed++
			}
		}
		out.SIDs = append(out.SIDs, left)
	}
	return out
}

// recycleTable: جدول القرص/الملفات/الحجم/اتمسح/فشل/السبب للعرض في اللوحة.
type recycleTableRow struct {
	Drive   string `json:"drive"`
	SID     string `json:"sid"`
	Files   int    `json:"files"`
	Bytes   int64  `json:"bytes"`
	Deleted int    `json:"deleted"`
	Failed  int    `json:"failed"`
	Reason  string `json:"reason"`
}

func recycleTableScan(drives []recycleDriveScanResult) []recycleTableRow {
	rows := []recycleTableRow{}
	for _, d := range drives {
		if len(d.SIDs) == 0 {
			rows = append(rows, recycleTableRow{Drive: d.Root, Files: d.Files, Bytes: d.Bytes, Reason: d.Err})
			continue
		}
		for _, s := range d.SIDs {
			rows = append(rows, recycleTableRow{Drive: d.Root, SID: s.SID, Files: s.Files, Bytes: s.Bytes})
		}
	}
	return rows
}

func recycleTableResult(drives []recycleDriveResult) []recycleTableRow {
	rows := []recycleTableRow{}
	for _, d := range drives {
		reason := d.Err
		if len(d.Fails) > 0 {
			parts := []string{}
			for _, f := range d.Fails {
				parts = append(parts, f.Name+": "+f.Reason)
			}
			reason = strings.Join(parts, "؛ ")
		}
		rows = append(rows, recycleTableRow{Drive: d.Root, Files: d.Files, Bytes: d.Bytes,
			Deleted: d.Deleted, Failed: d.Failed, Reason: reason})
		for _, s := range d.SIDs {
			if s.Failed > 0 || s.Deleted > 0 {
				rows = append(rows, recycleTableRow{Drive: d.Root, SID: s.SID, Files: s.Files, Bytes: s.Bytes, Deleted: s.Deleted, Failed: s.Failed})
			}
		}
	}
	return rows
}

var (
	lastRecycleMu       sync.Mutex
	lastRecycleRows     []recycleTableRow
	lastRecycleFails    int
	lastRecycleDeletedN int
)

// recycleEmptyDrives: بند «سلة المحذوفات» على مجموعة أقراص — الأول بالـAPI
// الرسمية لكل قرص، وبعدها أي ملف فاضل في فولدرات أي SID، ولكل رفض سبب بالعربي.
func recycleEmptyDrives(roots []string, official func(string) error, remove func(string) error) (freed int64, deleted, failed int, fails []string, rows []recycleTableRow, err error) {
	if len(roots) == 0 {
		return 0, 0, 0, nil, nil, errors.New("مش لاقي أي قرص ثابت على الجهاز")
	}
	results := []recycleDriveResult{}
	fails = []string{}
	for _, r := range roots {
		d := recycleDriveEmpty(r, official, remove)
		results = append(results, d)
		freed += d.Freed
		deleted += d.Deleted
		failed += d.Failed
		if d.Err != "" {
			fails = append(fails, d.Root+": "+d.Err)
		}
		for _, f := range d.Fails {
			fails = append(fails, f.Path+" — "+f.Reason)
		}
	}
	rows = recycleTableResult(results)
	if deleted == 0 && failed > 0 {
		err = errors.New("ملف واحد ولا حاجة اتمسح: " + strings.Join(fails, "؛ "))
	}
	return freed, deleted, failed, fails, rows, err
}

// recycleItemRun: البند نفسه على أقراص الجهاز الحقيقية.
func recycleItemRun() (int64, int, []string, error) {
	roots := recycleRoots()
	freed, deleted, failed, fails, rows, err := recycleEmptyDrives(roots, recycleBinEmptyRoot, os.Remove)
	lastRecycleMu.Lock()
	lastRecycleRows, lastRecycleFails, lastRecycleDeletedN = rows, failed, deleted
	lastRecycleMu.Unlock()
	logEv("recycle-item-done", map[string]any{"drives": len(roots), "deleted": deleted, "failed": failed, "freed": freed})
	return freed, 0, fails, err
}

// lastRecycleDeleted: عدد الملفات اللي اتمسحت فعلًا في آخر تنفيذ.
func lastRecycleDeleted() int {
	lastRecycleMu.Lock()
	defer lastRecycleMu.Unlock()
	return lastRecycleDeletedN
}

// lastRecycleTable: جدول آخر تنفيذ لبند السلة + عدد الملفات اللي رفضت.
func lastRecycleTable() ([]recycleTableRow, int) {
	lastRecycleMu.Lock()
	defer lastRecycleMu.Unlock()
	return lastRecycleRows, lastRecycleFails
}
