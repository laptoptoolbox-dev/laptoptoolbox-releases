package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
		{ID: "usertemp", Name: "ملفات مؤقتة (مجلد TEMP الخاص بك)", Note: "بيمسح كل الملفات المؤقتة، مفيش شرط عمر. الملف المفتوح دلوقتي بيتخطى وبيتسجل باسمه وسببه.", Root: os.TempDir()},
		{ID: "wintemp", Name: "ملفات مؤقتة لويندوز (Windows\\Temp)", Note: "بيمسح كل الملفات المؤقتة، مفيش شرط عمر. الملف المفتوح بيتخطى وبيتسجل. يحتاج تشغيلًا كمسؤول.", Root: filepath.Join(win, "Temp"), Admin: true},
		{ID: "recycle", Name: "سلة المحذوفات على " + sysDriveLetter(), Note: "ستُحذف الملفات الموجودة في سلة المحذوفات على قرص النظام (" + sysDriveLetter() + ") نهائيًا ولن تعود. تأكد من أنك لا تحتاج شيئًا منها. مفيش أي لمس لسلة أي قرص تاني.", Special: "recycle", Strong: true},
		{ID: "swdist", Name: "كاش تحديثات ويندوز (SoftwareDistribution\\Download)", Note: "بيمسح كل ملفات الكاش، مفيش شرط عمر. الملف المستخدم بيتخطى وبيتسجل. ويندوز بيعيد تنزيل اللي يحتاجه. ويطلب صلاحية مدير.", Root: filepath.Join(win, "SoftwareDistribution", "Download"), Admin: true},
		{ID: "delivopt", Name: "ملفات Delivery Optimization", Note: "كاش مشاركة التحديثات. يُحذف بأمر ويندوز الرسمي، والمساحة اللي رجعت بتتقاس بالفرق في فاضي القرص حوالين الأمر. ويطلب صلاحية مدير.", Special: "delivopt", Admin: true},
		{ID: "windowsold", Name: "Windows.old (نسخة ويندوز القديمة)", Note: "بعد الحذف لن تستطيع العودة إلى نسخة ويندوز القديمة. وقد يحتوي على ملفات شخصية قديمة من التثبيت السابق. ويطلب صلاحية مدير، وقد يستغرق وقتًا طويلًا.", Root: drive + `\Windows.old`, Admin: true, WholeDir: true, Strong: true},
		{ID: "bt", Name: "$WINDOWS.~BT (ملفات تحديث/تثبيت مؤقتة)", Note: "بقايا ترقية ويندوز. إن كانت هناك ترقية جارية أو معلّقة فاتركه. ويطلب صلاحية مدير.", Root: drive + `\$WINDOWS.~BT`, Admin: true, WholeDir: true, Strong: true},
		// 1.4.6: بند نهائي لوحده، بره دفعة التنظيف العامة: مفيش رجوع، وإصلاح أوفيس
		// بعد كده ممكن يطلب مصدر التثبيت.
		{ID: "msocache", Name: "كاش مثبّت أوفيس (MSOCache)", Note: "مجلد إصلاح أوفيس. لو اتمسح، أي إصلاح أو تحديث لأوفيس بعد كده ممكن يطلب مصدر التثبيت (فلاشة أو ملف ISO). الحذف نهائي ومفيش رجوع من البرنامج، ويطلب صلاحية مدير.", Root: drive + `\MSOCache`, Admin: true, WholeDir: true, Strong: true},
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
// tempPathSafe: هل مسار المؤقتات الفعلي آمن للحذف منه؟
func tempPathSafe(p string) bool {
	clean := filepath.Clean(p)
	if len(clean) < 6 {
		return false
	}
	// مسار بشكل C:\Temp أو C:\ = مستوى واحد تحت القرص، مرفوض على أي نظام.
	if len(clean) == 3 || (len(clean) > 3 && clean[1] == ':' && !strings.ContainsAny(clean[3:], `\/`)) {
		return false
	}
	vol := filepath.VolumeName(clean)
	rest := strings.Trim(strings.TrimPrefix(clean, vol), `\/`)
	// لازم يكون أعمق من مستوى واحد تحت القرص: C:\ مرفوض، C:\Temp مرفوض (مستوى واحد)،
	// C:\Users مرفوض — المقبول زي C:\Users\x\AppData\Local\Temp.
	if rest == "" || !strings.ContainsAny(rest, `\/`) {
		return false
	}
	low := strings.ToLower(clean)
	for _, bad := range []string{"desktop", "documents", "downloads", "pictures", "videos", "music", "onedrive"} {
		if strings.Contains(low, bad) {
			return false
		}
	}
	for _, env := range []string{"SystemRoot", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "ProgramFiles", "ProgramFiles(x86)", "ProgramData", "windir"} {
		v := strings.TrimSpace(os.Getenv(env))
		if v != "" && strings.EqualFold(filepath.Clean(v), clean) {
			return false
		}
	}
	return true
}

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
				// 1.3.32: بنستخدم مسار TEMP الفعلي على الجهاز، مش المسار القياسي،
				// عشان البند يتقاس ويتحذف فعلًا لو المستخدم حاطط مؤقتاته في مكان تاني.
				// بس بشرط الأمان: مسار عميق (مش جذر قرص ولا مجلد مباشر تحت القرص)،
				// ومش جوه سطح المكتب/المستندات/التنزيلات/الصور/الفيديو/الموسيقى/OneDrive،
				// ومش نفسه مجلد نظام أو مجلد بروفايل.
				return tempPathSafe(clean)
			}
			return true
		}
	}
	return false
}

