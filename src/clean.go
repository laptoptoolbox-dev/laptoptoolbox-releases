package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// ===== Cleanup: exactly five fixed targets. Nothing else can be deleted. =====
// Item ids are the only input. Every path is built here from system variables, never from a request.

type cleanItem struct {
	ID, Name, Note string
	Root           string // empty for special items
	MinAge         time.Duration
	Admin          bool
	WholeDir       bool // remove the folder itself (Windows.old, $WINDOWS.~BT)
	Strong         bool // extra warning text
	Special        string
}

func sysVars() (win, drive string) {
	win = os.Getenv("SystemRoot")
	drive = os.Getenv("SystemDrive")
	if drive == "" {
		drive = "C:"
	}
	return
}

func cleanItems() []cleanItem {
	win, drive := sysVars()
	return []cleanItem{
		{ID: "usertemp", Name: "ملفات مؤقتة (مجلد TEMP الخاص بك)", Note: "يحذف الملفات الأقدم من يومين فقط. وأي ملف مستخدم الآن أو أحدث يُترك.", Root: os.TempDir(), MinAge: 48 * time.Hour},
		{ID: "wintemp", Name: "ملفات مؤقتة لويندوز (Windows\\Temp)", Note: "الأقدم من يومين فقط. يحتاج تشغيلًا كمسؤول.", Root: filepath.Join(win, "Temp"), MinAge: 48 * time.Hour, Admin: true},
		{ID: "recycle", Name: "سلة المحذوفات (كل الأقراص)", Note: "ستُحذف الملفات الموجودة فيها نهائيًا ولن تعود. تأكد من أنك لا تحتاج شيئًا منها.", Special: "recycle", Strong: true},
		{ID: "swdist", Name: "كاش تحديثات ويندوز (SoftwareDistribution\\Download)", Note: "هيمسح الملفات الأقدم من ٤٨ ساعة بس، والمقفولة بتتترك، فالمساحة اللي هترجع أقل من الحجم المعروض. ويعيد ويندوز تنزيلها إن احتاجها. ويطلب صلاحية مدير.", Root: filepath.Join(win, "SoftwareDistribution", "Download"), MinAge: 48 * time.Hour, Admin: true},
		{ID: "delivopt", Name: "ملفات Delivery Optimization", Note: "كاش مشاركة التحديثات. يُحذف بأمر ويندوز الرسمي، والحجم بيتقاس قبل وبعد. ويطلب صلاحية مدير.", Special: "delivopt", Admin: true},
		{ID: "windowsold", Name: "Windows.old (نسخة ويندوز القديمة)", Note: "بعد الحذف لن تستطيع العودة إلى نسخة ويندوز القديمة. وقد يحتوي على ملفات شخصية قديمة من التثبيت السابق. ويطلب صلاحية مدير، وقد يستغرق وقتًا طويلًا.", Root: drive + `\Windows.old`, Admin: true, WholeDir: true, Strong: true},
		{ID: "bt", Name: "$WINDOWS.~BT (ملفات تحديث/تثبيت مؤقتة)", Note: "بقايا ترقية ويندوز. إن كانت هناك ترقية جارية أو معلّقة فاتركه. ويطلب صلاحية مدير.", Root: drive + `\$WINDOWS.~BT`, Admin: true, WholeDir: true, Strong: true},
	}
}

func findItem(id string) (cleanItem, bool) {
	for _, c := range cleanItems() {
		if c.ID == id {
			return c, true
		}
	}
	return cleanItem{}, false
}

// inside reports whether p is strictly inside root (no "..", no equality).
func inside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}

