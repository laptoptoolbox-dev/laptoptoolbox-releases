package main

// النسخة الاحتياطية قبل أي خطوة تمسح القرص.
// القواعد الثابتة:
//   - مفيش حذف ومفيش كتابة فوق ملف موجود: كل نسخة بتتكتب في مجلد جديد باسم فيه الوقت.
//   - كل ملف بيتقرا ويتحسب هاشه وهو بيتنسخ، وبعدها الملف المنسوخ بيتقرا تاني من القرص
//     ويتقارن هاشه بالهاش الأصلي. لو اختلف، النسخة مش متحققة.
//   - الملفات اللي مش مقروءة أو اللي هي اختصار/junction بتتساب وبتتكتب في التقرير باسمها،
//     ومش بنقول «النسخة كاملة» وهناك حاجة مسيبة.
//   - مفيش نسخة جوه نفس المكان اللي بناخد منه، ومفيش نسخة لو المساحة مش كافية.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// freeBytesFn نقطة قياس المساحة — بتتبدل في الاختبارات.
var freeBytesFn = freeBytes

// samePhysicalDiskFn: كشف «نفس القرص الفيزيائي» — بتتبدل في الاختبارات.
var samePhysicalDiskFn = samePhysicalDisk

// نسخة احتياطية لازم تسيب هامش مساحة فوق حجم البيانات.
const backupSpaceMargin = 1.05

// BackupPlan معاينة: إيه اللي هيتنسخ، وفين، وهل ينفع أصلًا.
type BackupPlan struct {
	Srcs       []string `json:"srcs"`
	Dst        string   `json:"dst"`    // المجلد اللي هيحتوي النسخة
	DstDir     string   `json:"dstDir"` // مجلد النسخة نفسه (فيه الوقت)
	Files      int      `json:"files"`
	Bytes      int64    `json:"bytes"`
	NeedBytes  int64    `json:"needBytes"`
	FreeBytes  int64    `json:"freeBytes"`
	FreeKnown  bool     `json:"freeKnown"`
	SameVolume bool     `json:"sameVolume"`
	// 1.4.26: النسخة على نفس القرص الفيزيائي بتاع النظام؟ وده مقروء أصلًا؟
	SameDisk      bool     `json:"sameDisk"`
	SameDiskKnown bool     `json:"sameDiskKnown"`
	Blocked       string   `json:"blocked"` // سبب المنع بالعربي، فاضي يعني ينفع
	MissingSrcs   []string `json:"missingSrcs"`
}

// BackupReport نتيجة التنفيذ بعد التحقق.
type BackupReport struct {
	OK          bool      `json:"ok"`
	DstDir      string    `json:"dstDir"`
	Manifest    string    `json:"manifest"`
	Files       int       `json:"files"`
	Bytes       int64     `json:"bytes"`
	Verified    bool      `json:"verified"`
	Failed      []string  `json:"failed"`
	Skipped     []string  `json:"skipped"`
	SameVolume  bool      `json:"sameVolume"`
	StartedAt   time.Time `json:"startedAt"`
	TookSeconds float64   `json:"tookSeconds"`
	Reason      string    `json:"reason"`
}

type manifestEntry struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type manifestFile struct {
	CreatedAt time.Time       `json:"createdAt"`
	Sources   []string        `json:"sources"`
	Files     int             `json:"files"`
	Bytes     int64           `json:"bytes"`
	Entries   []manifestEntry `json:"entries"`
	Skipped   []string        `json:"skipped"`
}