var (
	delMu    sync.Mutex
	delPaths []string
	// delTotal: العدد الحقيقي لكل ملف اتمسح. السجل بيتقفل عند ٥٠٠٠ مسار للأمان
	// والحجم، لكن العدد اللي بيطلع للمستخدم مايتقفلش — كان بياخد طول السجل
	// فيقول ٥٠٠٠ وهو مسح ٢٠٠٠٠ (عيب رفضته الجودة في 1.3.26).
	delTotal int64
)

// delLogCap: أقصى عدد مسارات بيتسجل في الملف. العدد المنفّذ مش مربوط بيه.
const delLogCap = 5000

func recordDeleted(p string) {
	delMu.Lock()
	delTotal++
	if len(delPaths) < delLogCap {
		delPaths = append(delPaths, p)
	}
	delMu.Unlock()
}

func resetDeleted() {
	delMu.Lock()
	delPaths = nil
	delTotal = 0
	delMu.Unlock()
}

// writeManifest: بيسجل مسارات الملفات اللي اتمسحت في ملف (لحد delLogCap مسار)،
// وبيرجّع العدد الحقيقي للملفات اللي اتمسحت — مش طول السجل.
func writeManifest(id string) (string, int, int, bool) {
	delMu.Lock()
	paths := append([]string(nil), delPaths...)
	total := delTotal
	delMu.Unlock()
	truncated := total > int64(len(paths))
	m := map[string]any{"at": time.Now().Format(time.RFC3339), "item": id,
		"count": total, "logged": len(paths), "truncated": truncated, "paths": paths}
	b, _ := json.MarshalIndent(m, "", " ")
	p := filepath.Join(dataDirPath(), "deleted-"+time.Now().Format("20060102-150405")+"-"+id+".json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return "", int(total), len(paths), truncated
	}
	return p, int(total), len(paths), truncated
}

// ageAllows: الملف قديم كفاية للمسح؟ minAge صفر يعني الكل مسموح.
// 1.4.58: مفيش شرط عمر في البنود؛ الدالة فضلت للتوافق وللاختبارات.
func ageAllows(minAge time.Duration, now, mod time.Time) bool {
	if minAge <= 0 {
		return true
	}
	return now.Sub(mod) >= minAge
}

// مجمّع أسباب التخطي: كل ملف اتخطى بيتسجل بسببه، وبيطلع في قايمة الفشل
// (وبالتالي في أسباب التخطي اللي المستخدم بيشوفها). 1.4.58.
var (
	skipMu sync.Mutex
	skips  []string
)

func skipReset() {
	skipMu.Lock()
	skips = nil
	skipMu.Unlock()
}

func skipNote(why string) {
	skipMu.Lock()
	if len(skips) < delLogCap {
		skips = append(skips, why)
	}
	skipMu.Unlock()
}

func skipTake() []string {
	skipMu.Lock()
	defer skipMu.Unlock()
	out := skips
	skips = nil
	return out
}