// rootAllowed: a final guard right before deleting. The root must be one of the fixed roots and must not be a user-data folder.
func rootAllowed(root string) bool {
	clean := filepath.Clean(root)
	if len(clean) < 6 { // a bare drive root such as C:\
		return false
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		for _, bad := range []string{"Desktop", "Documents", "Downloads", "Pictures", "Videos", "Music", "OneDrive"} {
			b := filepath.Join(home, bad)
			if strings.EqualFold(clean, b) || inside(b, clean) {
				return false
			}
		}
		if strings.EqualFold(clean, home) {
			return false
		}
	}
	if strings.Contains(strings.ToLower(clean), "onedrive") {
		return false
	}
	for _, c := range cleanItems() {
		if c.Root != "" && strings.EqualFold(filepath.Clean(c.Root), clean) {
			if c.ID == "usertemp" {
				// المسار الثابت هو %LOCALAPPDATA%\Temp. أي مسار تاني — حتى لو
				// متغيّر TEMP بيشاور عليه — بيترفض، عشان متغيّر معدّل مايودّيناش
				// لمجلد تاني خالص.
				lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
				if lad == "" {
					if up := strings.TrimSpace(os.Getenv("USERPROFILE")); up != "" {
						lad = filepath.Join(up, "AppData", "Local")
					}
				}
				if lad == "" {
					return false
				}
				want := filepath.Join(lad, "Temp")
				if !strings.EqualFold(clean, filepath.Clean(want)) {
					return false
				}
			}
			return true
		}
	}
	return false
}

var (
	delMu    sync.Mutex
	delPaths []string
)

func recordDeleted(p string) {
	delMu.Lock()
	if len(delPaths) < 5000 {
		delPaths = append(delPaths, p)
	}
	delMu.Unlock()
}

func resetDeleted() {
	delMu.Lock()
	delPaths = nil
	delMu.Unlock()
}

// writeManifest: بيسجل مسارات الملفات اللي اتمسحت في ملف، للرجوع ليه لو حصل غلط
func writeManifest(id string) (string, int) {
	delMu.Lock()
	paths := append([]string(nil), delPaths...)
	delMu.Unlock()
	m := map[string]any{"at": time.Now().Format(time.RFC3339), "item": id, "count": len(paths), "truncated": len(paths) >= 5000, "paths": paths}
	b, _ := json.MarshalIndent(m, "", " ")
	p := filepath.Join(dataDirPath(), "deleted-"+time.Now().Format("20060102-150405")+"-"+id+".json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return "", len(paths)
	}
	return p, len(paths)
}

// ageAllows: الملف قديم كفاية للمسح؟ minAge صفر يعني الكل مسموح.
// الدالة دي هي اللي بتخلي وعد «الأقدم من ٤٨ ساعة» حقيقي، مش نص في اللوحة.
func ageAllows(minAge time.Duration, now, mod time.Time) bool {
	if minAge <= 0 {
		return true
	}
	return now.Sub(mod) >= minAge
}

// cleanDir deletes files older than minAge inside root. Locked, newer, non-regular files and symlinks/junctions are left.
func cleanDir(root string, minAge time.Duration, wholeDir bool) (freed int64, left int, err error) {
	root = filepath.Clean(root)
	if !rootAllowed(root) {
		return 0, 0, os.ErrPermission
	}
	var dirs []string
	now := time.Now()
	filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			left++
			return nil
		}
		if p == root {
			return nil
		}
		if !inside(root, p) {
			return filepath.SkipDir
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular|fs.ModeDevice|fs.ModeNamedPipe|fs.ModeSocket) != 0 {
			left++
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		info, e2 := d.Info()
		if e2 != nil || !ageAllows(minAge, now, info.ModTime()) {
			left++
			return nil
		}
		if os.Remove(p) == nil {
			freed += info.Size()
			recordDeleted(p)
		} else {
			left++
		}
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		if inside(root, d) {
			os.Remove(d) // fails (and is left) if not empty
		}
	}
	return freed, left, nil
}

func hidden(name string, args ...string) error {
	c := exec.Command(name, args...)
	hideWindow(c)
	return c.Run()
}

// hiddenOut: زي hidden بس بيرجّع مخرجات الأمر كمان، عشان فشل takeown/icacls
// يتسجل بسببه الحقيقي مش «exit status 1».
func hiddenOut(name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	hideWindow(c)
	b, err := c.CombinedOutput()
	return string(b), err
}

// delivoptRoots: مكانين كاش Delivery Optimization — كاش النظام وكاش المستخدم.
func delivoptRoots() []string {
	roots := []string{}
	_, win := sysVars()
	if win != "" {
		roots = append(roots, filepath.Join(win, "ServiceProfiles", "NetworkService", "AppData", "Local", "Microsoft", "Windows", "DeliveryOptimization"))
	}
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		roots = append(roots, filepath.Join(la, "Microsoft", "Windows", "DeliveryOptimization"))
	}
	return roots
}

