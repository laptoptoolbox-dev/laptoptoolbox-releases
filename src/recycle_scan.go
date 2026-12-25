package main

// 1.4.77: سلة المحذوفات بتتفحص وتتفضّى على قرص النظام (C) بس، وبتعدّ فولدرات كل
// مستخدم (SID) جوه $Recycle.Bin — مش فولدر المستخدم الحالي بس. وأي ملف يرفض
// يتمسح بيتسجّل باسمه وسببه بالعربي بدل ما يعدّي في صمت.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// recycleSIDCount: عدد وحجم ملفات فولدر SID واحد.
type recycleSIDCount struct {
	SID     string `json:"sid"`
	Files   int    `json:"files"`
	Bytes   int64  `json:"bytes"`
	Deleted int    `json:"deleted"`
	Failed  int    `json:"failed"`
	Skipped int    `json:"skipped"`
	// 1.3.24: نتيجة توسيع الصلاحية على فولدر المستخدم قبل الحذف.
	Takeown string `json:"takeown,omitempty"`
	Acls    string `json:"acls,omitempty"`
	// 1.3.25: سبب أول ملف مرفوض جوه الفولدر — عشان الصف يقول السبب مش رقم.
	Reason string `json:"reason,omitempty"`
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
	// 1.3.25: المستخدم لغى العملية وهي شغالة.
	Cancelled bool `json:"cancelled,omitempty"`
	// 1.3.24: فشل أمر ويندوز الرسمي مش فشل نهائي — بيتسجل هنا وبنكمّل بالحذف
	// المباشر، والعدّاد بيحسب بس الملفات اللي فضلت.
	OfficialErr string `json:"official_err,omitempty"`
	// 1.3.25: ملفات خدت أكتر من ٥ ثواني فاتخطّت عشان ما تعلّقش الصف كله.
	Skipped []string `json:"skipped,omitempty"`
}

func recycleBinDir(root string) string { return filepath.Join(root, "$Recycle.Bin") }

// recyclePrepFolder: توسيع الصلاحية على فولدر SID مرة واحدة قبل حذف مئات
// الملفات — takeown ثم icacls. على ويندوز ومحتاج مدير؛ غير كده بيرجّع سبب
// «محتاج صلاحية مدير» من غير ما يلمس حاجة. بيرجّع (نتيجة takeown، نتيجة icacls).
var recyclePrepFolder = func(dir string) (string, string) { return "", "" }

// recycleErrArabic: سبب عربي مفهوم للمستخدم بدل نص الخطأ الإنجليزي.
// 1.3.24: كود ويندوز الأصلي بيتعرض مع التفسير. إخفاؤه بيمنع التشخيص، والكود
// نفسه مش مسار ولا اسم ملف. الكود الثابت R-01 بيفضل لما مفيش كود خالص.
func recycleErrArabic(err error) string {
	if err == nil {
		return ""
	}
	var after permAfterTakeownErr
	if errors.As(err, &after) {
		code, has := errWinCode(err)
		if has {
			return "مرفوض رغم أخذ الملكية وصلاحية المدير " + winCodeLine(code)
		}
		return "مرفوض رغم أخذ الملكية وصلاحية المدير"
	}
	var wc winCodeErr
	if errors.As(err, &wc) && wc.Op != "" {
		logEv("recycle-err-coded", map[string]any{"code": firstN(wcCode(wc.Code), 20)})
		return wc.Op + " " + winCodeLine(wc.Code)
	}
	base := ""
	switch {
	case errors.Is(err, fs.ErrPermission):
		base = "مرفوض: مفيش صلاحية على الملف"
	case errors.Is(err, fs.ErrNotExist):
		base = "الملف مش موجود خلاص"
	default:
		msg := strings.ToLower(err.Error())
		switch {
		case strings.Contains(msg, "being used by another process"), strings.Contains(msg, "used by another process"), strings.Contains(msg, "sharing violation"):
			base = "الملف مستخدم من برنامج تاني"
		case strings.Contains(msg, "access is denied"), strings.Contains(msg, "permission denied"):
			base = "مرفوض: مفيش صلاحية على الملف"
		case strings.Contains(msg, "cannot find"), strings.Contains(msg, "not found"), strings.Contains(msg, "no such file"):
			base = "الملف مش موجود خلاص"
		}
	}
	code, hasCode := errWinCode(err)
	if base != "" {
		if hasCode {
			return base + " " + winCodeLine(code)
		}
		return base
	}
	if hasCode {
		logEv("recycle-err-coded", map[string]any{"code": firstN(wcCode(code), 20)})
		return winCodeLine(code)
	}
	logEv("recycle-err-unknown", map[string]any{"raw": firstN(err.Error(), 200)})
	return "خطأ غير معروف (كود R-01)"
}

