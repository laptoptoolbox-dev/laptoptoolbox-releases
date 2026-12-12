package main

// 1.3.40: سجل الإصلاحات — القسم اللي بيغيّر حاجة فعلية على الجهاز.
//
// قواعد البند الواحد:
//  1. قيمة أو قيمتين في حساب المستخدم (HKCU) بس. مفيش مفاتيح نظام ومفيش ملفات.
//  2. مفيش تنفيذ من غير موافقة صريحة على الشاشة (Confirmed).
//  3. بعد الكتابة بنقرا القيمة تاني من الجهاز. لو اللي رجع مش اللي كتبناه،
//     العملية بتفشل ومفيش بند بيتسجّل في كارت التراجع — يعني مفيش «تم» غير مقيس.
//  4. الحالة القديمة بتتسجّل بالظبط، والتراجع بيرجّعها؛ ولو القيمة ما كانتش
//     موجودة أصلًا، التراجع بيمسحها. وبعد التراجع بنقرا تاني ونتأكد.
//
// اللي مش مقيس هنا وهنقوله صريح: أثر البند على السرعة على جهاز حقيقي. السطر
// ده مكتوب مرة واحدة تحت عنوان القسم، مش متكرر على كل كارت.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// bestPerfMaskHex: القناع القياسي لـ«أفضل أداء» في UserPreferencesMask.
// المقارنة بتحصل على الشكل السداسي ده بالظبط.
const bestPerfMaskHex = "9012038010000000"

type repairDef struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	What         string `json:"what"`
	Risk         string `json:"risk"`
	NeedsRestart bool   `json:"needs_restart"`
}

// repairCatalog: البنود المعروضة. أي بند مش هنا بيترفض في التنفيذ والتراجع،
// فاللي مش متأكد منه مابيدخلش الشاشة من الأساس.
var repairCatalog = []repairDef{
	{
		ID:           "bgapps",
		Title:        "إيقاف تطبيقات الخلفية",
		What:         "قيمة واحدة في حسابك: GlobalUserDisabled = 1 تحت HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\BackgroundAccessApplications. مفيش أي تطبيق بيتمسح، ومفيش ملف بيتغيّر.",
		Risk:         "تطبيقات ويندوز الحديثة بتقف عن العمل في الخلفية، فالإشعارات والمزامنة بتتأخر لحد ما تفتح التطبيق بنفسك.",
		NeedsRestart: true,
	},
	{
		ID:           "fx",
		Title:        "تقليل مؤثرات الواجهة",
		What:         "قيمتين في حسابك: VisualFXSetting = 2 وUserPreferencesMask على مجموعة «أفضل أداء» تحت HKCU. مفيش ملف نظام بيتغيّر.",
		Risk:         "شكل ويندوز يبقى أبسط: الحركات والتظليل والشفافية بتختفي. الإحساس بالجهاز بيبقى أسرع في التعامل حتى لو الأرقام ما اتغيرتش.",
		NeedsRestart: true,
	},
}

func repairByID(id string) (repairDef, bool) {
	for _, r := range repairCatalog {
		if r.ID == id {
			return r, true
		}
	}
	return repairDef{}, false
}

// repairState الحالة اللي بتتقرا من الجهاز.
type repairState struct {
	Applied bool   `json:"applied"`
	Now     string `json:"now"`
	Mask    string `json:"mask"`
	Err     string `json:"err"`
}

// نقاط الاستبدال: الاختبار بيحقنها، والتنفيذ الحقيقي هو اللي تحت.
var (
	opsRepairState   = repairStateReal
	opsRepairApply   = repairApplyReal
	opsRepairRestore = repairRestoreReal
)

func normalizeMask(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, ",", "")
	return s
}

