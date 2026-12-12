package main

// «جرّب وارجّع»: البند مايتفعّلش للاستخدام العادي قبل ما يتنفّذ فعلًا على الجهاز،
// ويتقرا، ويترجع، ويتقرا تاني — والنتيجة تتسجّل. لو الرجوع فشل، البند بيتقفل
// والبرنامج بيقول القيمة اللي سابها بالاسم والمسار.
//
// ده مش بديل عن اختبار على ويندوز حقيقي: ده هو الاختبار الحقيقي، وبضغطة صاحب
// الجهاز. الاختبارات الآلية هنا بتختبر المنطق والحجب، مش الريجستري.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type trialStep struct {
	Label    string `json:"label"`  // اسم القيمة
	Path     string `json:"path"`   // مسارها
	Before   string `json:"before"` // قبل أي كتابة
	Wrote    string `json:"wrote"`  // اللي كتبناه
	Read     string `json:"read"`   // اللي اتقرا بعد الكتابة
	Restored string `json:"restored"`
	Final    string `json:"final"` // اللي اتقرا بعد الرجوع
	OK       bool   `json:"ok"`
}

type trialResult struct {
	Key   string      `json:"key"`
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	OK    bool        `json:"ok"`
	At    time.Time   `json:"at"`
	Why   string      `json:"why"`
	Left  string      `json:"left"` // القيمة اللي سابها لو الرجوع فشل
	Steps []trialStep `json:"steps"`
}

const (
	bgAppsPath   = `HKCU\Software\Microsoft\Windows\CurrentVersion\BackgroundAccessApplications`
	fxValuePath  = `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\VisualEffects`
	fxMaskPath   = `HKCU\Control Panel\Desktop`
	startupRunPk = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
)

// نقاط استبدال للاختبار الآلي (قراءة بنود بدء التشغيل).
var opsStartupList = startupList

var (
	trialMu sync.Mutex
	trials  = map[string]trialResult{}
)

func trialStorePath() string { return filepath.Join(dataDirPath(), "repair-trials.json") }

func trialLoad() {
	b, err := os.ReadFile(trialStorePath())
	if err != nil {
		return
	}
	m := map[string]trialResult{}
	if json.Unmarshal(b, &m) != nil {
		return
	}
	trialMu.Lock()
	trials = m
	trialMu.Unlock()
}

func trialSaveLocked() {
	if b, err := json.Marshal(trials); err == nil {
		tmp := trialStorePath() + ".tmp"
		if os.WriteFile(tmp, b, 0o600) == nil {
			os.Rename(tmp, trialStorePath())
		}
	}
}

func trialPut(res trialResult) {
	trialMu.Lock()
	defer trialMu.Unlock()
	if trials == nil {
		trials = map[string]trialResult{}
	}
	trials[res.Key] = res
	trialSaveLocked()
}

func trialGet(key string) (trialResult, bool) {
	trialMu.Lock()
	defer trialMu.Unlock()
	r, ok := trials[key]
	return r, ok
}

// trialGate: البند مقفول لحد ما تجربة ناجحة تتسجّل. أي حالة غير «نجحت» = مقفول.
func trialGate(key string) (bool, string) {
	r, ok := trialGet(key)
	if !ok {
		return false, "البند ده ما اتنفّذش على الجهاز ده قبل كده. اضغط «جرّب وارجّع» الأول: بيكتب القيمة ويرجّعها في نفس اللحظة، وبيعرض اللي حصل."
	}
	if !r.OK {
		return false, "آخر تجربة للبند ده ما نجحتش (" + r.Why + "). البند مقفول لحد ما الرجوع يتظبط."
	}
	return true, ""
}

func orAbsent(s string) string {
	if strings.TrimSpace(s) == "" || strings.TrimSpace(s) == "absent" {
		return "مش موجودة"
	}
	return s
}

