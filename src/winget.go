package main

// 1.4.3: تحديثات البرامج (winget) — تنفيذ حقيقي، مش عرض.
//
// قبل كده البرنامج كان بيقرا قايمة winget ويعرضها بس. هنا بقى فيه تنفيذ:
// المستخدم بيشوف اللي محتاج تحديث، بيضغط «حدّث»، البرنامج بينفّذ الترقية بند
// واحد، وبعدها بيعيد قراءة القايمة من winget نفسه ويقارن النسخة قبل وبعد.
//
// الحدود المتعمّدة:
//   • مفيش تراجع: winget مش بيرجّع نسخة قديمة. البند بيتسجل في السجل بحقيقته
//     وبكلمة «مفيش تراجع»، مش بوعد تراجع مش موجود.
//   • مفيش «حدّث الكل» على العميان: التنفيذ بيقبل بس معرّفات ظهرت فعلًا في
//     قايمة قرأها البرنامج على نفس الجهاز.
//   • مفيش تشغيل كمسؤول من هنا: لو winget محتاج صلاحية، البرنامج بيقولها.

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// wgUpgrade: بند واحد من قايمة winget.
type wgUpgrade struct {
	Name      string `json:"name"`
	ID        string `json:"id"`
	Version   string `json:"version"`
	Available string `json:"available"`
	Source    string `json:"source"`
}

var (
	wgMu      sync.Mutex
	wgLastIDs = map[string]wgUpgrade{}
	wgLastAt  time.Time
)

// parseWingetTable: بيقرا جدول winget من غير ما يعتمد على لغة الواجهة.
//
// السبب: أعمدة winget بتتغيّر شكلها، وعناوينها بتتعرّب على جهاز عربي. فبدل ما
// نقرا العناوين، بندوّر على المعرّف نفسه (شكل Vendor.App) في السطر: اللي قبله
// اسم البرنامج، واللي بعده النسخة الحالية ثم المتاحة ثم المصدر.
// الدالة نقية عشان تتختبر على نص محفوظ.
func parseWingetTable(out string) []wgUpgrade {
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	items := []wgUpgrade{}
	for _, l := range lines {
		t := strings.TrimRight(l, " \t")
		if strings.TrimSpace(t) == "" || wgIsSeparator(t) {
			continue
		}
		// بنختار أول توكن شكله معرّف حقيقي (فيه حروف ونقطة)، لأن أرقام
		// النسخ زي 23.01 بتبان بنفس الشكل.
		var idStart, idEnd = -1, -1
		for _, loc := range wgIDToken.FindAllStringSubmatchIndex(t, -1) {
			tok := t[loc[4]:loc[5]]
			if !wgValidID(tok) {
				continue
			}
			// 1.4.4: الأسماء اللي فيها نقط (زي «Node.js LTS») كانت بتتلخبط مع
			// المعرّف. الشرط الجديد: المعرّف الحقيقي هو اللي بعده قيمتين
			// شكلهم نسخة (فيهم رقم على الأقل).
			after := strings.Fields(t[loc[5]:])
			if len(after) < 2 || !wgLooksVersion(after[0]) || !wgLooksVersion(after[1]) {
				continue
			}
			idStart, idEnd = loc[4], loc[5]
			break
		}
		if idStart < 0 {
			continue
		}
		name := strings.TrimSpace(t[:idStart])
		id := strings.TrimSpace(t[idStart:idEnd])
		if !wgValidID(id) || name == "" {
			continue
		}
		rest := strings.Fields(strings.TrimSpace(t[idEnd:]))
		if len(rest) < 2 {
			continue
		}
		it := wgUpgrade{Name: name, ID: id, Version: rest[0], Available: rest[1]}
		if len(rest) > 2 {
			it.Source = rest[2]
		}
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) })
	return items
}

// wgIDToken: المعرّف زي Vendor.App أو microsoft.edge — حروف وأرقام ونقطة،
// ومحاط بمسافة أو بداية/نهاية السطر.
var wgIDToken = regexp.MustCompile(`(^|\s)([A-Za-z0-9][A-Za-z0-9._+-]*\.[A-Za-z0-9][A-Za-z0-9._+-]*)(\s|$)`)

// wgLooksVersion: قيمة شكلها رقم نسخة — فيها رقم واحد على الأقل، ومفيهاش
// مسافات (النسخ في winget زي 1.2.3 أو 24.08 أو 1.0.0-beta).
func wgLooksVersion(s string) bool {
	if s == "" {
		return false
	}
	hasDigit := false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			hasDigit = true
			continue
		}
		if !strings.ContainsRune(".-+_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", r) {
			return false
		}
	}
	return hasDigit
}