func repairStateReal(id string) (repairState, error) {
	if _, ok := repairByID(id); !ok {
		return repairState{}, errors.New("بند إصلاح غير معروف")
	}
	out, ok, why := opsPS2Why("repstate", id, 40*time.Second)
	if !ok {
		if why == "" {
			why = "النظام ماردّش"
		}
		return repairState{}, errors.New(why)
	}
	var raw struct {
		Applied bool   `json:"applied"`
		Now     string `json:"now"`
		Mask    string `json:"mask"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &raw); err != nil {
		return repairState{}, errors.New("رد قراءة حالة الإصلاح غير مفهوم")
	}
	return repairState{Applied: raw.Applied, Now: raw.Now, Mask: raw.Mask}, nil
}

// repairApplyReal بينفّذ البند وبيرجّع الحالة القديمة كنص جاهز للتراجع.
func repairApplyReal(id string) (string, error) {
	if _, ok := repairByID(id); !ok {
		return "", errors.New("بند إصلاح غير معروف")
	}
	out, ok, why := opsPS2Why("repset", id, 60*time.Second)
	if !ok {
		if why == "" {
			why = "النظام ماردّش"
		}
		return "", errors.New(why)
	}
	var raw struct {
		Prior string `json:"prior"`
		Now   string `json:"now"`
		Mask  string `json:"mask"`
		Want  string `json:"want"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &raw); err != nil {
		return "", errors.New("رد تنفيذ الإصلاح غير مفهوم")
	}
	// القراءة بعد الكتابة هي الحكم. مش بنفترض إن الأمر نجح لأنه رجع صفر.
	if strings.TrimSpace(raw.Now) != strings.TrimSpace(raw.Want) {
		return "", errors.New("القيمة اللي رجعت من القراءة مش اللي كتبتها، فالبند ما اتحفظش")
	}
	if id == "fx" && normalizeMask(raw.Mask) != bestPerfMaskHex {
		return "", errors.New("قناع مؤثرات الواجهة ما اتغيّرش زي المتوقع")
	}
	if !validRepairPrior(id, raw.Prior) {
		return "", errors.New("مش قادر أحدد الحالة القديمة بدقة، فمفيش تنفيذ ومفيش تراجع")
	}
	return raw.Prior, nil
}

// validRepairPrior بيرفض أي حالة قديمة مش من الشكل المعروف، قبل ما توصل للريجستري.
func validRepairPrior(id, prior string) bool {
	var p struct {
		V string `json:"v"`
		M string `json:"m"`
	}
	if json.Unmarshal([]byte(prior), &p) != nil {
		return false
	}
	okV := p.V == "absent" || p.V == "0" || p.V == "1" || p.V == "2" || p.V == "3"
	if !okV {
		return false
	}
	if id == "bgapps" {
		return p.M == "" && p.V != "2" && p.V != "3"
	}
	if id == "fx" {
		if p.M == "absent" || p.M == "" {
			return true
		}
		m := normalizeMask(p.M)
		if len(m) != 16 {
			return false
		}
		for _, c := range m {
			if !strings.ContainsRune("0123456789abcdef", c) {
				return false
			}
		}
		return true
	}
	return false
}