// defaultBackupSources: مجلدات المستخدم المعتادة اللي موجودة فعلًا.
func defaultBackupSources(home string) []string {
	names := []string{"Desktop", "Documents", "Pictures", "Videos", "Music", "Downloads"}
	out := make([]string, 0, len(names))
	for _, n := range names {
		p := filepath.Join(home, n)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

func insidePath(child, parent string) bool {
	c, err1 := filepath.Abs(child)
	p, err2 := filepath.Abs(parent)
	if err1 != nil || err2 != nil {
		return false
	}
	c = strings.ToLower(filepath.Clean(c))
	p = strings.ToLower(filepath.Clean(p))
	if c == p {
		return true
	}
	return strings.HasPrefix(c, p+string(os.PathSeparator))
}

func volumeOf(p string) string {
	v := filepath.VolumeName(p)
	if v == "" {
		return ""
	}
	return strings.ToUpper(v)
}

// planBackup معاينة فقط: بتقرا الأحجام ومفيش أي كتابة.
func planBackup(srcs []string, dst string, now time.Time) *BackupPlan {
	p := &BackupPlan{Srcs: srcs, Dst: dst}
	if strings.TrimSpace(dst) == "" {
		p.Blocked = "اختار مكان النسخة الاحتياطية أولًا."
		return p
	}
	// 1.3.49: أي خطة بتمسك المكان، حتى لو جاية من إعدادات محفوظة أو من مسار
	// اتكتب بالإيد — القرص المستثنى مابيتكتبش عليه أبدًا.
	if why := backupVolumeForbidden(dst); why != "" {
		p.Blocked = why
		return p
	}
	if st, err := os.Stat(dst); err != nil || !st.IsDir() {
		p.Blocked = "مكان النسخة مش موجود أو مش مجلد."
		return p
	}
	if len(srcs) == 0 {
		p.Blocked = "مفيش مجلدات معروفة تنسخ منها."
		return p
	}
	for _, s := range srcs {
		if !existsDir(s) {
			p.MissingSrcs = append(p.MissingSrcs, s)
			continue
		}
		if insidePath(dst, s) {
			p.Blocked = "مكان النسخة جوه " + filepath.Base(s) + " نفسه. لازم مكان برّه المجلدات اللي بتتنسخ."
			return p
		}
	}
	p.DstDir = freeBackupDirName(filepath.Join(dst, "LaptopToolbox-backup-"+now.Format("2006-01-02-1504")))
	for _, s := range srcs {
		if !existsDir(s) {
			continue
		}
		_ = filepath.WalkDir(s, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if path == s {
				return nil
			}
			if insidePath(path, p.DstDir) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			info, e := d.Info()
			if e != nil {
				return nil
			}
			p.Files++
			p.Bytes += info.Size()
			return nil
		})
	}
	p.NeedBytes = int64(float64(p.Bytes) * backupSpaceMargin)
	if free, _, ok := freeBytesFn(dst); ok {
		p.FreeBytes, p.FreeKnown = free, true
		if free < p.NeedBytes {
			p.Blocked = fmt.Sprintf("المساحة في مكان النسخة مش كافية: محتاج %s وفاضي %s.", humanBytes(p.NeedBytes), humanBytes(free))
		}
	}
	if v1, v2 := volumeOf(srcs[0]), volumeOf(dst); v1 != "" && v2 != "" && v1 == v2 {
		p.SameVolume = true
	}
	// 1.4.26: نفس القرص الفيزيائي مش نفس حرف القرص — D: و C: ممكن يكونوا
	// بارتشنين على نفس الهارد، وده اللي بيتقال للمستخدم صريح.
	if same, known := sameDiskState(systemLetter(), volumeOf(dst)); known {
		p.SameDisk, p.SameDiskKnown = same, true
	}
	return p
}

// sameDiskState: هل النسخة على نفس القرص الفيزيائي بتاع النظام؟
// known=false معناها «مش مقروء» (حرف ناقص، نفس الحرف، أو القياس فشل).
func sameDiskState(srcLetter, dstLetter string) (bool, bool) {
	a := strings.ToUpper(strings.TrimSpace(srcLetter))
	b := strings.ToUpper(strings.TrimSpace(dstLetter))
	if a == "" || b == "" || a == b {
		return false, false
	}
	return samePhysicalDiskFn(a, b)
}

func existsDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func humanBytes(b int64) string {
	const gb = 1024 * 1024 * 1024
	if b >= gb {
		return fmt.Sprintf("%.1f جيجابايت", float64(b)/float64(gb))
	}
	return fmt.Sprintf("%.0f ميجابايت", float64(b)/1048576)
}

func hashFile(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", n, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// runBackup بتنفّذ النسخة وتتحقق منها. أي ملف بيفشل بيتكتب في التقرير،
// والنسخة بتتعلّم «مش متحققة» لو فيه أي فشل.
func runBackup(p *BackupPlan, now time.Time) *BackupReport {
	rep := &BackupReport{DstDir: p.DstDir, SameVolume: p.SameVolume, StartedAt: now}
	if p.Blocked != "" {
		rep.Reason = p.Blocked
		return rep
	}
	// 1.4.27: مجلد جديد فعلًا. نسختين في نفس الدقيقة كانوا بيروحوا لنفس المجلد،
	// والملفات كانت بتترفض (O_EXCL) وملف البصمات كان بيتكتب فوق القديم.
	dstDir, derr := newBackupDirFn(p.DstDir)
	if derr != nil {
		rep.Reason = "مش قادر أعمل مجلد النسخة: " + derr.Error()
		return rep
	}
	rep.DstDir = dstDir
	mf := manifestFile{CreatedAt: now, Sources: p.Srcs}
	for _, s := range p.Srcs {
		if !existsDir(s) {
			continue
		}
		base := filepath.Base(s)
		err := filepath.WalkDir(s, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				rep.Skipped = append(rep.Skipped, path+" — مش قادر أقرا: "+err.Error())
				return nil
			}
			if path == s {
				return nil
			}
			if insidePath(path, dstDir) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				rep.Skipped = append(rep.Skipped, path+" — اختصار (junction/symlink) مش بنتبعه")
				return nil
			}
			if d.IsDir() {
				return nil
			}
			rel, e := filepath.Rel(s, path)
			if e != nil {
				rep.Skipped = append(rep.Skipped, path+" — مسار غريب")
				return nil
			}
			target := filepath.Join(dstDir, base, rel)
			if e := os.MkdirAll(filepath.Dir(target), 0o755); e != nil {
				rep.Failed = append(rep.Failed, path+" — مش قادر أعمل المجلد: "+e.Error())
				return nil
			}
			srcSum, n, e := copyWithHash(path, target)
			if e != nil {
				rep.Failed = append(rep.Failed, path+" — "+e.Error())
				return nil
			}
			// التحقق: نقرا الملف المنسوخ من القرص تاني ونقارن.
			dstSum, dn, e := hashFile(target)
			if e != nil {
				rep.Failed = append(rep.Failed, path+" — مش قادر أتحقق: "+e.Error())
				return nil
			}
			if dstSum != srcSum || dn != n {
				rep.Failed = append(rep.Failed, path+" — البصمة مختلفة بعد النسخ")
				return nil
			}
			rep.Files++
			rep.Bytes += n
			mf.Entries = append(mf.Entries, manifestEntry{Path: filepath.ToSlash(filepath.Join(base, rel)), Bytes: n, SHA256: srcSum})
			return nil
		})
		if err != nil {
			rep.Failed = append(rep.Failed, s+" — "+err.Error())
		}
	}
	mf.Files, mf.Bytes, mf.Skipped = rep.Files, rep.Bytes, rep.Skipped
	sort.Slice(mf.Entries, func(i, j int) bool { return mf.Entries[i].Path < mf.Entries[j].Path })
	mpath := filepath.Join(dstDir, "manifest.json")
	if b, e := json.MarshalIndent(mf, "", "  "); e == nil {
		if e := writeFileExcl(mpath, b, 0o644); e != nil {
			rep.Failed = append(rep.Failed, "ملف البصمات: "+e.Error())
		} else {
			rep.Manifest = mpath
		}
	}
	rep.TookSeconds = time.Since(now).Seconds()
	rep.Verified = len(rep.Failed) == 0 && rep.Files > 0 && rep.Manifest != ""
	rep.OK = rep.Verified
	if !rep.Verified {
		switch {
		case rep.Files == 0:
			rep.Reason = "مفيش أي ملف اتنسخ، فمفيش نسخة أتحقق منها."
		case len(rep.Failed) > 0:
			rep.Reason = fmt.Sprintf("%d ملف فشل أو بصمته مش مطابقة، فالنسخة مش متحققة.", len(rep.Failed))
		default:
			rep.Reason = "ملف البصمات ماتكتبش، فالنسخة مش متحققة."
		}
	}
	return rep
}