// delivoptSize: حجم كاش Delivery Optimization قبل/بعد التنفيذ. ok يعني القياس اتم.
func delivoptSize() (int64, bool) {
	total := int64(0)
	ok := false
	for _, r := range delivoptRoots() {
		if b, _, o := dirSize(r, 20*time.Second); o {
			total += b
			ok = true
		}
	}
	return total, ok
}

// errNothingRemoved: البند خلص والمساحة المحررة صفر — ده «مفيش حاجة اتشالت»،
// مش نجاح. كان البرنامج بيقول «تم» وهو ما مسحش حاجة.
var errNothingRemoved = errors.New("مفيش حاجة اتشالت: المساحة المحررة صفر (القياس قبل وبعد زي ما هو)")

// errFolderMissing: المجلد مش موجود أصلًا على الجهاز، فمفيش حاجة تتمسح.
var errFolderMissing = errors.New("المجلد مش موجود على الجهاز، فمفيش حاجة تتمسح")

// errCannotMeasure: القياس نفسه فشل. «مش عارف» مسموحة، «تم» مش مسموحة.
var errCannotMeasure = errors.New("مقدرتش أقيس حجم الكاش قبل وبعد، فمش هقولك اتمسح ولا لأ")

// delivoptVerdict: الحكم على بند Delivery Optimization من قياسين.
// «مش عارف» مسموحة، «تم» مش مسموحة.
func delivoptVerdict(before int64, beforeKnown bool, after int64, afterKnown bool) (int64, error) {
	if !beforeKnown || !afterKnown {
		return 0, errCannotMeasure
	}
	if before > after {
		return before - after, nil
	}
	return 0, errNothingRemoved
}

// cleanLast: نتيجة آخر تنفيذ، محفوظة على الجهاز عشان تتقرا بعد كده
// (اللوحة كانت بتعرضها وتضيع مع إعادة الرسم، والقناة مابتعرضش مسارات).
type cleanLast struct {
	OK      bool           `json:"ok"`
	Item    string         `json:"item"`
	Freed   int64          `json:"freed"`
	Deleted int            `json:"deleted"`
	Failed  int            `json:"failed"`
	Fails   int            `json:"fails_n"`
	Reasons map[string]int `json:"reasons"`
	At      string         `json:"at"`
}

func cleanLastPath() string { return filepath.Join(dataDirPath(), "clean-last.json") }

// saveCleanLast: بيحفظ الأرقام وأسباب الفشل (بعددها) من غير أي مسار.
func saveCleanLast(r cleanLast) {
	if err := os.MkdirAll(dataDirPath(), 0o700); err != nil {
		return
	}
	r.At = time.Now().Format(time.RFC3339)
	if b, err := json.Marshal(r); err == nil {
		_ = os.WriteFile(cleanLastPath(), b, 0o600)
	}
}

func readCleanLast() (cleanLast, bool) {
	b, err := os.ReadFile(cleanLastPath())
	if err != nil {
		return cleanLast{}, false
	}
	var r cleanLast
	if json.Unmarshal(b, &r) != nil {
		return cleanLast{}, false
	}
	return r, true
}

// reasonsFrom: بيحوّل أسباب الفشل لعدّاد (سبب → كام ملف)، وبيشيل أي مسار.
func reasonsFrom(fails []string) map[string]int {
	out := map[string]int{}
	for _, f := range fails {
		why := f
		if i := strings.LastIndex(f, " — "); i >= 0 {
			why = f[i+len(" — "):]
		} else if i := strings.LastIndex(f, ": "); i >= 0 {
			why = f[i+2:]
		}
		if len(why) > 120 {
			why = why[:120]
		}
		out[why]++
	}
	return out
}

// finishCleanVerdict: أي بند بيرجّع «تم» لازم يكون معاه رقم مساحة محسوب من نظام
// الملفات قبل وبعد. صفر معناه «مفيش حاجة اتشالت»، مش نجاح. ولو القياس نفسه مش
// موجود، البند مايقولش تم.
func finishCleanVerdict(ok bool, freed int64, deleted int) (bool, string, bool) {
	if !ok {
		return false, "", false
	}
	if freed == 0 && deleted == 0 {
		return false, errNothingRemoved.Error(), true
	}
	return true, "", false
}

