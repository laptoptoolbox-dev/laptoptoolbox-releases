package main

// 1.4.81: تفضية المساحة بخطوات كبيرة — الإسبات، MSOCache، وملف الترحيل.
//
// سبكي وافق على التلاتة بالاسم. كل واحدة:
//   - بتتقاس قبل (الحجم الحقيقي، ومش مقاس = «مش مقاس» مش صفر).
//   - بتتقاس بعد (الفاضي على قرص النظام، والفرق).
//   - بتتنفّذ من مسار موافقة واحد (/api/reclaim/run بموافقة صريحة + صلاحية مدير).
//   - مابتلمسش D غير في ملف الترحيل، وده مذكور في نص الكارت نفسه.
//
// حدود متعمّدة: مفيش أي برنامج بيتشال من هنا. ده قرار سبكي واحد واحد.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// reclaimAction: خطوة تفضية واحدة.
type reclaimAction struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Why         string `json:"why"`
	NeedsReboot bool   `json:"needsReboot"`
	WritesD     bool   `json:"writesD"`
	Warn        string `json:"warn"`
	Bytes       int64  `json:"bytes"`
	Measured    bool   `json:"measured"`
	MeasureWhy  string `json:"measureWhy,omitempty"`
}

// reclaimActionsList: التلاتة اللي سبكي وافق عليهم — مفيش غيرهم.
func reclaimActionsList() []reclaimAction {
	letter := sysDriveLetter()
	return []reclaimAction{
		{ID: "hibernate-off", Name: "إطفاء الإسبات (hiberfil.sys)",
			Why:         "بيفضّي ملف الإسبات على " + letter + "، والمساحة بتتحرر على طول.",
			NeedsReboot: false, WritesD: false,
			Warn: "بيوقف «الإسبات» و«البدء السريع» مع بعض، فالفتح بعد إطفاء الجهاز هيبقى أبطأ شوية. الرجوع: powercfg /h on."},
		{ID: "msocache", Name: "مسح MSOCache (كاش مثبّت أوفيس)",
			Why:         "مجلد إصلاح أوفيس على " + letter + "، ومساحته بتتحرر على طول.",
			NeedsReboot: false, WritesD: false,
			Warn: "الحذف نهائي: أي إصلاح أو تحديث لأوفيس بعد كده ممكن يطلب مصدر التثبيت (فلاشة أو ISO)."},
		{ID: "pagefile-d", Name: "نقل ملف الترحيل إلى D",
			Why:         "ملف الترحيل بياخد مساحة كبيرة على " + letter + "، ونقله لـD بيفضّيها.",
			NeedsReboot: true, WritesD: true,
			Warn: "ده الوحيد اللي بيكتب على D. التغيير مابياخدش مفعول غير بعد ريستارت، والمساحة بتتحرر بعد الريستارت مش قبله. ولو D مش متاح عند الإقلاع، ويندوز بيشتكي."},
	}
}

// reclaimFind: بند بالمعرّف.
func reclaimFind(id string) (reclaimAction, bool) {
	for _, a := range reclaimActionsList() {
		if a.ID == id {
			return a, true
		}
	}
	return reclaimAction{}, false
}

// reclaimMeasure: قياس البند دلوقتي — قراءة بس.
func reclaimMeasure(id string) (int64, bool, string) {
	if runtime.GOOS != "windows" {
		return 0, false, "القياس ده على ويندوز بس"
	}
	letter := sysDriveLetter()
	switch id {
	case "hibernate-off":
		p := letter + `:\hiberfil.sys`
		st, err := os.Stat(p)
		if err != nil {
			if os.IsNotExist(err) {
				// مش موجود = الإسبات مقفول أصلًا، وده صفر مقاس.
				return 0, true, ""
			}
			return 0, false, "مقدرتش أقرا ملف الإسبات: " + errWhy(err)
		}
		return st.Size(), true, ""
	case "msocache":
		p := letter + `:\MSOCache`
		if _, err := os.Stat(p); err != nil {
			if os.IsNotExist(err) {
				return 0, true, ""
			}
			return 0, false, "مقدرتش أقرا المجلد: " + errWhy(err)
		}
		n, _, found := dirSize(p, 25*time.Second)
		if !found {
			return 0, false, "مقدرتش أقيس المجلد"
		}
		return n, true, ""
	case "pagefile-d":
		// حجم ملف الترحيل الحالي من القرص نفسه.
		n, _, found := pagefileSize()
		if !found {
			return 0, false, "مقدرتش أقرا حجم ملف الترحيل"
		}
		return n, true, ""
	}
	return 0, false, "بند غير معروف"
}