// wgIsSeparator: سطر الفواصل اللي winget بيحطه تحت العناوين.
func wgIsSeparator(line string) bool {
	s := strings.TrimSpace(line)
	if s == "" {
		return false
	}
	n := 0
	for _, r := range s {
		switch r {
		case '-', '\u2500', '\u2501', '\u2550':
			n++
		case ' ':
		default:
			return false
		}
	}
	return n >= 10
}

var wgIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{1,120}$`)

// wgValidID: معرّف مقبول للتنفيذ. بيرفض أي حاجة فيها مسافة أو قوس أو رمز غريب،
// عشان معرّف جاي من نص مش يتنفّذ كأمر.
func wgValidID(id string) bool {
	if !wgIDPattern.MatchString(id) {
		return false
	}
	if !strings.ContainsAny(id, ".-") {
		return false
	}
	// لازم يكون فيه حرف واحد على الأقل: أرقام النسخ زي 23.01 مش معرّفات.
	hasLetter := false
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLetter = true
			break
		}
	}
	return hasLetter
}

// wgRemember: آخر قايمة اتقرت على الجهاز — التنفيذ بيقبل بس معرّفات منها.
func wgRemember(items []wgUpgrade) {
	wgMu.Lock()
	defer wgMu.Unlock()
	wgLastIDs = map[string]wgUpgrade{}
	for _, it := range items {
		wgLastIDs[strings.ToLower(it.ID)] = it
	}
	wgLastAt = time.Now()
}

// wgKnown: البند موجود في آخر قايمة اتقرت، ومش أقدم من ٣٠ دقيقة.
func wgKnown(id string) (wgUpgrade, bool) {
	wgMu.Lock()
	defer wgMu.Unlock()
	it, ok := wgLastIDs[strings.ToLower(id)]
	if !ok || time.Since(wgLastAt) > 30*time.Minute {
		return wgUpgrade{}, false
	}
	return it, true
}

// — التنفيذ الحقيقي —

func wingetListUpgrades() ([]wgUpgrade, string) {
	r := runCmdTimeout("winget.exe",
		[]string{"upgrade", "--include-unknown", "--accept-source-agreements", "--disable-interactivity"},
		nil, 120*time.Second)
	if r.TimedOut {
		return nil, "winget ما خلصش في دقيقتين — جرّب تاني"
	}
	items := parseWingetTable(r.Out)
	if len(items) == 0 {
		// صفر بنود مش خطأ بالضرورة: ممكن كل حاجة محدّثة. لكن لو winget نفسه
		// مش موجود، لازم نقول السبب مش «مفيش تحديثات».
		if r.Code != 0 && strings.TrimSpace(r.Out) == "" {
			why := "winget مش موجود على الجهاز أو مش بيرد"
			if r.Err != "" {
				why += ": " + firstN(r.Err, 160)
			}
			return nil, why
		}
		if strings.Contains(strings.ToLower(r.Out), "no installed package") ||
			strings.Contains(strings.ToLower(r.Out), "no applicable update") {
			wgRemember(nil)
			return nil, ""
		}
	}
	wgRemember(items)
	return items, ""
}

// wingetUpgradeOne: ينفّذ ترقية بند واحد ويرجّع النسخة قبل وبعد من قراءة winget
// نفسه، مش من نجاح الأمر.
func wingetUpgradeOne(id string) (before string, after string, okUp bool, why string) {
	it, known := wgKnown(id)
	if !known {
		return "", "", false, "البند مش في آخر قايمة اتقرت على الجهاز — اعرض القايمة تاني الأول"
	}
	if !wgValidID(it.ID) {
		return "", "", false, "معرّف غير صالح"
	}
	before = it.Version
	logEv("winget-upgrade-start", map[string]any{"id": it.ID, "from": it.Version, "to": it.Available})
	r := runCmdTimeout("winget.exe",
		[]string{"upgrade", "--id", it.ID, "--exact", "--silent",
			"--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity"},
		nil, 15*time.Minute)
	// 1.4.4: الحكم من قراءة البند نفسه (winget list --id --exact)، مش من
	// اختفائه من قايمة التحديثات. الاختفاء مش دليل: ممكن يكون البند اتشال
	// من المصدر، أو القايمة اتغيرت. من غير قراءة = «مش قادر أتأكد».
	installed, listWhy := wingetInstalledVersion(it.ID)
	if listWhy != "" {
		return before, "", false, "الأمر خلص بس مش قادر أتأكد من النسخة: " + listWhy
	}
	if installed == "" {
		return before, "", false, "مش قادر أتأكد: البند مش ظاهر في قايمة winget بعد المحاولة، ومش هعتبره اتحدّث"
	}
	after = installed
	if r.TimedOut {
		return before, after, false, "الترقية أخدت أكتر من ١٥ دقيقة ووقفتها، والنسخة اللي على الجهاز " + after
	}
	if !strings.EqualFold(after, it.Available) {
		msg := "لسه على النسخة " + after + " والمتاح " + it.Available
		if r.Code != 0 {
			msg += " — winget رجع برمز " + itoa(r.Code)
		}
		return before, after, false, msg
	}
	return before, after, true, ""
}

// wingetInstalledVersion: النسخة المثبّتة لبند واحد، من قراءة الجهاز نفسه.
// بترجّع نص فاضي لو البند مش موجود في القايمة.
func wingetInstalledVersion(id string) (string, string) {
	if !wgValidID(id) {
		return "", "معرّف غير صالح"
	}
	r := runCmdTimeout("winget.exe",
		[]string{"list", "--id", id, "--exact", "--accept-source-agreements", "--disable-interactivity"},
		nil, 90*time.Second)
	if r.TimedOut {
		return "", "قراءة البند أخدت أكتر من ٩٠ ثانية"
	}
	items := parseWingetInstalled(r.Out)
	for _, it := range items {
		if strings.EqualFold(it.ID, id) {
			return it.Version, ""
		}
	}
	return "", ""
}

// parseWingetInstalled: بيقرا جدول winget list (اسم، معرّف، نسخة، [متاح]، مصدر).
// نفس فكرة parseWingetTable بس من غير عمود «متاح».
func parseWingetInstalled(out string) []wgUpgrade {
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	items := []wgUpgrade{}
	for _, l := range lines {
		t := strings.TrimRight(l, " \t")
		if strings.TrimSpace(t) == "" || wgIsSeparator(t) {
			continue
		}
		var idStart, idEnd = -1, -1
		for _, loc := range wgIDToken.FindAllStringSubmatchIndex(t, -1) {
			tok := t[loc[4]:loc[5]]
			if !wgValidID(tok) {
				continue
			}
			after := strings.Fields(t[loc[5]:])
			if len(after) < 1 || !wgLooksVersion(after[0]) {
				continue
			}
			idStart, idEnd = loc[4], loc[5]
			break
		}
		if idStart < 0 {
			continue
		}
		name := strings.TrimSpace(t[:idStart])
		id := strings.TrimSpace(t[idStart:idEnd])
		rest := strings.Fields(strings.TrimSpace(t[idEnd:]))
		if name == "" || len(rest) < 1 {
			continue
		}
		items = append(items, wgUpgrade{Name: name, ID: id, Version: rest[0]})
	}
	return items
}

var errWingetBusy = errors.New("في ترقية شغالة دلوقتي")

var wgRunMu sync.Mutex

// registerWinget: مسارين — قراءة القايمة، وتنفيذ بند واحد.
func registerWinget(mux *http.ServeMux) {
	mux.HandleFunc("/api/winget/list", guard(func(w http.ResponseWriter, r *http.Request) {
		logEv("winget-list", nil)
		items, why := wingetListUpgrades()
		if why != "" {
			js(w, map[string]any{"ok": false, "why": why})
			return
		}
		js(w, map[string]any{"ok": true, "items": items, "n": len(items),
			"readonly": "القراءة دي عرض بس. التنفيذ بيحصل بضغطة على «حدّث» في البند نفسه."})
	}))

	mux.HandleFunc("/api/winget/upgrade", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			ID string `json:"id"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
		if err := dec.Decode(&in); err != nil || strings.TrimSpace(in.ID) == "" {
			jerr(w, http.StatusBadRequest, "ابعت معرّف البند")
			return
		}
		if !wgRunMu.TryLock() {
			jerr(w, http.StatusConflict, errWingetBusy.Error())
			return
		}
		defer wgRunMu.Unlock()
		before, after, updated, why := wingetUpgradeOne(in.ID)
		logEv("winget-upgrade-done", map[string]any{"id": in.ID, "from": before, "to": after, "ok": updated})
		js(w, map[string]any{"ok": true, "id": in.ID, "before": before, "after": after,
			"updated": updated, "why": why, "undo": "مفيش تراجع لتحديث برامج: winget مش بيرجّع نسخة قديمة."})
	}))
}