func repairRestoreReal(id, prior string) error {
	if _, ok := repairByID(id); !ok {
		return errors.New("بند إصلاح غير معروف")
	}
	if !validRepairPrior(id, prior) {
		return errors.New("الحالة القديمة المسجّلة غير صالحة، فالتراجع ما اتنفّذش")
	}
	out, ok, why := opsPS2Why("repback", id+"|"+prior, 60*time.Second)
	if !ok {
		if why == "" {
			why = "النظام ماردّش"
		}
		return errors.New("فشل التراجع: " + why)
	}
	var raw struct {
		Now  string `json:"now"`
		Mask string `json:"mask"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &raw); err != nil {
		return errors.New("رد التراجع غير مفهوم")
	}
	var p struct {
		V string `json:"v"`
		M string `json:"m"`
	}
	json.Unmarshal([]byte(prior), &p)
	if strings.TrimSpace(raw.Now) != p.V {
		return errors.New("التراجع رجع لكن القيمة مش زي ما كانت")
	}
	if id == "fx" && p.M != "" && p.M != "absent" && normalizeMask(raw.Mask) != normalizeMask(p.M) {
		return errors.New("التراجع رجع القيمة لكن قناع المؤثرات مش زي ما كان")
	}
	return nil
}

// repairItemJSON: بند واحد زي ما بيتعرض. err مش فاضي = الحالة مش مقروءة،
// والبند مايتنفّذش من الشاشة قبل ما تتقرا.
func repairItemJSON(r repairDef, st repairState, errText string) map[string]any {
	return map[string]any{
		"id": r.ID, "title": r.Title, "what": r.What, "risk": r.Risk,
		"needs_restart": r.NeedsRestart,
		"applied":       st.Applied, "now": st.Now, "err": errText,
	}
}

// repairList: كل البنود بحالتها. بنود مش مقروءة بتظهر بسببها مش مخفية.
// 1.3.53: بنود بدء التشغيل بقت جوه قايمة الإصلاح نفسها.
//
// قبل كده كانت في قسم تاني، فالمستخدم كان لازم يعرف إن «الإصلاح» في تاب
// و«بدء التشغيل» في تاب تاني. المحرّك واحد: نفس التجربة (تطبيق ورجوع وقراءة)،
// ونفس كارت التراجع. الفرق إن المعرّف هنا بيبدأ بـ startup: والنص بيقول إن
// البند بيتقفل من الإقلاع مش بيتشال من الجهاز.
const startupRepairPrefix = "startup:"

// startupRowsForRepair: نقطة استبدال للاختبار. لو القراءة فشلت بترجع فاضي،
// والقسم بيفضل يعرض بنود الإصلاح العادية من غير ضجيج.
var startupRowsForRepair = startupList

func startupRepairItems() []map[string]any {
	rows, err := startupRowsForRepair()
	if err != nil {
		return nil
	}
	out := []map[string]any{}
	for _, x := range rows {
		if x.Hive != "HKCU" {
			continue
		}
		id := startupRepairPrefix + x.Name
		tok, tat, tseen := trialStateForPanel("speed:" + x.Name)
		item := map[string]any{
			"id":        id,
			"title":     "بدء التشغيل: " + x.Name,
			"what":      "قيمة واحدة في حسابك تحت HKCU\\...\\Run: البند بيتقفل من الإقلاع، والبرنامج نفسه مايتشالش من الجهاز ومايتغيّرش.",
			"risk":      "البرنامج مش هيفتح لوحده مع ويندوز؛ هتفتحه إنت لما تحتاجه. أي حاجة بتشتغل مع الإقلاع (تحديث تلقائي أو مزامنة) هتتأجل لحد ما تفتحه.",
			"applied":   x.State == "off",
			"state":     x.State,
			"kind":      "startup",
			"tested":    tok,
			"test_at":   tat,
			"test_seen": tseen,
		}
		if tr, seen := trialGet("speed:" + x.Name); seen && !tr.OK {
			item["test_why"] = tr.Why
			item["test_left"] = tr.Left
		}
		out = append(out, item)
	}
	return out
}

func repairList() ([]map[string]any, int) {
	out := []map[string]any{}
	runnable := 0
	for _, r := range repairCatalog {
		st, err := opsRepairState(r.ID)
		errText := ""
		if err != nil {
			errText = firstN(scrubOut(err.Error()), 140)
		} else if !st.Applied {
			runnable++
		}
		item := repairItemJSON(r, st, errText)
		tok, tat, tseen := trialStateForPanel(r.ID)
		item["tested"] = tok
		item["test_at"] = tat
		item["test_seen"] = tseen
		if tr, seen := trialGet(r.ID); seen && !tr.OK {
			item["test_why"] = tr.Why
			item["test_left"] = tr.Left
		}
		out = append(out, item)
	}
	for _, it := range startupRepairItems() {
		if it["applied"] != true && it["err"] == nil {
			runnable++
		}
		out = append(out, it)
	}
	// 1.4.3: البنود الجديدة بنفس القواعد: تجربة ناجحة قبل التنفيذ، وتراجع مسجّل.
	for _, it := range repair2List() {
		if it["applied"] != true && it["err"] == nil {
			if tok, _, seen := trialStateForPanel(it["id"].(string)); seen && tok {
				runnable++
			}
		}
		out = append(out, it)
	}
	return out, runnable
}

func registerRepairs(mux *http.ServeMux) {
	mux.HandleFunc("/api/repair/list", guard(func(w http.ResponseWriter, r *http.Request) {
		items, runnable := repairList()
		js(w, map[string]any{"ok": true, "items": items, "runnable": runnable})
	}))

	mux.HandleFunc("/api/repair/apply", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			ID        string
			Confirmed bool
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&in)
		id := strings.TrimSpace(in.ID)
		if !in.Confirmed {
			js(w, map[string]any{"ok": false, "why": "مرفوض: تلزم موافقة صريحة على الشاشة."})
			return
		}
		if strings.HasPrefix(id, startupRepairPrefix) {
			applyStartupRepair(w, id)
			return
		}
		if d2, ok2 := repair2ByID(id); ok2 {
			applyRepair2(w, id, d2)
			return
		}
		if _, ok := repairByID(id); !ok {
			js(w, map[string]any{"ok": false, "why": "مرفوض: بند إصلاح غير معروف."})
			return
		}
		js(w, repairApplyCatalogConfirmed(id))
	}))
}

// repairApplyCatalogConfirmed: تنفيذ بند من كتالوج الإصلاح. مستخدم من اللوحة
// (بعد موافقة صريحة) ومن القناة (بعد موافقة المستخدم على الشاشة) — نفس الكود
// بالظبط، عشان مفيش نسختين من قواعد الأمان.
func repairApplyCatalogConfirmed(id string) map[string]any {
	// البند مقفول لحد ما «جرّب وارجّع» ينجح على الجهاز ده.
	if ok, why := trialGate(id); !ok {
		return map[string]any{"ok": false, "why": why}
	}
	// لو مطبّق خلاص، مفيش تنفيذ تاني: التراجع هو الخطوة المتاحة.
	st, err := opsRepairState(id)
	if err == nil && st.Applied {
		return map[string]any{"ok": false, "why": "البند مطبّق بالفعل. التراجع من كارت التراجع."}
	}
	prior, err := opsRepairApply(id)
	if err != nil {
		logEv("repair-apply-failed", map[string]any{"id": id})
		return map[string]any{"ok": false, "why": "مقدرتش أنفّذ البند: " + firstN(errWhy(err), 140)}
	}
	undoID := undoAddRepair(id, prior)
	logEv("repair-apply", map[string]any{"id": id})
	if def, ok := repairByID(id); ok {
		appendOpsLog(opEntry{Kind: "repair", Item: def.Title, OK: true, UndoID: undoID})
	}
	return map[string]any{"ok": true, "undo_id": undoID, "applied": true}
}

// applyStartupRepair: إيقاف بند بدء تشغيل من داخل قايمة الإصلاح، بنفس قواعد
// قسم التسريع: موافقة على الشاشة، تجربة ناجحة، قراءة الحالة قبل، وتسجيل
// التراجع بالقيمة القديمة.
func applyStartupRepair(w http.ResponseWriter, id string) {
	name := strings.TrimSpace(strings.TrimPrefix(id, startupRepairPrefix))
	if name == "" || len(name) > 200 {
		js(w, map[string]any{"ok": false, "why": "مرفوض: اسم البند غير صالح."})
		return
	}
	if ok, why := trialGate("speed:" + name); !ok {
		js(w, map[string]any{"ok": false, "why": why})
		return
	}
	rows, err := startupRowsForRepair()
	if err != nil {
		js(w, map[string]any{"ok": false, "why": "مش قادر أقرا بنود بدء التشغيل: " + firstN(errWhy(err), 120)})
		return
	}
	before := ""
	found := false
	for _, x := range rows {
		if x.Hive == "HKCU" && x.Name == name {
			before, found = x.State, true
			break
		}
	}
	if !found {
		js(w, map[string]any{"ok": false, "why": "البند مش موجود في بدء تشغيل المستخدم الحالي."})
		return
	}
	if before == "off" {
		js(w, map[string]any{"ok": false, "why": "البند متقفل بالفعل. التراجع من كارت التراجع."})
		return
	}
	if err := startupSet("HKCU", name, "off"); err != nil {
		logEv("repair-startup-apply-failed", nil)
		js(w, map[string]any{"ok": false, "why": "مقدرتش أعدّل البند: " + firstN(errWhy(err), 120)})
		return
	}
	undoID := undoAddSpeed(name, "HKCU", before)
	logEv("repair-startup-apply", map[string]any{"before": before})
	appendOpsLog(opEntry{Kind: "startup", Item: name, OK: true, UndoID: undoID})
	js(w, map[string]any{"ok": true, "before": before, "after": "off", "undo_id": undoID, "applied": true})
}

// applyRepair2: تنفيذ بند من البنود الجديدة، بنفس بوابات البنود القديمة:
// موافقة على الشاشة (اتأكدت قبل النداء)، تجربة ناجحة، وقراءة الحالة قبل.
func applyRepair2(w http.ResponseWriter, id string, def repair2Def) {
	if ok, why := trialGate(id); !ok {
		js(w, map[string]any{"ok": false, "why": why})
		return
	}
	st, err := opsRepair2State(id)
	if err != nil {
		js(w, map[string]any{"ok": false, "why": "مش قادر أقرا حالة البند: " + firstN(errWhy(err), 120)})
		return
	}
	if st.Applied {
		js(w, map[string]any{"ok": false, "why": "البند مطبّق بالفعل. التراجع من كارت التراجع."})
		return
	}
	prior, measured, err := opsRepair2Apply(id)
	if err != nil {
		logEv("repair2-apply-failed", map[string]any{"id": id})
		js(w, map[string]any{"ok": false, "why": "مقدرتش أنفّذ البند: " + firstN(errWhy(err), 140)})
		return
	}
	undoID := undoAddRepair(id, prior)
	logEv("repair2-apply", map[string]any{"id": id})
	appendOpsLog(opEntry{Kind: "repair", Item: def.Title, OK: true, UndoID: undoID})
	js(w, map[string]any{"ok": true, "undo_id": undoID, "applied": true, "measured": measured,
		"before": st.Now, "after": st.Want})
}
