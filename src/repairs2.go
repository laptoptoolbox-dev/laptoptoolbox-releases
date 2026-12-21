package main

// 1.4.3: توسيع الإصلاحات الحقيقية — من بندين لتلاتة زيادة.
//
// كل بند هنا بيغيّر حاجة على الجهاز فعلًا، وكل واحد ليه:
//   • قراءة حالة من الجهاز قبل أي كتابة،
//   • قيمة مطلوبة واحدة واضحة،
//   • الحالة القديمة محفوظة نصًا عشان التراجع،
//   • قراءة تانية بعد الكتابة، والقراءة هي الحكم مش نجاح الأمر،
//   • قياس فرق قبل/بعد اللي بيتقاس فعلًا (مساحة القرص لبند السكون).
//
// البنود القديمة (bgapps، fx) سايبها زي ما هي في مسارها المجرّب، والجديد هنا
// في سكربتات لوحدها (rep2*) عشان أي عيب هنا ما يلمسش اللي اتفحص قبل كده.

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

type repair2Def struct {
	ID           string
	Title        string
	What         string
	Risk         string
	NeedsRestart bool
	Admin        bool
}

// repair2Catalog: البنود الجديدة. أي بند مش هنا بيترفض في التنفيذ والتراجع.
var repair2Catalog = []repair2Def{
	{
		ID:    "hibernate",
		Title: "إيقاف وضع السكون (يحرّر مساحة على القرص)",
		What:  "أمر ويندوز الرسمي powercfg /h off: بيقفل ملف hiberfil.sys وبيحرّر مساحته من القرص C:.",
		Risk:  "وضع السكون (Hibernate) والبدء السريع بيقفوا. التراجع بأمر powercfg /h on ويرجّعهم بمساحتهم.",
		Admin: true,
	},
	{
		ID:    "powerplan",
		Title: "خطة الطاقة: أداء عالٍ",
		What:  "تحويل خطة الطاقة النشطة لخطة «أداء عالٍ» الرسمية في ويندوز، والخطة القديمة بتتحفظ بالاسم والمعرّف.",
		Risk:  "استهلاك البطارية بيزيد على اللابتوب. التراجع بيرجّع نفس الخطة القديمة بمعرّفها.",
		Admin: true,
	},
	{
		ID:    "menudelay",
		Title: "استجابة القوائم أسرع",
		What:  "قيمة واحدة في حسابك: MenuShowDelay = 0 بدل ٤٠٠ مللي ثانية، فالقوائم بتفتح على طول.",
		Risk:  "القوائم بتفتح فورًا بدل ما تتنطر شوية. التراجع بيرجّع القيمة القديمة.",
	},
	{
		ID:    "taskbaranim",
		Title: "إيقاف حركات شريط المهام",
		What:  "قيمة واحدة في حسابك: TaskbarAnimations = 0.",
		Risk:  "حركة فتح وإغلاق نوافذ شريط المهام بتختفي. التراجع بيرجّع القيمة القديمة.",
	},
}

func repair2ByID(id string) (repair2Def, bool) {
	for _, r := range repair2Catalog {
		if r.ID == id {
			return r, true
		}
	}
	return repair2Def{}, false
}

var (
	opsRepair2State   = repair2StateReal
	opsRepair2Apply   = repair2ApplyReal
	opsRepair2Restore = repair2RestoreReal
)

type repair2State struct {
	Applied bool   `json:"applied"`
	Now     string `json:"now"`
	Want    string `json:"want"`
	Err     string `json:"err"`
}