// pagefileSize: حجم pagefile.sys على قرص النظام (نقطة استبدال للاختبار).
var pagefileSize = func() (int64, string, bool) {
	letter := sysDriveLetter()
	st, err := os.Stat(filepath.Join(letter+`:\`, "pagefile.sys"))
	if err != nil {
		return 0, "", false
	}
	return st.Size(), "", true
}

// reclaimResult: نتيجة خطوة واحدة — قبل/بعد بأرقام.
type reclaimResult struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	OK          bool     `json:"ok"`
	Before      int64    `json:"before"`
	After       int64    `json:"after"`
	Freed       int64    `json:"freed"`
	FreeBefore  int64    `json:"freeBefore"`
	FreeAfter   int64    `json:"freeAfter"`
	FreedOK     bool     `json:"freedMeasured"`
	NeedsReboot bool     `json:"needsReboot"`
	Why         string   `json:"why,omitempty"`
	Steps       []string `json:"steps"`
}

// reclaimRunOne: بينفّذ بند واحد. القراءة قبل/بعد حقيقية من القرص.
func reclaimRunOne(id string) reclaimResult {
	a, ok := reclaimFind(id)
	res := reclaimResult{ID: id, NeedsReboot: a.NeedsReboot}
	if !ok {
		res.Why = "بند غير معروف"
		return res
	}
	res.Name = a.Name
	if runtime.GOOS != "windows" {
		res.Why = "التنفيذ ده على ويندوز بس"
		return res
	}
	if !isElevated() {
		res.Why = errNotElevated
		return res
	}
	letter := sysDriveLetter()
	freeBefore, _, freeOK := freeBytes(letter + `:\`)
	res.FreeBefore, res.FreedOK = freeBefore, freeOK
	res.Before, _, _ = reclaimMeasure(id)

	var stepErr error
	switch id {
	case "hibernate-off":
		out, code := runPSRaw(`$ErrorActionPreference='Stop'; powercfg /h off; if (Test-Path "$env:SystemDrive\hiberfil.sys") { 'STILL_THERE' } else { 'GONE' }`, 2*time.Minute)
		res.Steps = append(res.Steps, "powercfg /h off (كود "+itoa(code)+")")
		if strings.Contains(out, "GONE") {
			res.Steps = append(res.Steps, "hiberfil.sys اتشال")
		} else if strings.Contains(out, "STILL_THERE") {
			stepErr = errString("الملف لسه موجود بعد الأمر")
		} else if code != 0 {
			stepErr = errString("ويندوز رفض الأمر: " + lastN(strings.TrimSpace(out), 200))
		}
	case "msocache":
		p := letter + `:\MSOCache`
		if err := os.RemoveAll(p); err != nil {
			stepErr = err
		} else {
			res.Steps = append(res.Steps, "اتمسح المجلد "+p)
		}
	case "pagefile-d":
		script := `$ErrorActionPreference='Stop'
$cs = Get-WmiObject Win32_ComputerSystem
if ($cs.AutomaticManagedPagefile) { $cs.AutomaticManagedPagefile = $false; $cs.Put() | Out-Null }
$sys = "$env:SystemDrive\pagefile.sys"
$pf = Get-WmiObject Win32_PageFileSetting -Filter "Name='$sys'"
if ($pf) { $pf.Delete() }
Set-WmiInstance -Class Win32_PageFileSetting -Arguments @{Name='D:\pagefile.sys'; InitialSize=0; MaximumSize=0} | Out-Null
'PAGEFILE_SET'`
		out, code := runPSRaw(script, 3*time.Minute)
		res.Steps = append(res.Steps, "إعداد ملف الترحيل على D (كود "+itoa(code)+")")
		if !strings.Contains(out, "PAGEFILE_SET") {
			stepErr = errString("ويندوز مارجّعش تأكيد الإعداد: " + lastN(strings.TrimSpace(out), 200))
		}
	default:
		stepErr = errString("بند غير معروف")
	}

	freeAfter, _, freeAfterOK := freeBytes(letter + `:\`)
	res.FreeAfter = freeAfter
	res.After, _, _ = reclaimMeasure(id)
	if stepErr != nil {
		res.Why = errWhy(stepErr)
	} else {
		res.OK = true
	}
	// الفرق: من الحجم (قبل-بعد) لو الاتنين مقاسين، وإلا من فاضي القرص.
	if res.Before > 0 && res.After >= 0 && res.Before >= res.After {
		res.Freed = res.Before - res.After
	} else if freeOK && freeAfterOK && freeAfter >= freeBefore {
		res.Freed = freeAfter - freeBefore
	} else {
		res.FreedOK = false
	}
	logEv("reclaim", map[string]any{"id": id, "ok": res.OK, "before": res.Before,
		"after": res.After, "freed": res.Freed, "freeBefore": res.FreeBefore,
		"freeAfter": res.FreeAfter, "reboot": res.NeedsReboot, "why": lastN(res.Why, 200)})
	return res
}

// errString: خطأ بسيط بنص عربي.
type errString string

func (e errString) Error() string { return string(e) }

// registerReclaim: قراءة + تنفيذ بموافقة صريحة.
func registerReclaim(mux *http.ServeMux) {
	mux.HandleFunc("/api/reclaim/list", guard(func(w http.ResponseWriter, r *http.Request) {
		items := []reclaimAction{}
		for _, a := range reclaimActionsList() {
			b, m, why := reclaimMeasure(a.ID)
			a.Bytes, a.Measured, a.MeasureWhy = b, m, why
			items = append(items, a)
		}
		letter := sysDriveLetter()
		free, total, ok := freeBytes(letter + `:\`)
		js(w, map[string]any{"ok": true, "drive": letter, "free": free, "total": total,
			"freeMeasured": ok, "items": items, "elevated": isElevated()})
	}))
	mux.HandleFunc("/api/reclaim/run", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			ID        string
			Confirmed bool
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in)
		a, ok := reclaimFind(in.ID)
		if !ok || !in.Confirmed {
			jerr(w, http.StatusBadRequest, "مرفوض: تلزم موافقة صريحة، والبند لازم يكون واحدًا من البنود المعروفة.")
			return
		}
		res := reclaimRunOne(a.ID)
		js(w, res)
	}))
}