// runItem does the real work. Called in-process (non-admin items) or in the elevated child.
func runItem(it cleanItem) (freed int64, left int, err error) {
	f, l, _, e := runItemDetail(it)
	return f, l, e
}

// runItemDetail: زي runItem بس بترجّع كمان سبب فشل كل قرص في بنود الأقراص.
func runItemDetail(it cleanItem) (freed int64, left int, fails []string, err error) {
	switch it.Special {
	case "recycle":
		return recycleItemRun()
	case "delivopt":
		// 1.3.19: كان بيرجّع نجاح دايمًا وصفر مساحة. دلوقتي بيتقاس قبل وبعد،
		// ولو ما اتشالش حاجة بنقولها صريح.
		before, known := delivoptSize()
		if _, ok := runPS2("delivopt", "", 120*time.Second); !ok {
			return 0, 0, nil, os.ErrInvalid
		}
		after, afterKnown := delivoptSize()
		freed, verr := delivoptVerdict(before, known, after, afterKnown)
		return freed, 0, nil, verr
	}
	if it.WholeDir {
		root := filepath.Clean(it.Root)
		if !rootAllowed(root) {
			return 0, 0, nil, os.ErrPermission
		}
		if _, e := os.Stat(root); e != nil {
			return 0, 0, nil, errFolderMissing
		}
		before, _, _ := dirSize(root, 60*time.Second)
		hidden("takeown.exe", "/F", root, "/R", "/A", "/D", "Y")
		hidden("icacls.exe", root, "/grant", "*S-1-5-32-544:(OI)(CI)F", "/T", "/C", "/Q")
		hidden("cmd.exe", "/C", "rd", "/s", "/q", root)
		after, _, ex := dirSize(root, 60*time.Second)
		if !ex {
			after = 0
		}
		if before > after {
			freed = before - after
		}
		if ex {
			left = 1
		}
		if freed == 0 {
			return 0, left, nil, errNothingRemoved
		}
		return freed, left, nil, nil
	}
	f, l, e := cleanDir(it.Root, it.MinAge, false)
	return f, l, nil, e
}

func init() {
	ps2["recycle"] = `$l=$env:LC_PATH; if($l -notmatch '^[A-Za-z]$'){exit 1}; Clear-RecycleBin -DriveLetter $l -Force -ErrorAction Stop; 'ok'`
	ps2["delivopt"] = `Delete-DeliveryOptimizationCache -Force -ErrorAction Stop; 'ok'`
}

// partialWhy: السبب لما القياس يتوقف قبل ما يخلص — الرقم بيبقى «على الأقل»، مش صفر.
const partialWhy = "القياس اتوقف قبل ما يخلص (المجلد كبير)، فالرقم على الأقل وليس الحجم الكامل"

var cleanMu sync.Mutex