func repair2StateReal(id string) (repair2State, error) {
	if _, ok := repair2ByID(id); !ok {
		return repair2State{}, errors.New("بند إصلاح غير معروف")
	}
	out, ok, why := opsPS2Why("rep2state", id, 40*time.Second)
	if !ok {
		if why == "" {
			why = "النظام ماردّش"
		}
		return repair2State{}, errors.New(why)
	}
	var raw struct {
		Applied bool   `json:"applied"`
		Now     string `json:"now"`
		Want    string `json:"want"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &raw); err != nil {
		return repair2State{}, errors.New("رد قراءة الحالة غير مفهوم")
	}
	return repair2State{Applied: raw.Applied, Now: raw.Now, Want: raw.Want}, nil
}

// repair2ApplyReal بيرجّع (الحالة القديمة للتراجع، قياس فعلي قبل/بعد، خطأ).
func repair2ApplyReal(id string) (prior string, measured string, err error) {
	def, ok := repair2ByID(id)
	if !ok {
		return "", "", errors.New("بند إصلاح غير معروف")
	}
	var freeBefore int64
	freeOKBefore := false
	if id == "hibernate" {
		freeBefore, _, freeOKBefore = freeBytes(systemDriveRoot())
	}
	out, ok2, why := opsPS2Why("rep2set", id, 90*time.Second)
	if !ok2 {
		if why == "" {
			why = "النظام ماردّش"
		}
		return "", "", errors.New(why)
	}
	var raw struct {
		Prior string `json:"prior"`
		Now   string `json:"now"`
		Want  string `json:"want"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &raw); err != nil {
		return "", "", errors.New("رد تنفيذ الإصلاح غير مفهوم")
	}
	if strings.TrimSpace(raw.Now) != strings.TrimSpace(raw.Want) {
		return "", "", errors.New("القراءة بعد التنفيذ مش زي القيمة المطلوبة، فالبند ما اتحفظش")
	}
	if !validRepair2Prior(id, raw.Prior) {
		return "", "", errors.New("مش قادر أحدد الحالة القديمة بدقة، فمفيش تنفيذ ومفيش تراجع")
	}
	if id == "hibernate" && freeOKBefore {
		if freeAfter, _, ok3 := freeBytes(systemDriveRoot()); ok3 {
			d := freeAfter - freeBefore
			if d >= 0 {
				measured = "المساحة الفاضية زادت " + fmtB(float64(d)) + " (" + fmtB(float64(freeBefore)) + " ← " + fmtB(float64(freeAfter)) + ")."
			} else {
				measured = "المساحة الفاضية نقصت " + fmtB(float64(-d)) + " — غالبًا ملفات تانية اتكتبت في نفس الوقت."
			}
		}
	}
	if measured == "" && def.ID == "powerplan" {
		measured = "خطة الطاقة النشطة بقت " + raw.Now + " (كانت " + raw.Prior + ")."
	}
	return raw.Prior, measured, nil
}

// validRepair2Prior: بيرفض أي حالة قديمة مش من الشكل المعروف قبل ما توصل للسكربت.
func validRepair2Prior(id, prior string) bool {
	p := strings.TrimSpace(prior)
	switch id {
	case "hibernate", "taskbaranim":
		return p == "absent" || p == "0" || p == "1"
	case "menudelay":
		if p == "absent" {
			return true
		}
		n, err := strconv.Atoi(p)
		return err == nil && n >= 0 && n <= 20000
	case "powerplan":
		return p == "absent" || guidPattern(p)
	}
	return false
}

func guidPattern(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdef", c) {
				return false
			}
		}
	}
	return true
}

