package main

// 1.4.71/1.4.72: فحص الـServicing Stack (SSU) قبل تثبيت حزمة ويندوز.
//
// ليه: تثبيت الحزمة كان بيمشي ٨٠ دقيقة وينتهي بـdism كود 50، والسبب إن الجهاز
// ناقصه SSU أحدث. الفحص هنا بيوقف قبل أي تثبيت ويقول للمستخدم بالعربي إن جهازه
// محتاج تحديث Windows الأول.
//
// 1.4.72 (رفض الجودة، وكان صح): الرقم اللي بنحكم بيه لازم يكون رقم الحزمة اللي
// إحنا بننزّلها فعلًا، مش رقم عام. صفحة KB5143583 (آخر حزمة تجميعية لويندوز ١٠
// 22H2 اللي البرنامج بينزّلها) بتقول نصًا إنها محتاجة SSU ‏19044.6088 أو أحدث.
// الرقم القديم (3636) كان بيعدّي أجهزة بين 3636 و6087، وبعدين تفشل بكود 50 —
// نفس العيب اللي الفحص معمول عشانه.
//
// حزم SSU المستقلة موجودة فعلًا على كتالوج مايكروسوفت (زي KB5043936 وKB5063706
// وKB5068780)، فمفيش حاجة اسمها «مفيش SSU مستقلة» — البرنامج مش بينزّلها، بس
// الفحص بيقول للمستخدم يحدّث من Windows Update.

import (
	"errors"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// lcuSSURequirement: أقل SSU لكل حزمة تجميعية بينزّلها البرنامج.
// المصدر: نص صفحة الحزمة نفسها على catalog.update.microsoft.com. أي حزمة مش
// في الجدول = مفيش رقم متحقق منه، ومنمنعش التثبيت بناءً على تخمين.
var lcuSSURequirement = map[string]string{
	"5143583": "19044.6088", // KB5143583: «يتطلب SSU ‏19044.6088 أو أحدث»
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

// parseSSUReq: رقم الشرط بيتكتب في صفحة الحزمة بشكلين: "19044.6088"
// (build.revision) أو "10.0.19044.6088".
func parseSSUReq(s string) (build, revision int, ok bool) {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) < 2 {
		return 0, 0, false
	}
	b, e1 := strconv.Atoi(strings.TrimSpace(parts[len(parts)-2]))
	r, e2 := strconv.Atoi(strings.TrimSpace(parts[len(parts)-1]))
	if e1 != nil || e2 != nil || b < 10000 || r <= 0 {
		return 0, 0, false
	}
	return b, r, true
}

// sameServicingFamily: 19041..19045 نفس خط الخدمة — رقم الـSSU بيتقارن بينهم
// بالـrevision، لأن كلهم بيتحدّثوا بنفس الحزم.
func sameServicingFamily(a, b int) bool {
	in := func(x int) bool { return x >= 19041 && x <= 19045 }
	return in(a) && in(b)
}

// ssuVerdictForKB: هل الـSSU كفاية للحزمة دي؟ بيرجّع ok=false مع سبب عربي لما
// يكون أقدم من المطلوب. الحزمة اللي مش في الجدول مابتتوقفش.
func ssuVerdictForKB(kb, ssu string) (ok bool, why string) {
	req, known := lcuSSURequirement[strings.TrimSpace(kb)]
	if !known {
		return true, ""
	}
	reqBuild, reqRev, okReq := parseSSUReq(req)
	if !okReq {
		return true, ""
	}
	build, rev, okSSU := parseSSU(ssu)
	if !okSSU {
		// نسخة مش مفهومة = مش مقاسة، فمش بنوقف التثبيت بسببها.
		return true, ""
	}
	newer := rev >= reqRev
	if !sameServicingFamily(build, reqBuild) {
		// عائلة تانية (ويندوز ١١ مثلًا): نقارن بالـbuild الأول وبعده الـrevision.
		if build != reqBuild {
			newer = build > reqBuild
		}
	}
	if newer {
		return true, ""
	}
	return false, "جهازك محتاج تحديث Windows أول (SSU). نسخة Servicing Stack عندك " + ssu +
		" واللازم " + req + " على الأقل للحزمة KB" + kb + "، فالحزمة هتُرفض زي آخر مرة." +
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
func ssuGate(kb string) (ok bool, why string, ssu string) {
	v, got := ssuCurrent()
	if !got {
		// مفيش قراءة = مش هنمنع التثبيت بسبب حاجة مش مقاسة.
		return true, "", ""
	}
	ok, why = ssuVerdictForKB(kb, v)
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
		build, rev, _ := parseSSU(v)
		kb := strings.TrimSpace(r.URL.Query().Get("kb"))
		if kb == "" {
			kb = lcuDefaultKB
		}
		req, known := lcuSSURequirement[kb]
		reqBuild, reqRev, _ := parseSSUReq(req)
		needs := false
		why := ""
		if got && known {
			var ok bool
			ok, why = ssuVerdictForKB(kb, v)
			needs = !ok
		}
		js(w, map[string]any{"ok": true, "measured": got, "ssu": v, "build": build,
			"revision": rev, "kb": kb, "required": req, "requiredBuild": reqBuild,
			"requiredRevision": reqRev, "requirementKnown": known,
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