func psq(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func registerClean(mux *http.ServeMux) {
	mux.HandleFunc("/api/clean/scan", guard(func(w http.ResponseWriter, r *http.Request) {
		logEv("clean-scan", nil)
		type row struct {
			ID, Name, Note string
			Bytes          int64
			Known, Exists  bool
			Partial        bool
			Why            string
			Detail         string
			Table          []recycleTableRow
			Admin, Strong  bool
		}
		rows := []row{}
		_, drive := sysVars()
		for _, it := range cleanItems() {
			x := row{ID: it.ID, Name: it.Name, Note: it.Note, Admin: it.Admin, Strong: it.Strong}
			switch {
			case it.Special == "recycle":
				// 1.3.19: كل الأقراص الثابتة، وكل فولدر مستخدم (SID) جوه $Recycle.Bin،
				// بنفس الطريقة اللي بنفضّي بيها بالظبط — مش قرص النظام بس.
				scans := []recycleDriveScanResult{}
				why := ""
				files := 0
				for _, r := range recycleRoots() {
					d := recycleDriveScan(r)
					scans = append(scans, d)
					x.Bytes += d.Bytes
					files += d.Files
					if d.Err == "" {
						x.Known = true
					} else if why == "" {
						why = d.Root + ": " + d.Err
					}
				}
				x.Exists = true
				x.Table = recycleTableScan(scans)
				x.Detail = recycleDrivesLine(scans) + fmt.Sprintf(" · إجمالي %d ملف", files)
				if !x.Known {
					x.Why = why
					if x.Why == "" {
						x.Why = "مقدرتش أقرا سلة المحذوفات على أي قرص"
					}
				}
			case it.Special == "delivopt":
				// 1.3.19: الحجم بقى مقروء — بنقيس مجلد الكاش نفسه.
				b, ok := delivoptSize()
				x.Bytes, x.Known, x.Exists = b, ok, true
				if !ok {
					x.Why = "مقدرتش أقرا مجلد كاش Delivery Optimization (محتاج صلاحية مدير غالبًا)"
				}
			default:
				if rootAllowed(it.Root) {
					b, part, ok := dirSize(it.Root, 25*time.Second)
					x.Bytes, x.Partial, x.Known, x.Exists = b, part, ok, ok
					if part {
						x.Why = partialWhy
					}
				} else if _, e := os.Stat(it.Root); e == nil {
					x.Exists = true
					x.Why = "الحجم مش مقروء: مسار هذا البند على الجهاز مختلف عن المسار القياسي اللي البرنامج بيقيسه ويحذفه، فمش بيلمسه"
				}
			}
			if !x.Known && x.Why == "" {
				if x.Exists {
					x.Why = "تعذّر قياس الحجم على الجهاز"
				} else {
					x.Why = "المجلد مش موجود على الجهاز، فمفيش حجم يتقاس"
				}
			}
			rows = append(rows, x)
		}
		f, t, ok := freeBytes(drive + `\`)
		out := []map[string]any{}
		paths := map[string]string{}
		for _, it := range cleanItems() {
			if it.Root != "" {
				paths[it.ID] = it.Root
			} else if it.Special == "recycle" {
				ps := []string{}
				for _, r := range recycleRoots() {
					ps = append(ps, r+`$Recycle.Bin`)
				}
				paths[it.ID] = strings.Join(ps, " · ")
			} else {
				paths[it.ID] = "(أمر ويندوز الرسمي)"
			}
		}
		for _, x := range rows {
			out = append(out, map[string]any{"id": x.ID, "name": x.Name, "note": x.Note, "bytes": x.Bytes, "known": x.Known, "exists": x.Exists, "partial": x.Partial, "why_unknown": x.Why, "detail": x.Detail, "table": x.Table, "admin": x.Admin, "strong": x.Strong, "path": paths[x.ID]})
		}
		js(w, map[string]any{"platform": runtime.GOOS, "items": out, "free": f, "total": t, "freeOk": ok})
	}))
	mux.HandleFunc("/api/clean/run", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID        string
			Confirmed bool
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in)
		it, ok := findItem(in.ID)
		if !ok || !in.Confirmed {
			js(w, map[string]any{"ok": false, "reason": "مرفوض: تلزم موافقة صريحة، ويجب أن يكون البند واحدًا من البنود المحددة فقط."})
			return
		}
		if it.Admin && adminRefuseUnknown() {
			_, _, why := elevState()
			logEv("clean-admin-unknown", map[string]any{"item": it.ID})
			js(w, map[string]any{"ok": false, "needAdmin": true, "elevUnknown": true, "item": it.ID,
				"why":         "مش قادر أتأكد من صلاحية البرنامج (" + why + ")، فمش هعدّي بند محتاج مدير على أمل إنه ينجح.",
				"instruction": "اضغط زرار «شغّلني كمسؤول» في اللوحة (تشغيل كمسؤول)، وبعدها ارجع جرّب البند تاني."})
			return
		}
		if it.Admin && !isElevated() {
			// مفيش رفع صلاحيات جوه البرنامج خالص: المستخدم هو اللي بيعيد تشغيله كمسؤول.
			js(w, map[string]any{"ok": false, "needAdmin": true, "item": it.ID,
				"why":         "هذا البند يحتاج صلاحية مدير، والبرنامج لا يعمل كمسؤول.",
				"instruction": "اضغط زرار «شغّلني كمسؤول» في اللوحة (تشغيل كمسؤول)، وبعدها ارجع للبند ده ونفّذه."})
			return
		}
		if runtime.GOOS != "windows" {
			js(w, map[string]any{"ok": false, "reason": "التنظيف يعمل على ويندوز فقط."})
			return
		}
		// 1.3.24: نفس الدالة اللي النسخة المرفوعة بتنفّذ بيها البند المعلّق.
		js(w, runCleanItem(it))
	}))
	// 1.3.24: المستخدم وافق على بند وفشل بسبب صلاحية، فطلب رفعه. البند بيتحفظ
	// قبل الرفع، والنسخة المرفوعة بتنفّذه مرة واحدة بعد ما تقوم.
	mux.HandleFunc("/api/clean/elevate-retry", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in)
		it, ok := findItem(in.ID)
		if !ok {
			jerr(w, http.StatusBadRequest, "البند مش من البنود المحددة.")
			return
		}
		if elevBool() {
			js(w, map[string]any{"ok": true, "already": true})
			return
		}
		saveCleanPending(it.ID)
		logEv("clean-elevate-retry", map[string]any{"item": it.ID})
		if err := elevateSelf(); err != nil {
			clearCleanPending()
			js(w, map[string]any{"ok": false, "why": err.Error()})
			return
		}
		js(w, map[string]any{"ok": true, "item": it.ID})
	}))
	// نتيجة آخر تنفيذ كاملة (بعد الرفع مثلًا) — اللوحة بتقراها.
	mux.HandleFunc("/api/clean/lastfull", guard(func(w http.ResponseWriter, r *http.Request) {
		if out, ok := readCleanLastFull(); ok {
			js(w, out)
			return
		}
		js(w, map[string]any{"none": true})
	}))
}

// ===== 1.3.24: نتيجة التنفيذ الكاملة، البند المعلّق بعد الرفع، وحكم «محتاج مدير» =====

// cleanRunOut: نتيجة تنفيذ بند واحد. نفس الشكل بيرجع للوحة وبينحفظ للنسخة المرفوعة.
type cleanRunOut struct {
	OK         bool              `json:"ok"`
	Item       string            `json:"item"`
	At         string            `json:"at"`
	Auto       bool              `json:"auto,omitempty"`
	Freed      int64             `json:"freed"`
	Left       int               `json:"left"`
	Deleted    int               `json:"deleted"`
	Failed     int               `json:"failed"`
	Fails      []string          `json:"fails"`
	Reason     string            `json:"reason"`
	NotExists  bool              `json:"notExists"`
	Nothing    bool              `json:"nothing"`
	FreeBefore int64             `json:"freeBefore"`
	FreeAfter  int64             `json:"freeAfter"`
	Manifest   string            `json:"manifest"`
	Table      []recycleTableRow `json:"table"`
	NeedAdmin  bool              `json:"needAdmin"`
}

// needAdminFromFails: أي فشل سببه صلاحية معناه إن البند محتاج صلاحية مدير،
// والرسالة لازم تقولها وتقترح زرار الرفع بدل ما تسيب المستخدم يفهم لوحده.
func needAdminFromFails(fails []string) bool {
	for _, f := range fails {
		if strings.Contains(f, "صلاحية") || strings.Contains(f, "محتاج مدير") {
			return true
		}
	}
	return false
}

// runCleanItem: تنفيذ بند واحد بالضبط — نفس المسار للوحة وللنسخة المرفوعة.
func runCleanItem(it cleanItem) cleanRunOut {
	out := cleanRunOut{Item: it.ID, At: time.Now().Format(time.RFC3339), Fails: []string{}}
	if !cleanMu.TryLock() {
		out.Reason = "هناك عملية تنظيف جارية."
		return out
	}
	defer cleanMu.Unlock()
	_, drive := sysVars()
	before, _, _ := freeBytes(drive + `\`)
	out.FreeBefore = before
	logEv("clean-start", map[string]any{"item": it.ID, "freeBefore": before})
	resetDeleted()
	f, l, fl, e := runItemDetail(it)
	out.OK, out.Freed, out.Left, out.Fails = e == nil, f, l, fl
	if e != nil {
		out.Reason = e.Error()
	}
	if errors.Is(e, errFolderMissing) {
		out.NotExists = true
	}
	out.Manifest, out.Deleted = writeManifest(it.ID)
	if it.Special == "recycle" {
		if d := lastRecycleDeleted(); d > out.Deleted {
			out.Deleted = d
		}
	}
	after, _, _ := freeBytes(drive + `\`)
	out.FreeAfter = after
	logEv("clean-done", map[string]any{"item": it.ID, "ok": out.OK, "freed": out.Freed, "left": out.Left, "freeAfter": after})
	out.Table, out.Failed = lastRecycleTable()
	if out.OK {
		var verdict string
		out.OK, verdict, out.Nothing = finishCleanVerdict(out.OK, out.Freed, out.Deleted)
		if verdict != "" {
			out.Reason = verdict
		}
	}
	out.NeedAdmin = needAdminFromFails(out.Fails)
	saveCleanLast(cleanLast{OK: out.OK, Item: it.ID, Freed: out.Freed, Deleted: out.Deleted, Failed: out.Failed, Fails: len(out.Fails), Reasons: reasonsFrom(out.Fails)})
	saveCleanLastFull(out)
	return out
}

// cleanLastFullPath: نتيجة آخر تنفيذ كاملة، عشان اللوحة تعرضها بعد إعادة التشغيل.
func cleanLastFullPath() string { return filepath.Join(dataDirPath(), "clean-last-full.json") }

func saveCleanLastFull(r cleanRunOut) {
	if err := os.MkdirAll(dataDirPath(), 0o700); err != nil {
		return
	}
	if b, err := json.Marshal(r); err == nil {
		_ = os.WriteFile(cleanLastFullPath(), b, 0o600)
	}
}

func readCleanLastFull() (cleanRunOut, bool) {
	b, err := os.ReadFile(cleanLastFullPath())
	if err != nil {
		return cleanRunOut{}, false
	}
	var r cleanRunOut
	if json.Unmarshal(b, &r) != nil {
		return cleanRunOut{}, false
	}
	return r, true
}

// cleanPending: البند اللي المستخدم وافق عليه وطلب رفعه. بيتحفظ قبل الرفع،
// والنسخة المرفوعة بتنفّذه مرة واحدة بس، وبعد ١٥ دقيقة يعتبر لاغي.
type cleanPending struct {
	Item string `json:"item"`
	At   string `json:"at"`
}

func cleanPendingPath() string { return filepath.Join(dataDirPath(), "clean-pending.json") }

func saveCleanPending(item string) {
	if err := os.MkdirAll(dataDirPath(), 0o700); err != nil {
		return
	}
	b, _ := json.Marshal(cleanPending{Item: item, At: time.Now().Format(time.RFC3339)})
	_ = os.WriteFile(cleanPendingPath(), b, 0o600)
}

func clearCleanPending() { _ = os.Remove(cleanPendingPath()) }

// takeCleanPending: بيقرا البند المعلّق ويمسح الملف فورًا، عشان يتنفّذ مرة واحدة
// بالظبط حتى لو النسخة المرفوعة قامت كذا مرة.
func takeCleanPending(maxAge time.Duration) (string, bool) {
	b, err := os.ReadFile(cleanPendingPath())
	if err != nil {
		return "", false
	}
	clearCleanPending()
	var p cleanPending
	if json.Unmarshal(b, &p) != nil || p.Item == "" {
		return "", false
	}
	ts, terr := time.Parse(time.RFC3339, p.At)
	if terr != nil || time.Since(ts) > maxAge {
		logEv("clean-pending-stale", nil)
		return "", false
	}
	return p.Item, true
}

// autoRunPendingClean: النسخة اللي قامت بعد رفع الصلاحية بتنفّذ البند اللي
// المستخدم وافق عليه قبل الرفع، وتكتب النتيجة اللي اللوحة بتقراها.
func autoRunPendingClean() {
	if !isElevated() {
		return
	}
	id, ok := takeCleanPending(15 * time.Minute)
	if !ok {
		return
	}
	it, found := findItem(id)
	if !found {
		logEv("clean-auto-unknown-item", nil)
		return
	}
	time.Sleep(1200 * time.Millisecond) // اللوحة تفتح الأول
	out := runCleanItem(it)
	out.Auto = true
	saveCleanLastFull(out)
	logEv("clean-auto-done", map[string]any{"item": id, "ok": out.OK, "deleted": out.Deleted, "failed": out.Failed})
}