// copyWithHash بينسخ الملف ويرجّع بصمة المصدر وهو بيتقرا.
// 1.4.27: O_EXCL يعني مفيش كتابة فوق ملف موجود، والرسالة بتقولها بعربي.
func copyWithHash(src, dst string) (string, int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", 0, errors.New("فيه ملف بنفس الاسم في مكان النسخة، فمش بنكتب فوقه")
		}
		return "", 0, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), in)
	cerr := out.Close()
	if err != nil {
		os.Remove(dst)
		return "", n, err
	}
	if cerr != nil {
		return "", n, cerr
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// newBackupDir: مجلد نسخة جديد فعلًا. لو الاسم موجود (نسختين في نفس الدقيقة)
// بياخد اسمًا بعده، ومابيتكتبش فوق مجلد قديم ولا فوق ملفاته.
func newBackupDir(base string) (string, error) {
	for i := 0; i < 100; i++ {
		name := base
		if i > 0 {
			name = fmt.Sprintf("%s-%d", base, i+1)
		}
		err := os.Mkdir(name, 0o755)
		if err == nil {
			return name, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("مفيش اسم مجلد فاضي للنسخة")
}

// newBackupDirFn: نقطة تبديل للاختبار — عشان يتجرّب سيناريو «مجلد موجود فيه ملف بصمات».
var newBackupDirFn = newBackupDir

// freeBackupDirName: نفس اختيار الاسم بس من غير إنشاء — للمعاينة.
func freeBackupDirName(base string) string {
	for i := 0; i < 100; i++ {
		name := base
		if i > 0 {
			name = fmt.Sprintf("%s-%d", base, i+1)
		}
		if _, err := os.Stat(name); errors.Is(err, fs.ErrNotExist) {
			return name
		}
	}
	return base
}

// writeFileExcl: كتابة ملف جديد بس — مابيكتبش فوق ملف موجود.
func writeFileExcl(path string, b []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