func repair2RestoreReal(id, prior string) error {
	if _, ok := repair2ByID(id); !ok {
		return errors.New("بند إصلاح غير معروف")
	}
	if !validRepair2Prior(id, prior) {
		return errors.New("الحالة القديمة المسجّلة غير صالحة، فالتراجع ما اتنفّذش")
	}
	out, ok, why := opsPS2Why("rep2back", id+"|"+prior, 90*time.Second)
	if !ok {
		if why == "" {
			why = "النظام ماردّش"
		}
		return errors.New("فشل التراجع: " + why)
	}
	var raw struct {
		Now  string `json:"now"`
		Want string `json:"want"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &raw); err != nil {
		return errors.New("رد التراجع غير مفهوم")
	}
	if strings.TrimSpace(raw.Now) != strings.TrimSpace(raw.Want) {
		return errors.New("التراجع اتنفّذ بس القراءة مش زي القيمة القديمة")
	}
	return nil
}

// repair2List: البنود الجديدة بنفس شكل اللي الواجهة بتقراه.
func repair2List() []map[string]any {
	out := []map[string]any{}
	for _, d := range repair2Catalog {
		it := map[string]any{
			"id": d.ID, "title": d.Title, "what": d.What, "risk": d.Risk,
			"restart": d.NeedsRestart, "admin": d.Admin, "kind": "repair",
		}
		st, err := opsRepair2State(d.ID)
		if err != nil {
			it["applied"] = false
			it["err"] = firstN(scrubOut(err.Error()), 140)
			it["state"] = "unknown"
		} else {
			it["applied"] = st.Applied
			it["state"] = "known"
			it["now"] = st.Now
			it["want"] = st.Want
			if tok, at, seen := trialStateForPanel(d.ID); seen {
				it["tested"] = tok
				it["test_at"] = at
				it["test_seen"] = true
			}
		}
		out = append(out, it)
	}
	return out
}

// expectedAfterRestore: القيمة اللي لازم تتقرا بعد التراجع. للسكون الحالة
// الأصلية لو مش موجودة هي «مفعّل» (1)، مش absent — عشان كده المقارنة مش مع prior.
func expectedAfterRestore(id, prior string) (string, bool) {
	switch id {
	case "hibernate":
		if prior == "0" {
			return "0", true
		}
		return "1", true
	case "powerplan":
		if guidPattern(prior) {
			return prior, true
		}
		return "", false
	case "menudelay", "taskbaranim":
		return prior, true
	}
	return "", false
}

func repair2StepMeta(id string) (label, path string) {
	switch id {
	case "hibernate":
		return "HibernateEnabled", `HKLM:\SYSTEM\CurrentControlSet\Control\Power`
	case "powerplan":
		return "خطة الطاقة النشطة", "powercfg /getactivescheme"
	case "menudelay":
		return "MenuShowDelay", `HKCU:\Control Panel\Desktop`
	case "taskbaranim":
		return "TaskbarAnimations", `HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`
	}
	return id, ""
}

// repair2Trial: «جرّب وارجّع» لبند جديد — كتابة، قراءة، رجوع، قراءة تانية.
// البند بيفضل مقفول لحد ما التجربة تنجح، زي البنود القديمة بالظبط.
func repair2Trial(id string) trialResult {
	def, ok := repair2ByID(id)
	if !ok {
		return trialResult{Key: id, ID: id, Why: "بند إصلاح غير معروف", At: time.Now()}
	}
	res := trialResult{Key: id, ID: id, Name: def.Title, At: time.Now()}
	before, err := opsRepair2State(id)
	if err != nil {
		res.Why = "مش قادر أقرا الحالة قبل التجربة: " + firstN(scrubOut(err.Error()), 120)
		trialPut(res)
		return res
	}
	prior, measured, err := opsRepair2Apply(id)
	if err != nil {
		res.Why = "الكتابة نفسها فشلت: " + firstN(scrubOut(err.Error()), 120)
		res.Left = "مفيش تغيير اتأكد — الكتابة ما اتمّتش"
		trialPut(res)
		return res
	}
	after, afterErr := opsRepair2State(id)
	restoreErr := opsRepair2Restore(id, prior)
	final, finalErr := opsRepair2State(id)
	label, path := repair2StepMeta(id)
	step := trialStep{
		Label: label, Path: path,
		Before: orAbsent(before.Now), Wrote: after.Want, Read: orAbsent(after.Now),
		Restored: orAbsent(prior), Final: orAbsent(final.Now),
	}
	want, comparable := expectedAfterRestore(id, prior)
	step.OK = restoreErr == nil && afterErr == nil && finalErr == nil
	if step.OK && comparable {
		step.OK = strings.TrimSpace(final.Now) == strings.TrimSpace(want)
	}
	res.Steps = append(res.Steps, step)
	if measured != "" {
		res.Left = measured
	}
	if !step.OK {
		if finalErr != nil || afterErr != nil {
			res.Left = "مش قادر أقرا القيمة الحالية"
			res.Why = "القراءة بعد التنفيذ أو بعد الرجوع فشلت"
		} else if restoreErr != nil {
			res.Why = "الرجوع فشل: " + firstN(scrubOut(restoreErr.Error()), 120)
			res.Left = "القيمة الحالية: " + orAbsent(final.Now)
		} else {
			res.Why = "الرجوع رجع لكن القيمة مش زي ما كانت"
			res.Left = "القيمة الحالية: " + orAbsent(final.Now)
		}
	}
	trialPut(res)
	return res
}
