package main

// 1.4.71: فحص الـServicing Stack (SSU) قبل تثبيت حزمة ويندوز.
//
// ليه: تثبيت الحزمة كان بيمشي ٨٠ دقيقة وينتهي بـdism كود 50، والسبب إن الجهاز
// ناقصه SSU أحدث — والحزمة نفسها مش هتقدر تجيب SSU معاها (مفيش حزمة SSU
// مستقلة لـWindows 10 22H2 بعد أكتوبر 2023). الفحص هنا بيوقف قبل أي تثبيت
// ويقول للمستخدم بالعربي إن جهازه محتاج تحديث Windows الأول.
//
// القاعدة: لو النسخة مش معروفة أو الـbuild مش في الجدول، منمنعش التثبيت —
// بنكمّل زي الأول. المنع بس لما نكون قادرين نقول إن الـSSU أقدم من المطلوب.

import (
	"errors"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ssuMinRevision: أقل revision للـSSU لكل build، من قائمة تحديثات الخدمة
// المنشورة من مايكروسوفت. الرقم بيمثل الحزمة اللي بقت شرطًا للحزم التجميعية
// اللي بعدها (KB5031539 = 10.0.19041.3636 لويندوز 10 22H2).
var ssuMinRevision = map[int]int{
	19041: 3636, // Windows 10 2004/20H2/21H1/21H2/22H2 (نفس عائلة 19041)
	19042: 3636,
	19043: 3636,
	19044: 3636,
	19045: 3636,
	// 1.4.71: ويندوز 11 مش في الجدول عن قصد — مفيش رقم شرط متحقق منه عندنا،
	// ومنمنعش تثبيت بناءً على رقم مخمن.
}

// errWindowsUpdateOpen: مقدرناش نفتح صفحة التحديث.
var errWindowsUpdateOpen = errors.New("مقدرتش أفتح صفحة Windows Update — افتحها من الإعدادات بنفسك")

var ssuVerRe = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)\.(\d+)`)

// parseSSU: بيفهم شكلين:
//   - "10.0.19041.3636" (الريجستري: major.minor.build.revision)
//   - "26100.34029.1.15" (اسم حزمة dism: build.revision.servicing.ssu)
//
// الأول بيتعرف عليه بالجزء الأول = 10، والتاني بالجزء الأول > 10000.
func parseSSU(s string) (build, revision int, ok bool) {
	m := ssuVerRe.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	p0, e0 := strconv.Atoi(m[1])
	p1, e1 := strconv.Atoi(m[2])
	p2, e2 := strconv.Atoi(m[3])
	p3, e3 := strconv.Atoi(m[4])
	if e0 != nil || e1 != nil || e2 != nil || e3 != nil {
		return 0, 0, false
	}
	if p0 == 10 && p2 > 10000 {
		return p2, p3, true
	}
	if p0 > 10000 {
		return p0, p1, true
	}
	return 0, 0, false
}

// ssuVerdict: هل الـSSU كفاية؟ بيرجّع ok=false مع سبب عربي لما يكون أقدم.
func ssuVerdict(ssu string) (ok bool, why string) {
	b, rev, parsed := parseSSU(ssu)
	if !parsed {
		return true, ""
	}
	min, known := ssuMinRevision[b]
	if !known {
		return true, ""
	}
	if rev >= min {
		return true, ""
	}
	return false, "جهازك محتاج تحديث Windows أول (SSU). نسخة Servicing Stack عندك " + ssu +
		" واللازم " + strconv.Itoa(b) + "." + strconv.Itoa(min) + " على الأقل، فالحزمة هتُرفض زي آخر مرة." +
		" افتح Windows Update، خلّص التحديثات، وبعدها ارجع ثبّت الحزمة."
}

// ssuCurrent: نسخة الـSSU على الجهاز — من الريجستري، ولو مش موجودة من قائمة
// حزم dism (المصدر اللي بيشتغل على كل نسخ ويندوز، بما فيها السيرفر).
func ssuCurrent() (string, bool) {
	if runtime.GOOS != "windows" {
		return "", false
	}
	if v, ok := ssuFromRegistry(); ok {
		return v, true
	}
	return ssuFromDism()
}

// ssuFromRegistry: مفتاح CBS\Version — أسرع طريق على ويندوز 10/11.
func ssuFromRegistry() (string, bool) {
	key := `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\Version`
	res := runCmdTimeout("reg", []string{"query", key, "/ve"}, nil, 8*time.Second)
	if res.Code != 0 {
		return "", false
	}
	out := decodeCmdOut(res.Out)
	i := strings.LastIndex(out, "REG_")
	if i < 0 {
		return "", false
	}
	f := strings.Fields(out[i:])
	if len(f) < 2 {
		return "", false
	}
	v := strings.TrimSpace(f[1])
	if _, _, ok := parseSSU(v); !ok {
		return "", false
	}
	return v, true
}

// ssuFromDism: اسم حزمة الـServicing Stack في قائمة الحزم — ده الرقم اللي
// ويندوز نفسه بيحكم بيه على الحزمة التجميعية.
var ssuPkgRe = regexp.MustCompile(`Package_for_ServicingStack[^\s]*?~(\d+\.\d+\.\d+\.\d+)`)

func ssuFromDism() (string, bool) {
	res := runCmdTimeout("dism", dismProbeArgs(), nil, 90*time.Second)
	if res.Code != 0 && res.Out == "" {
		return "", false
	}
	out := decodeCmdOut(res.Out)
	m := ssuPkgRe.FindStringSubmatch(out)
	if m == nil {
		return "", false
	}
	if _, _, ok := parseSSU(m[1]); !ok {
		return "", false
	}
	return m[1], true
}

// ssuGate: البوابة اللي بتتنادى قبل التثبيت. ok=false معناه وقف بالسبب.
func ssuGate() (ok bool, why string, ssu string) {
	v, got := ssuCurrent()
	if !got {
		// مفيش قراءة = مش هنمنع التثبيت بسبب حاجة مش مقاسة.
		return true, "", ""
	}
	ok, why = ssuVerdict(v)
	return ok, why, v
}

// openWindowsUpdate: بيفتح صفحة التحديث في ويندوز — خطوة «افتح Windows Update».
func openWindowsUpdate() error {
	if runtime.GOOS != "windows" {
		return nil
	}
	res := runCmdTimeout("cmd", []string{"/c", "start", "", "ms-settings:windowsupdate"}, nil, 10*time.Second)
	if res.Code != 0 {
		return errWindowsUpdateOpen
	}
	return nil
}

// registerSSU: مسارات الـSSU في اللوحة.
// GET  /api/ssu                    — نسخة الـSSU واللازم والفرق (قراءة بس).
// POST /api/windows/update-settings — زرار «افتح Windows Update».
func registerSSU(mux *http.ServeMux) {
	mux.HandleFunc("/api/ssu", guard(func(w http.ResponseWriter, r *http.Request) {
		v, got := ssuCurrent()
		b, rev, _ := parseSSU(v)
		min, known := ssuMinRevision[b]
		needs := false
		why := ""
		if got && known && rev < min {
			needs = true
			_, why = ssuVerdict(v)
		}
		js(w, map[string]any{"ok": true, "measured": got, "ssu": v, "build": b,
			"revision": rev, "minRevision": min, "minKnown": known,
			"needsWindowsUpdate": needs, "why": why})
	}))
	mux.HandleFunc("/api/windows/update-settings", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		if err := openWindowsUpdate(); err != nil {
			js(w, map[string]any{"ok": false, "why": err.Error()})
			return
		}
		js(w, map[string]any{"ok": true})
	}))
}