// repairTrial: التنفيذ والرجوع الفعلي لبند من سجل الإصلاحات.
func repairTrial(id string) trialResult {
	def, ok := repairByID(id)
	if !ok {
		return trialResult{Key: id, ID: id, Why: "بند إصلاح غير معروف", At: time.Now()}
	}
	res := trialResult{Key: id, ID: id, Name: def.Title, At: time.Now()}

	before, err := opsRepairState(id)
	if err != nil {
		res.Why = "مش قادر أقرا الحالة قبل التجربة: " + firstN(scrubOut(err.Error()), 120)
		return res
	}
	prior, err := opsRepairApply(id)
	if err != nil {
		res.Why = "الكتابة نفسها فشلت: " + firstN(scrubOut(err.Error()), 120)
		res.Left = "مفيش تغيير اتأكد — الكتابة ما اتمّتش"
		trialPut(res)
		return res
	}
	after, err := opsRepairState(id)
	if err != nil {
		res.Why = "الكتابة تمّت بس مش قادر أقرا القيمة بعدها: " + firstN(scrubOut(err.Error()), 120)
		res.Left = "مش معروف — اقرا القيمة من تاب «تشخيص» أو من الريجستري"
		trialPut(res)
		return res
	}
	restoreErr := opsRepairRestore(id, prior)
	final, finalErr := opsRepairState(id)

	var p struct {
		V string `json:"v"`
		M string `json:"m"`
	}
	json.Unmarshal([]byte(prior), &p)

	if id == "bgapps" {
		step := trialStep{
			Label: "GlobalUserDisabled", Path: bgAppsPath,
			Before: orAbsent(before.Now), Wrote: "1", Read: orAbsent(after.Now),
			Restored: orAbsent(p.V), Final: orAbsent(final.Now),
		}
		step.OK = restoreErr == nil && finalErr == nil && strings.TrimSpace(final.Now) == strings.TrimSpace(p.V)
		res.Steps = append(res.Steps, step)
		if !step.OK {
			res.Left = "القيمة الحالية: " + orAbsent(final.Now)
			if finalErr != nil {
				res.Left = "مش قادر أقرا القيمة الحالية"
			}
			if restoreErr != nil {
				res.Why = "الرجوع فشل: " + firstN(scrubOut(restoreErr.Error()), 120)
			} else {
				res.Why = "الرجوع رجع لكن القيمة مش زي ما كانت"
			}
		}
	} else {
		vStep := trialStep{
			Label: "VisualFXSetting", Path: fxValuePath,
			Before: orAbsent(before.Now), Wrote: "2", Read: orAbsent(after.Now),
			Restored: orAbsent(p.V), Final: orAbsent(final.Now),
		}
		vStep.OK = restoreErr == nil && finalErr == nil && strings.TrimSpace(final.Now) == strings.TrimSpace(p.V)
		mStep := trialStep{
			Label: "UserPreferencesMask", Path: fxMaskPath,
			Before: orAbsent(before.Mask), Wrote: bestPerfMaskHex, Read: orAbsent(after.Mask),
			Restored: orAbsent(p.M), Final: orAbsent(final.Mask),
		}
		mStep.OK = restoreErr == nil && finalErr == nil &&
			(p.M == "" || p.M == "absent" || normalizeMask(final.Mask) == normalizeMask(p.M))
		res.Steps = append(res.Steps, vStep, mStep)
		if !vStep.OK || !mStep.OK {
			res.Left = "VisualFXSetting = " + orAbsent(final.Now) + " · UserPreferencesMask = " + orAbsent(final.Mask)
			if finalErr != nil {
				res.Left = "مش قادر أقرا القيم الحالية"
			}
			if restoreErr != nil {
				res.Why = "الرجوع فشل: " + firstN(scrubOut(restoreErr.Error()), 120)
			} else {
				res.Why = "الرجوع رجع لكن القيم مش زي ما كانت"
			}
		}
	}
	res.OK = len(res.Steps) > 0
	for _, s := range res.Steps {
		if !s.OK {
			res.OK = false
		}
	}
	trialPut(res)
	return res
}

// startupTrial: نفس الفكرة لبند بدء تشغيل: نعكسه، نقرا، نرجّعه، نقرا.
func startupTrial(name string) trialResult {
	key := "speed:" + name
	res := trialResult{Key: key, ID: "speed", Name: name, At: time.Now()}
	if !validStartupName(name) {
		res.Why = "اسم بند بدء التشغيل غير صالح"
		return res
	}
	rows, err := opsStartupList()
	if err != nil {
		res.Why = "مش قادر أقرا بنود بدء التشغيل: " + firstN(scrubOut(err.Error()), 120)
		return res
	}
	before, found := "", false
	for _, r := range rows {
		if r.Hive == "HKCU" && r.Name == name {
			before, found = r.State, true
			break
		}
	}
	if !found {
		res.Why = "البند مش موجود في بدء تشغيل المستخدم الحالي"
		trialPut(res)
		return res
	}
	opposite := "off"
	if before == "off" {
		opposite = "on"
	}
	if err := opsStartupSet("HKCU", name, opposite); err != nil {
		res.Why = "الكتابة نفسها فشلت: " + firstN(scrubOut(err.Error()), 120)
		res.Left = "مفيش تغيير اتأكد"
		trialPut(res)
		return res
	}
	after, afterErr := startupStateOf(name)
	restoreErr := opsStartupSet("HKCU", name, before)
	final, finalErr := startupStateOf(name)

	step := trialStep{
		Label: name, Path: startupRunPk + `\StartupApproved\Run`,
		Before: before, Wrote: opposite, Read: after, Restored: before, Final: final,
	}
	step.OK = afterErr == nil && restoreErr == nil && finalErr == nil && after == opposite && final == before
	res.Steps = append(res.Steps, step)
	if !step.OK {
		res.Left = "حالة البند الحالية: " + orAbsent(final)
		if restoreErr != nil {
			res.Why = "الرجوع فشل: " + firstN(scrubOut(restoreErr.Error()), 120)
		} else if after != opposite {
			res.Why = "الكتابة ما غيّرتش الحالة"
		} else {
			res.Why = "الرجوع رجع لكن الحالة مش زي ما كانت"
		}
	}
	res.OK = step.OK
	trialPut(res)
	return res
}