// wcCode: الكود كنص واحد للوج.
func wcCode(c uint32) string { return fmt.Sprintf("0x%x", c) }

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
	progSetTotal(before.Files)
	out := recycleDriveResult{Root: root, Files: before.Files, Bytes: before.Bytes, Err: before.Err}
	if official != nil {
		if err := official(root); err != nil {
			// 1.3.24: الأمر الرسمي فشل (مثلًا 0x8000ffff) — بنسجّل الكود وبنكمّل
			// بالحذف المباشر. الفشل بيتحسب بس للملفات اللي فضلت بعد المحاولة.
			out.OfficialErr = recycleErrArabic(err)
			logEv("recycle-official-failed", map[string]any{"root": root, "why": firstN(out.OfficialErr, 160)})
		}
	}
	base := recycleBinDir(root)
	prep := map[string][2]string{}
	firstWhy := map[string]string{}
	entries, err := os.ReadDir(base)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		out.Err = recycleErrArabic(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sidPath := filepath.Join(base, e.Name())
		// 1.3.24: توسيع الصلاحية على الفولدر كله مرة واحدة بدل 761 مرة.
		progSetFolder(e.Name())
		tk, ic := recyclePrepFolder(sidPath)
		prep[e.Name()] = [2]string{tk, ic}
		logEv("recycle-folder-prep", map[string]any{"sid": e.Name(), "takeown": firstN(tk, 160), "icacls": firstN(ic, 160)})
		delN, failN := 0, 0
		// 1.3.30: بنجمع الحجم مع المسار قبل الحذف — بعده مفيش ملف يتقاس،
		// والقايمة لازم تقول حجم كل ملف مش تخمّنه.
		paths := []fileToRemove{}
		_ = filepath.WalkDir(sidPath, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil || d.IsDir() {
				return nil
			}
			fr := fileToRemove{path: p}
			if info, ierr := d.Info(); ierr == nil {
				fr.size, fr.sizeOK = info.Size(), true
			}
			paths = append(paths, fr)
			return nil
		})
		// الأعمق الأول، عشان الفولدرات تفضل فاضية وتتشال.
		sort.Slice(paths, func(i, j int) bool { return len(paths[i].path) > len(paths[j].path) })
		for _, fr := range paths {
			p := fr.path
			if progCancelRequested() {
				out.Cancelled = true
				progMarkCancel()
				logEv("recycle-cancelled", map[string]any{"sid": e.Name(), "deleted": delN, "failed": failN})
				break
			}
			progSetFile(filepath.Base(p))
			rerr := removeWithTimeout(remove, p, 5*time.Second)
			if errors.Is(rerr, errSkipSlow) {
				out.Skipped = append(out.Skipped, filepath.Base(p))
				addCleanRow(p, fr.size, fr.sizeOK, rowSkipped, "خد أكتر من ٥ ثواني، فاتخطى بدل ما يعلّق الصف كله")
				progSkip()
				progAdd(1)
				continue
			}
			if rerr != nil {
				why := recycleErrArabic(rerr)
				out.Failed++
				failN++
				if _, seen := firstWhy[e.Name()]; !seen {
					firstWhy[e.Name()] = why
				}
				out.Fails = append(out.Fails, recycleFileFail{Path: p, Name: filepath.Base(p), Reason: why})
				addCleanRow(p, fr.size, fr.sizeOK, rowFailed, why)
			} else {
				out.Deleted++
				delN++
				recordDeleted(p)
				addCleanRow(p, fr.size, fr.sizeOK, rowDeleted, "")
			}
			progAdd(1)
		}
		// فولدرات فاضية بتتشال كمان.
		_ = filepath.WalkDir(sidPath, func(p string, d fs.DirEntry, werr error) error {
			if werr == nil && d.IsDir() && p != sidPath {
				_ = os.Remove(p)
			}
			return nil
		})
		_ = os.Remove(sidPath)
		logEv("recycle-folder-done", map[string]any{"sid": e.Name(), "deleted": delN, "failed": failN})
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
		if v, ok := prep[s.SID]; ok {
			left.Takeown, left.Acls = v[0], v[1]
		}
		left.Reason = firstWhy[s.SID]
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
		if d.OfficialErr != "" {
			switch {
			case d.Failed == 0 && d.Deleted > 0:
				reason = "الأمر الرسمي فشل: " + d.OfficialErr + " — واتمسح بالحذف المباشر"
			case reason == "":
				reason = "الأمر الرسمي فشل: " + d.OfficialErr
			}
		}
		rows = append(rows, recycleTableRow{Drive: d.Root, Files: d.Files, Bytes: d.Bytes,
			Deleted: d.Deleted, Failed: d.Failed, Reason: reason})
		for _, s := range d.SIDs {
			if s.Failed > 0 || s.Deleted > 0 {
				rows = append(rows, recycleTableRow{Drive: d.Root, SID: s.SID, Files: s.Files, Bytes: s.Bytes, Deleted: s.Deleted, Failed: s.Failed, Reason: sidReason(s)})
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
	lastSkipped         []string
	recycleLastDrives   []recycleDriveResult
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
	recycleLastDrives = results
	rows = recycleTableResult(results)
	if deleted == 0 && failed > 0 {
		err = errors.New("ملف واحد ولا حاجة اتمسح: " + strings.Join(fails, "؛ "))
	}
	return freed, deleted, failed, fails, rows, err
}

// recycleItemRun: البند نفسه على قرص النظام (C) بس — مفيش أي قرص تاني.
func recycleItemRun() (int64, int, []string, error) {
	roots := recycleRootsC()
	freed, deleted, failed, fails, rows, err := recycleEmptyDrives(roots, recycleBinEmptyRoot, recycleRemove)
	lastRecycleMu.Lock()
	allSkipped := []string{}
	for _, d := range recycleLastDrives {
		allSkipped = append(allSkipped, d.Skipped...)
	}
	lastRecycleRows, lastRecycleFails, lastRecycleDeletedN = rows, failed, deleted
	lastSkipped = allSkipped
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

// prepLine: سطر قصير يقول اتعمل takeown وicacls ولا لأ، عشان الجدول يوضح
// السبب الحقيقي للرفض مش «مفيش صلاحية» بس.
func prepLine(takeown, acls string) string {
	if takeown == "" && acls == "" {
		return ""
	}
	out := []string{}
	if takeown != "" {
		out = append(out, "takeown: "+takeown)
	}
	if acls != "" {
		out = append(out, "icacls: "+acls)
	}
	return strings.Join(out, " · ")
}

// sidReason: سبب مقروء لصف المستخدم في الجدول: نتيجة توسيع الصلاحية + سبب أول
// ملف مرفوض. «فشل 2» لوحده مش تفسير.
func sidReason(s recycleSIDCount) string {
	parts := []string{}
	if p := prepLine(s.Takeown, s.Acls); p != "" {
		parts = append(parts, p)
	}
	if s.Failed > 0 && s.Reason != "" {
		parts = append(parts, "أول سبب: "+s.Reason)
	}
	return strings.Join(parts, " · ")
}

// errSkipSlow: الملف خد أكتر من السقف الزمني، فاتخطّى بدل ما يعلّق الصف كله.
var errSkipSlow = errors.New("skip-slow")

// removeWithTimeout: بيمسح ملف بسقف زمني. لو عدّى السقف بيكمّل ويسجّله
// «اتخطى». الحذف نفسه مش بيتلغي — بس الصف ما بيستناهش.
func removeWithTimeout(remove func(string) error, p string, d time.Duration) error {
	done := make(chan error, 1)
	go func() { done <- remove(p) }()
	select {
	case err := <-done:
		return err
	case <-time.After(d):
		logEv("recycle-skip-slow", nil)
		return errSkipSlow
	}
}

// lastRecycleSkipped: أسماء الملفات اللي اتخطت في آخر تنفيذ (أسماء بس، من غير مسار).
func lastRecycleSkipped() []string {
	lastRecycleMu.Lock()
	defer lastRecycleMu.Unlock()
	return append([]string(nil), lastSkipped...)
}

// fileToRemove: مسار ملف مع حجمه، بيتجمع قبل الحذف عشان القايمة تقول الحجم
// الحقيقي بدل ما تخمّنه بعد ما الملف يختفي.
type fileToRemove struct {
	path   string
	size   int64
	sizeOK bool
}