// inAppDir: هل المسار جوه مجلدات البرنامج نفسه؟ (1.4.58)
func inAppDir(p string) bool {
	low := strings.ToLower(filepath.Clean(p))
	for _, r := range []string{lcuDir(), dataDirPath()} {
		if r == "" {
			continue
		}
		rl := strings.ToLower(filepath.Clean(r))
		if rl == "." || rl == "" {
			continue
		}
		if low == rl || strings.HasPrefix(low, rl+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// inProgramDir: هل المسار جوه مجلد برامج أو مجلد نظام؟ (1.4.58)
func inProgramDir(p string) bool {
	low := strings.ToLower(filepath.Clean(p))
	roots := []string{}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		roots = append(roots, pf)
	}
	if pf := os.Getenv("ProgramFiles(x86)"); pf != "" {
		roots = append(roots, pf)
	}
	if pd := os.Getenv("ProgramData"); pd != "" {
		roots = append(roots, pd)
	}
	if sr := os.Getenv("SystemRoot"); sr != "" {
		roots = append(roots, sr)
	}
	for _, r := range roots {
		rl := strings.ToLower(filepath.Clean(r))
		if rl == "" {
			continue
		}
		if low == rl || strings.HasPrefix(low, rl+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// cleanSkipWhy: سبب التخطي بالعربي، من غير أي مسار في النص.
func cleanSkipWhy(err error) string {
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "being used by another process"),
		strings.Contains(s, "sharing violation"),
		strings.Contains(s, "in use"):
		return "الملف مستخدم دلوقتي"
	case strings.Contains(s, "access is denied"), os.IsPermission(err):
		return "محتاج صلاحية"
	case strings.Contains(s, "directory is not empty"):
		return "المجلد فيه ملفات مستخدمة"
	default:
		return "الحذف فشل: " + firstN(scrubOut(err.Error()), 80)
	}
}

// cleanDir deletes files older than minAge inside root. Locked, newer, non-regular files and symlinks/junctions are left.
func cleanDir(root string, minAge time.Duration, wholeDir bool) (freed int64, left int, err error) {
	root = filepath.Clean(root)
	if !rootAllowed(root) {
		return 0, 0, os.ErrPermission
	}
	var dirs []string
	now := time.Now()
	// 1.3.26: العدّاد لكل بنود التنظيف، مش للسلة بس. بنعدّ الملفات المرشحة
	// الأول عشان الشاشة تعرف «كام من كام»، وبعدين بنعدّ اللي بيتعالج واحد واحد.
	progSetTotal(countEligibleFiles(root, minAge, now))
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
		// 1.3.26: الإلغاء بيتحقق في وقت التنفيذ لكل بند. لو اتحقق هنا بنعلّم
		// إن الوقفة حصلت فعلًا، والنتيجة بعدها تقول «اتلغى» وهي صادقة.
		if progCancelRequested() {
			progMarkCancel()
			return fs.SkipAll
		}
		// 1.4.58 (مراجعة QA): مجلدات البرامج والنظام مش بنلمسها — حتى لو
		// حد حط مؤقتاته جوّاها.
		// 1.4.58 (مراجعة QA): مجلد البرنامج نفسه (تنزيل التحديث/بيانات البرنامج)
		// مش بنلمسه — التنزيل بيفتح ملفاته بمشاركة، وفحص القفل مابيشوفهاش.
		if inAppDir(p) {
			left++
			addCleanRow(p, info.Size(), true, rowFailed, "مجلد البرنامج نفسه — مش بنلمسه")
			skipNote("مجلد البرنامج نفسه — مش بنلمسه")
			progAdd(1)
			return nil
		}
		if inProgramDir(p) {
			left++
			addCleanRow(p, info.Size(), true, rowFailed, "مجلد برنامج/نظام — مش بنلمسه")
			skipNote("مجلد برنامج/نظام — مش بنلمسه")
			progAdd(1)
			return nil
		}
		// والملف المفتوح بيتعرف قبل المحاولة، ويتسجل باسمه وسببه.
		if fileInUse(p) {
			left++
			addCleanRow(p, info.Size(), true, rowFailed, "الملف مستخدم دلوقتي")
			skipNote("الملف مستخدم دلوقتي")
			progAdd(1)
			return nil
		}
		progSetFile(filepath.Base(p))
		if rerr := os.Remove(p); rerr == nil {
			freed += info.Size()
			recordDeleted(p)
			addCleanRow(p, info.Size(), true, rowDeleted, "")
		} else {
			left++
			// 1.4.57 (طلب سبكي): الملف المستخدم بيتخطى وبيتسجل باسمه وسببه،
			// بدل «فشل» مبهم أو تخطّي صامت.
			addCleanRow(p, info.Size(), true, rowFailed, cleanSkipWhy(rerr))
			skipNote(cleanSkipWhy(rerr))
		}
		progAdd(1)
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

// countEligibleFiles: كام ملف في الشجرة دي مرشح للحذف فعلًا (نفس شروط cleanDir).
// عدّ قراءة بس، بيتعمل قبل التنفيذ عشان العدّاد يبقى «X من Y» من الأول.
func countEligibleFiles(root string, minAge time.Duration, now time.Time) int {
	n := 0
	filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
		if e != nil || p == root {
			return nil
		}
		if !inside(root, p) {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular|fs.ModeDevice|fs.ModeNamedPipe|fs.ModeSocket) != 0 {
			return nil
		}
		if info, e2 := d.Info(); e2 == nil && ageAllows(minAge, now, info.ModTime()) {
			n++
		}
		return nil
	})
	return n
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

// 1.3.32: البنود الكبيرة بتاخد سقف أطول — Windows.old ممكن يوصل جيجابايتات،
// وسقف ٢٥ ثانية كان بيوقف القياس ويخلي الرقم ناقص.
const (
	cleanCapDefault = 25 * time.Second
	cleanCapBig     = 60 * time.Second
)

func cleanItemCap(it cleanItem) time.Duration {
	switch it.ID {
	case "windowsold", "bt", "delivopt":
		return cleanCapBig
	}
	return cleanCapDefault
}

// scanWhyUnknown: سبب عدم القياس، بيفرّق بين «محتاج صلاحية» و«مش موجود» و«تعذّر».
func scanWhyUnknown(it cleanItem, exists bool) string {
	if !exists {
		return "المجلد مش موجود على الجهاز، فمفيش حجم يتقاس"
	}
	if it.Admin {
		return "مش مقروء — البند ده محتاج جلسة صلاحية عشان يتقاس"
	}
	return "تعذّر قياس الحجم على الجهاز"
}

// delivoptSize: حجم كاش Delivery Optimization قبل/بعد التنفيذ. ok يعني القياس اتم.
func delivoptSize() (int64, bool) {
	total := int64(0)
	ok := false
	for _, r := range delivoptRoots() {
		if b, _, o := dirSize(r, cleanCapBig); o {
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
	// 1.3.57: دفعة من القناة بتتسجل بندًا بند. قبل كده القناة ما كانتش
	// بتكتب السجل خالص، فـ«آخر تنفيذ» كان بيفضل بيقول حاجة قديمة.
	Batch []cleanLastItem `json:"batch,omitempty"`
}

// cleanLastItem: بند واحد جوه دفعة تنظيف.
type cleanLastItem struct {
	Item    string `json:"item"`
	Name    string `json:"name"`
	Freed   int64  `json:"freed"`
	OK      bool   `json:"ok"`
	Deleted int    `json:"deleted"`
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
	skipReset()
	defer func() { fails = append(fails, skipTake()...) }()
	switch it.Special {
	case "recycle":
		return recycleItemRun()
	case "delivopt":
		// 1.3.19: كان بيرجّع نجاح دايمًا وصفر مساحة. دلوقتي بيتقاس قبل وبعد،
		// ولو ما اتشالش حاجة بنقولها صريح.
		progSetFolder("DeliveryOptimization")
		before, known := delivoptSize()
		_, drive := sysVars()
		freeBefore, _, _ := freeBytes(drive + `\`)
		if _, ok := runPS2("delivopt", "", 120*time.Second); !ok {
			return 0, 0, nil, os.ErrInvalid
		}
		after, afterKnown := delivoptSize()
		if known && afterKnown {
			freed, verr := delivoptVerdict(before, known, after, afterKnown)
			return freed, 0, nil, verr
		}
		// 1.4.60 (ملاحظة main): مجلد كاش النظام ملك NetworkService ومابيتقريش
		// حتى والبرنامج مسؤول، فالبند كان بيقول «مقدرتش أقيس» كل مرة — ضجيج.
		// القياس اللي بيفضل صادق: الفرق في فاضي القرص حوالين أمر ويندوز الرسمي.
		freeAfter, _, _ := freeBytes(drive + `\`)
		if freeAfter > freeBefore {
			return freeAfter - freeBefore, 0, nil, nil
		}
		return 0, 0, nil, errNothingRemoved
	}
	if it.WholeDir {
		root := filepath.Clean(it.Root)
		if !rootAllowed(root) {
			return 0, 0, nil, os.ErrPermission
		}
		if _, e := os.Stat(root); e != nil {
			return 0, 0, nil, errFolderMissing
		}
		// 1.3.26: بند الفولدر الكامل بيتشال بأمر واحد (rd /s /q)، فمفيش عدّاد
		// ملف ملف. بنعرض اسم الفولدر والوقت اللي فات بدل ما نخترع عدّاد كاذب.
		progSetFolder(filepath.Base(root))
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

// 1.4.58: مفيش قفل خاص بالتنظيف — القفل بقى على المورد في reslock.go.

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
				// 1.4.77: قرص النظام بس، وكل فولدر مستخدم (SID) جوه $Recycle.Bin،
				// بنفس الطريقة اللي بنفضّي بيها بالظبط — مش قرص النظام بس.
				scans := []recycleDriveScanResult{}
				why := ""
				files := 0
				for _, r := range recycleRootsC() {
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
					b, part, ok := dirSize(it.Root, cleanItemCap(it))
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
				x.Why = scanWhyUnknown(it, x.Exists)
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
				for _, r := range recycleRootsC() {
					ps = append(ps, r+`$Recycle.Bin`)
				}
				paths[it.ID] = strings.Join(ps, " · ")
			} else {
				paths[it.ID] = "(أمر ويندوز الرسمي)"
			}
		}
		// 1.3.34: اللوحة كانت بتقرا applies/why_not ومش لاقياهم في الحمولة، فكل صف
		// كان بيقول «لا» والعدّاد «٠ قابل للتنفيذ» على أي جهاز. الحمولة بقت بنفس
		// حساب مسار القناة بالظبط: cleanCanApply.
		elev := opsElevated()
		appliesN := 0
		for _, x := range rows {
			can, whyNot := false, ""
			if it, ok := findItem(x.ID); ok {
				can, whyNot = cleanCanApply(it, elev)
			}
			if can {
				appliesN++
			}
			out = append(out, map[string]any{"id": x.ID, "name": x.Name, "note": x.Note, "bytes": x.Bytes, "known": x.Known, "exists": x.Exists, "partial": x.Partial, "why_unknown": x.Why, "detail": x.Detail, "table": x.Table, "admin": x.Admin, "strong": x.Strong, "path": paths[x.ID], "applies": can, "why_not": whyNot})
		}
		js(w, map[string]any{"platform": runtime.GOOS, "items": out, "n": len(out), "applies": appliesN, "free": f, "total": t, "freeOk": ok})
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
			// 1.3.28: لو فيه جلسة مساعدة مرفوعة شغالة، البند بيتنفّذ فيها — واللوحة
			// نفسها تفضل غير مرفوعة. الجلسة بتتحقق من توقيع الأمر قبل أي تنفيذ.
			if info, ok := readHelperInfo(); ok && helperLive(info, time.Now()) {
				key, kok := pendingKey()
				if !kok {
					js(w, map[string]any{"ok": false, "why": "مفتاح التوقيع المحلي مش متاح، فمش هبعت أمر للجلسة."})
					return
				}
				res, err := helperRunItem(info, key, it.ID, time.Now())
				if err != nil {
					logEv("clean-via-helper-fail", map[string]any{"item": it.ID, "why": err.Error()})
					js(w, map[string]any{"ok": false, "needAdmin": true, "item": it.ID,
						"why":         "الجلسة المرفوعة رفضت الأمر أو مش متاحة: " + errWhy(err),
						"instruction": "افتح جلسة صلاحية جديدة من زرار «شغّلني كمسؤول»، وبعدها جرّب البند تاني."})
					return
				}
				logEv("clean-via-helper", map[string]any{"item": it.ID})
				js(w, map[string]any{"ok": true, "started": true, "viaHelper": true, "item": it.ID,
					"id": res["id"], "msg": "بدأت العملية في جلسة الصلاحية المرفوعة. البرنامج نفسه لسه غير مرفوع."})
				return
			}
			js(w, map[string]any{"ok": false, "needAdmin": true, "item": it.ID,
				"why":         "هذا البند يحتاج صلاحية مدير، والبرنامج لا يعمل كمسؤول.",
				"instruction": "اضغط زرار «شغّلني كمسؤول» في اللوحة (تشغيل كمسؤول)، وبعدها ارجع للبند ده ونفّذه."})
			return
		}
		if runtime.GOOS != "windows" {
			js(w, map[string]any{"ok": false, "reason": "التنظيف يعمل على ويندوز فقط."})
			return
		}
		// 1.3.25: الطلب بيرجّع فورًا بمعرّف العملية، واللوحة بتسأل عن حالتها.
		j := startCleanJob(it)
		js(w, map[string]any{"ok": true, "started": true, "id": j.ID, "item": it.ID})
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
		// 1.4.32: مفيش فتح نسخة مرفوعة تانية. البرنامج نفسه مرفوع من أول لحظة،
		// فلو البند محتاج مدير بيتنفّذ هنا على طول؛ ولو الصلاحية مش موجودة
		// (حالة مش المفروض تحصل) بنقول السبب بدل ما نفتح نسخة تقفل بصمت.
		logEv("clean-elevate-retry-noop", map[string]any{"item": it.ID, "elevated": elevBool()})
		js(w, map[string]any{"ok": false, "already": false, "noSpawn": true,
			"why": "البرنامج بيفتح مسؤول من أول ما تشغّله، فمفيش نسخة تانية بتتفتح. اقفل البرنامج وافتحه تاني وجرّب البند."})
	}))
	// 1.3.25: إلغاء العملية — بيوقف عند أقرب ملف وبيقول اتمسح كام.
	mux.HandleFunc("/api/clean/cancel", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		cleanCancel.Store(true)
		logEv("clean-cancel", nil)
		js(w, map[string]any{"ok": true, "cancel": true})
	}))
	// 1.3.25: حالة العملية بالمعرّف — الشاشة بتكمّل من غير ما تبدأ من الأول.
	mux.HandleFunc("/api/clean/job", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, jobSnapshot())
	}))
	// 1.3.25: تقدّم التنفيذ — اللوحة بتعرض منه عدد الملفات اللي خلصت.
	mux.HandleFunc("/api/clean/progress", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, progSnapshot())
	}))
	// نتيجة آخر تنفيذ كاملة (بعد الرفع مثلًا) — اللوحة بتقراها.
	mux.HandleFunc("/api/clean/lastfull", guard(func(w http.ResponseWriter, r *http.Request) {
		if out, ok := readCleanLastFull(); ok {
			js(w, out)
			return
		}
		js(w, map[string]any{"none": true})
	}))
	// 1.3.30: قايمة الملفات — إيه اللي اتمسح وإيه اللي متمسحش، بالحجم والسبب.
	// بتتقرا من القرص، فبتفضل موجودة بعد إغلاق البرنامج.
	mux.HandleFunc("/api/clean/results", guard(func(w http.ResponseWriter, r *http.Request) {
		f, ok := loadCleanRows()
		if !ok {
			js(w, map[string]any{"ok": false, "none": true,
				"why": "مفيش قايمة محفوظة لسه. نفّذ بند تنظيف الأول وبعدها القايمة هتظهر هنا."})
			return
		}
		js(w, map[string]any{"ok": true, "at": f.At, "item": f.Item, "itemName": f.ItemName,
			"counts": f.Counts, "total": f.Total, "logged": f.Logged, "truncated": f.Truncated,
			"summary": cleanRowsSummary(f), "rows": f.Rows})
	}))
	// زرار «احفظ القايمة»: ملف CSV على سطح المكتب يتفتح بدبل كليك.
	mux.HandleFunc("/api/clean/save-list", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		f, ok := loadCleanRows()
		if !ok || len(f.Rows) == 0 {
			js(w, map[string]any{"ok": false, "why": "مفيش قايمة تتحفظ. نفّذ بند تنظيف الأول."})
			return
		}
		p, err := saveRowsCSV(f)
		if err != nil {
			logEv("clean-save-list-fail", map[string]any{"why": err.Error()})
			js(w, map[string]any{"ok": false, "why": "مقدرتش أكتب الملف: " + errWhy(err)})
			return
		}
		logEv("clean-save-list", map[string]any{"path": p, "rows": len(f.Rows)})
		js(w, map[string]any{"ok": true, "path": p, "rows": len(f.Rows),
			"msg": "اتحفظت القايمة: " + p + " — تقدر تفتحها بدبل كليك."})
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
	Cancelled  bool              `json:"cancelled,omitempty"`
	Skipped    []string          `json:"skipped,omitempty"`
	// 1.3.28: السجل بيتقفل عند ٥٠٠٠ مسار، والعدد المنفّذ مش مربوط بيه. الحقلين
	// دول بيقولوا للمستخدم بالظبط كام اسم اتسجل وكام اتمسح فعلًا.
	Logged       int  `json:"logged,omitempty"`
	LogTruncated bool `json:"logTruncated,omitempty"`
	// 1.3.30: قايمة الملفات بحالتها وسببها.
	// 1.3.31: البنود اللي بتتشال كوحدة واحدة (Windows.old و~BT وDelivery Optimization)
	// مالهاش قايمة ملفات، فلازم الواجهة تعرف ده من السيرفر بدل ما تستنتجه من صفر صفوف.
	Unit          bool   `json:"unit,omitempty"`
	RowsPath      string `json:"rowsPath,omitempty"`
	RowsTotal     int    `json:"rowsTotal,omitempty"`
	RowsLogged    int    `json:"rowsLogged,omitempty"`
	RowsTruncated bool   `json:"rowsTruncated,omitempty"`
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

// ===== 1.3.25: تقدّم التنفيذ =====

var (
	progMu      sync.Mutex
	progRunning bool
	progItem    string
	progDone    int
	progTotal   int
	progFolder  string
	progFile    string
	progSkipped int
	cleanCancel atomic.Bool
	// progCancelHit: بيتعلّم بس لما الإلغاء يوقف حلقة تنفيذ فعلًا. النتيجة
	// بتقرا ده مش العلم العام، عشان «اتلغى» تطلع لما الحذف يوقف بجد.
	progCancelHit atomic.Bool
)

func progStart(item string) {
	cleanCancel.Store(false)
	progCancelHit.Store(false)
	progMu.Lock()
	progRunning, progItem, progDone, progTotal, progFolder, progFile, progSkipped = true, item, 0, 0, "", "", 0
	progMu.Unlock()
}
func progStop() {
	progMu.Lock()
	progRunning, progFolder = false, ""
	progMu.Unlock()
}
func progSetTotal(n int) {
	progMu.Lock()
	if n > progTotal {
		progTotal = n
	}
	progMu.Unlock()
}
func progSetFolder(name string) { progMu.Lock(); progFolder = name; progMu.Unlock() }
func progAdd(n int)             { progMu.Lock(); progDone += n; progMu.Unlock() }
func progSetFile(name string)   { progMu.Lock(); progFile = name; progMu.Unlock() }
func progSkip()                 { progMu.Lock(); progSkipped++; progMu.Unlock() }

// progCancelRequested: بيتراجع عنه في حلقة الحذف — الإلغاء بيوقف عند أقرب ملف.
func progCancelRequested() bool { return cleanCancel.Load() }

// progMarkCancel: بتتنادى من جوه الحلقة نفسها لما الإلغاء يوقفها.
func progMarkCancel() { progCancelHit.Store(true) }

// progCancelStopped: هل الإلغاء وقف تنفيذ فعلًا؟
func progCancelStopped() bool { return progCancelHit.Load() }

func progSnapshot() map[string]any {
	progMu.Lock()
	defer progMu.Unlock()
	return map[string]any{"running": progRunning, "item": progItem, "done": progDone, "total": progTotal,
		"folder": progFolder, "file": progFile, "skipped": progSkipped}
}

// ===== 1.3.25: كل عملية حذف ليها معرّف، وحالتها بتتسأل عنها =====

// cleanJob: عملية تنفيذ واحدة. الشاشة بتسأل عنها بالمعرّف وتكمّل من غير ما
// تبدأ من الأول، ولو الصفحة اتقفلت العملية بتفضل شغالة والنتيجة محفوظة.
type cleanJob struct {
	ID      string       `json:"id"`
	Item    string       `json:"item"`
	State   string       `json:"state"` // running | done
	Started string       `json:"started"`
	Beat    string       `json:"beat,omitempty"` // نبضة حياة كل ٣ ثواني
	Ended   string       `json:"ended,omitempty"`
	Result  *cleanRunOut `json:"result,omitempty"`
	// Op: معرّف عملية التنظيف — القفل على القرص بيتمسك عليه.
	Op string `json:"op,omitempty"`
}

// jobStaleAfter: لو العملية «جارية» والقرص ما اتحدّثش من المدة دي، يبقى
// البرنامج اتقفل وهو شغال — الحالة على القرص مالهاش معنى بعدها.
const jobStaleAfter = 45 * time.Second

var (
	jobMu  sync.Mutex
	curJob *cleanJob
)

func cleanJobPath() string { return filepath.Join(dataDirPath(), "clean-job.json") }

func saveJob(j *cleanJob) {
	if err := os.MkdirAll(dataDirPath(), 0o700); err != nil {
		return
	}
	if b, err := json.Marshal(j); err == nil {
		_ = os.WriteFile(cleanJobPath(), b, 0o600)
	}
}

func loadJob() (*cleanJob, bool) {
	b, err := os.ReadFile(cleanJobPath())
	if err != nil {
		return nil, false
	}
	var j cleanJob
	if json.Unmarshal(b, &j) != nil || j.ID == "" {
		return nil, false
	}
	return &j, true
}

func newJobID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "job-" + time.Now().Format("150405")
	}
	return "job-" + base64.RawURLEncoding.EncodeToString(b)
}

// startCleanJob: بيبدأ التنفيذ في الخلفية ويرجّع فورًا بالمعرّف. الطلب نفسه
// ما بيستناش التنفيذ، فمفيش شاشة معلّقة على شبكة.
// cleanOpToken: معرّف فريد لعملية تنظيف واحدة — القفل بيتمسك عليه من أول بند
// لآخر بند، وأي عملية تانية بمعرّف مختلف بتترفض.
func cleanOpToken() string {
	return "clean-" + newJobID()
}

func startCleanJob(it cleanItem) *cleanJob {
	now := time.Now()
	j := &cleanJob{ID: newJobID(), Item: it.ID, State: "running", Started: now.Format(time.RFC3339), Beat: now.Format(time.RFC3339), Op: cleanOpToken()}
	jobMu.Lock()
	curJob = j
	jobMu.Unlock()
	saveJob(j)
	logEv("clean-job-start", map[string]any{"id": j.ID, "item": it.ID})
	go func() {
		// نبضة حياة: الشاشة تفرّق بين «شغالة فعلًا» و«اتقفل البرنامج وهي شغالة».
		stop := make(chan struct{})
		go func() {
			t := time.NewTicker(3 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					jobMu.Lock()
					if curJob != nil && curJob.ID == j.ID && curJob.State == "running" {
						curJob.Beat = time.Now().Format(time.RFC3339)
						saveJob(curJob)
					}
					jobMu.Unlock()
				}
			}
		}()
		out := runCleanItemOwned(it, j.Op)
		close(stop)
		done := &cleanJob{ID: j.ID, Item: it.ID, State: "done", Started: j.Started, Beat: time.Now().Format(time.RFC3339), Ended: time.Now().Format(time.RFC3339), Result: &out}
		jobMu.Lock()
		curJob = done
		jobMu.Unlock()
		saveJob(done)
		logEv("clean-job-done", map[string]any{"id": j.ID, "item": it.ID, "ok": out.OK, "deleted": out.Deleted, "failed": out.Failed})
		// 1.3.53: سطر في سجل العمليات — الاسم العربي اللي على الشاشة والأرقام بس.
		appendOpsLog(opEntry{Kind: "clean", Item: it.Name, OK: out.OK,
			FreedMB: out.Freed / (1 << 20), Deleted: out.Deleted, Failed: out.Failed})
	}()
	return j
}

// jobSnapshot: حالة العملية + عدّاد التقدّم + الزمن اللي فات بالثواني.
func jobSnapshot() map[string]any {
	jobMu.Lock()
	j := curJob
	jobMu.Unlock()
	if j == nil {
		if disk, ok := loadJob(); ok {
			j = disk
		} else {
			return map[string]any{"none": true}
		}
	}
	elapsed := 0
	if ts, err := time.Parse(time.RFC3339, j.Started); err == nil {
		end := time.Now()
		if j.Ended != "" {
			if e2, err2 := time.Parse(time.RFC3339, j.Ended); err2 == nil {
				end = e2
			}
		}
		elapsed = int(end.Sub(ts).Seconds())
	}
	// 1.3.26: عملية «جارية» على القرص من غير نبضة حديثة = البرنامج اتقفل
	// وهي شغالة. منقولش إنها شغالة ولا نخترع نتيجة: بنقول وقفت.
	state := j.State
	stale := false
	if state == "running" && j.Result == nil {
		last := j.Beat
		if last == "" {
			last = j.Started
		}
		if ts, err := time.Parse(time.RFC3339, last); err == nil && time.Since(ts) > jobStaleAfter {
			state = "interrupted"
			stale = true
		}
	}
	snap := progSnapshot()
	out := map[string]any{"id": j.ID, "item": j.Item, "state": state, "started": j.Started,
		"elapsed": elapsed, "progress": snap}
	if stale {
		out["stale"] = true
		out["why"] = "البرنامج اتقفل والعملية كانت شغالة، فمفيش نتيجة محفوظة. ابدأ البند من الأول."
	}
	if j.Result != nil {
		out["result"] = j.Result
	}
	if j.Ended != "" {
		out["ended"] = j.Ended
	}
	return out
}

// runCleanItem: تنفيذ بند واحد بالضبط — نفس المسار للوحة وللنسخة المرفوعة.
// بيعمل معرّف عملية خاص بيه لو محدش مرّر واحد.
func runCleanItem(it cleanItem) cleanRunOut {
	return runCleanItemOwned(it, cleanOpToken())
}

// runCleanItemOwned: نفس التنفيذ بمعرّف العملية اللي جاي من الدفعة (عشان القفل
// يفضل ممسوك على القرص من أول بند لآخر بند).
func runCleanItemOwned(it cleanItem, owner string) cleanRunOut {
	out := cleanRunOut{Item: it.ID, At: time.Now().Format(time.RFC3339), Fails: []string{}}
	// 1.4.58: قفل واحد على المورد (reslock) بدل قفل التنظيف لوحده.
	if owner == "" {
		owner = cleanOpToken()
	}
	if err := resClaim("clean-apply", owner); err != nil {
		out.Reason = err.Error()
		return out
	}
	defer resRelease("clean-apply", owner)
	// وفيه تسطيب/تنزيل نسخة شغال؟ التنظيف بيستنى — مش بيعدّي على ملفات مشغولة.
	if st := isoSnapshot(); st.Active && !st.Done {
		out.Reason = "فيه تنزيل نسخة ويندوز شغال — التنظيف بيستنى يخلص."
		return out
	}
	if lcuRunning() {
		out.Reason = "فيه تحديث ويندوز شغال — التنظيف بيستنى يخلص."
		return out
	}
	progStart(it.ID)
	defer progStop()
	_, drive := sysVars()
	before, _, _ := freeBytes(drive + `\`)
	out.FreeBefore = before
	logEv("clean-start", map[string]any{"item": it.ID, "freeBefore": before})
	resetDeleted()
	resetCleanRows()
	f, l, fl, e := runItemDetail(it)
	out.OK, out.Freed, out.Left, out.Fails = e == nil, f, l, fl
	// 1.4.58: عدد الملفات اللي اتخطت = طول قايمة الأسباب. كان بيفضل صفر دايمًا،
	// فالمستخدم ماكانش يشوف «اتخطى كام» حتى لما الملفات تتخطى فعلًا.
	out.Failed = len(fl)
	if e != nil {
		out.Reason = e.Error()
	}
	if errors.Is(e, errFolderMissing) {
		out.NotExists = true
	}
	out.Manifest, out.Deleted, out.Logged, out.LogTruncated = writeManifest(it.ID)
	// 1.3.30: قايمة الملفات — بتتحفظ على القرص وتفضل بعد إغلاق البرنامج.
	// 1.3.32: Delivery Optimization بيتشال كوحدة واحدة برضه (أمر ويندوز واحد)،
	// فمكانه الكارت الوحدوي مش «مسجّلش ملفات».
	out.Unit = it.WholeDir || it.Special == "delivopt"
	out.RowsPath, out.RowsTotal, out.RowsLogged, out.RowsTruncated = saveCleanRows(it.ID, it.Name)
	if it.Special == "recycle" {
		if d := lastRecycleDeleted(); d > out.Deleted {
			out.Deleted = d
		}
	}
	after, _, _ := freeBytes(drive + `\`)
	out.FreeAfter = after
	logEv("clean-done", map[string]any{"item": it.ID, "ok": out.OK, "freed": out.Freed, "left": out.Left, "freeAfter": after})
	// 1.4.58: جدول السلة بيخص بند السلة بس. قبل كده كان بيكتب out.Failed لكل
	// بند، فعدد الملفات المتخطاة كان بيرجع صفر دايمًا.
	if it.Special == "recycle" {
		out.Table, out.Failed = lastRecycleTable()
	}
	out.Cancelled = progCancelStopped()
	out.Skipped = lastRecycleSkipped()
	// ملفات اتخطت ومفيش أي حاجة اتمسحت = مش نجاح، لازم تتقال.
	if out.OK && len(out.Skipped) > 0 && out.Deleted == 0 {
		out.OK = false
		out.Reason = "اتخطى " + strconv.Itoa(len(out.Skipped)) + " ملف (خدوا أكتر من ٥ ثواني) ومفيش حاجة اتمسحت."
	}
	if out.Cancelled {
		out.Reason = "اتلغى بأمر المستخدم بعد " + strconv.Itoa(out.Deleted) + " ملف اتمسح."
	}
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
	Sig  string `json:"sig"`
}

// pendingKey: مفتاح محلي بيتولد أول مرة، بصلاحية المستخدم بس. التوقيع بيمنع
// أي عملية تانية على الجهاز من إنها تحط بند وتخلي النسخة المرفوعة تنفّذه.
func pendingKey() ([]byte, bool) {
	p := filepath.Join(dataDirPath(), "clean-pending.key")
	if b, err := os.ReadFile(p); err == nil && len(b) == 32 {
		return b, true
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		logEv("pending-key-rand-fail", nil)
		return nil, false
	}
	if err := os.MkdirAll(dataDirPath(), 0o700); err != nil {
		return nil, false
	}
	if err := os.WriteFile(p, k, 0o600); err != nil {
		logEv("pending-key-write-fail", nil)
		return nil, false
	}
	return k, true
}

func pendingSig(item, at string) string {
	k, ok := pendingKey()
	if !ok {
		return ""
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte("ltb-clean-pending-v1\n" + item + "\n" + at))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

func cleanPendingPath() string { return filepath.Join(dataDirPath(), "clean-pending.json") }

func saveCleanPending(item string) {
	if err := os.MkdirAll(dataDirPath(), 0o700); err != nil {
		return
	}
	at := time.Now().Format(time.RFC3339)
	b, _ := json.Marshal(cleanPending{Item: item, At: at, Sig: pendingSig(item, at)})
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
	if json.Unmarshal(b, &p) != nil || p.Item == "" || p.At == "" {
		logEv("clean-pending-bad", nil)
		return "", false
	}
	// التوقيع إلزامي: أي ملف مش موقّع بالمفتاح المحلي بيترفض ويتسجل.
	want := pendingSig(p.Item, p.At)
	if want == "" || !hmac.Equal([]byte(want), []byte(p.Sig)) {
		logEv("clean-pending-unsigned", nil)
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
	startCleanJob(it)
	logEv("clean-auto-start", map[string]any{"item": id})
}