func startupStateOf(name string) (string, error) {
	rows, err := opsStartupList()
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		if r.Hive == "HKCU" && r.Name == name {
			return r.State, nil
		}
	}
	return "", nil
}

// trialForRepair: تجربة البند + سطر واحد يقول للمستخدم إيه اللي حصل.
func trialForRepair(id string) map[string]any {
	res := repairTrial(id)
	return trialJSON(res)
}

func trialJSON(res trialResult) map[string]any {
	steps := []map[string]any{}
	for _, s := range res.Steps {
		steps = append(steps, map[string]any{
			"label": s.Label, "path": s.Path, "before": s.Before, "wrote": s.Wrote,
			"read": s.Read, "restored": s.Restored, "final": s.Final, "ok": s.OK,
		})
	}
	return map[string]any{
		"ok": res.OK, "id": res.ID, "name": res.Name, "why": res.Why, "left": res.Left,
		"at": res.At.Format("2006-01-02 15:04"), "steps": steps,
	}
}

// trialStateForPanel: معلومات التجربة لكل بند في قايمة الإصلاحات.
func trialStateForPanel(key string) (bool, string, bool) {
	r, ok := trialGet(key)
	if !ok {
		return false, "", false
	}
	return r.OK, r.At.Format("2006-01-02 15:04"), true
}

func registerRepairTrial(mux *http.ServeMux) {
	mux.HandleFunc("/api/repair/selftest", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			ID        string
			Name      string
			Confirmed bool
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&in)
		if !in.Confirmed {
			js(w, map[string]any{"ok": false, "why": "مرفوض: التجربة محتاجة موافقتك الصريحة على الشاشة."})
			return
		}
		id := strings.TrimSpace(in.ID)
		if _, ok2 := repair2ByID(id); ok2 {
			res := repair2Trial(id)
			js(w, map[string]any{"ok": true, "trial": res})
			return
		}
		// 1.3.53: بند بدء تشغيل جاي من قايمة الإصلاح بنفس صيغة المعرّف.
		if strings.HasPrefix(id, startupRepairPrefix) {
			name := strings.TrimSpace(strings.TrimPrefix(id, startupRepairPrefix))
			if name == "" {
				js(w, map[string]any{"ok": false, "why": "مرفوض: اسم البند مطلوب."})
				return
			}
			out := trialJSON(startupTrial(name))
			logEv("repair-trial-startup", map[string]any{"ok": out["ok"]})
			js(w, out)
			return
		}
		if id == "speed" {
			name := strings.TrimSpace(in.Name)
			if name == "" {
				js(w, map[string]any{"ok": false, "why": "مرفوض: اسم البند مطلوب."})
				return
			}
			out := trialJSON(startupTrial(name))
			logEv("repair-trial-startup", map[string]any{"ok": out["ok"]})
			js(w, out)
			return
		}
		if _, ok := repairByID(id); !ok {
			js(w, map[string]any{"ok": false, "why": "مرفوض: بند إصلاح غير معروف."})
			return
		}
		out := trialForRepair(id)
		logEv("repair-trial", map[string]any{"id": id, "ok": out["ok"]})
		js(w, out)
	}))
}

// trialListJSON: حالة التجربة لكل بند، عشان الشاشة تقول مقفول ليه.
func trialListJSON() map[string]any {
	out := map[string]any{}
	keys := []string{}
	trialMu.Lock()
	for k := range trials {
		keys = append(keys, k)
	}
	trialMu.Unlock()
	sort.Strings(keys)
	for _, k := range keys {
		if r, ok := trialGet(k); ok {
			out[k] = map[string]any{"ok": r.OK, "at": r.At.Format("2006-01-02 15:04"), "why": r.Why, "left": r.Left}
		}
	}
	return out
}
