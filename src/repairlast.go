package main

// 1.4.54: أمر «repair-last» — نتيجة آخر إصلاح/تحديث مقروءة من السجل على القرص.
//
// المشكلة اللي حصلت فعلًا (18 ديسمبر): مسار الإصلاح اشتغل في جلسة، والبرنامج
// قفل، فحالة المسار في الذاكرة اتمسحت ومبقى فيه أي أمر بيقول نتيجة sfc.
// السطور موجودة في app.log — هنا بنقراها ونعرضها بالعربي.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// logEvent: سطر واحد من app.log.
type logEvent struct {
	T  time.Time
	Ev string
	M  map[string]any
}

// readLogEvents: كل السجل — app.log.1 (الأقدم) بعدين app.log.
// 1.4.54 (مراجعة QA): القراءة كانت آخر ٥١٢ كيلو بس، فملف كبير فيه إصلاح
// مكتمل كان بيرجع «مفيش سجل». دلوقتي بنقرا الملفين، ولو فيه قطع بنقول.
func readLogEvents(maxBytes int64) []logEvent {
	p := filepath.Join(dataDirPath(), "app.log")
	b, err := os.ReadFile(p)
	if err != nil {
		b = nil
	}
	// 1.4.54 (مراجعة QA): التدوير بيسيب .1 و.2 و.3 — بنقرا كلهم من الأقدم.
	for _, suf := range []string{".3", ".2", ".1"} {
		if bak, berr := os.ReadFile(p + suf); berr == nil {
			b = append(bak, b...)
		}
	}
	if b == nil {
		return nil
	}
	if maxBytes > 0 && int64(len(b)) > maxBytes {
		b = b[int64(len(b))-maxBytes:]
	}
	out := []logEvent{}
	for _, ln := range strings.Split(string(b), "\n") {
		s := strings.TrimSpace(ln)
		if s == "" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(s), &m) != nil {
			continue
		}
		ev, _ := m["ev"].(string)
		if ev == "" {
			continue
		}
		e := logEvent{Ev: ev, M: m}
		if v, ok := m["t"].(string); ok {
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				e.T = t
			}
		}
		out = append(out, e)
	}
	return out
}

// repairLastLine: سطر عربي لنتيجة آخر إصلاح وآخر تحديث من السجل.
// بيرجع (السطر، فيه حاجة ولا لأ).
func repairLastLine(events []logEvent) (string, bool) {
	// آخر بداية مسار إصلاح
	start := -1
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Ev == "repair-flow-start" {
			start = i
			break
		}
	}
	flow := ""
	if start >= 0 {
		parts := []string{}
		restore := ""
		sfc := ""
		heal := ""
		fail := ""
		done := false
		for _, e := range events[start:] {
			switch e.Ev {
			case "repair-flow-restore":
				if w, ok := e.M["when"].(string); ok && w != "" {
					restore = scrubOut(w)
				}
			case "repair-flow-sfc":
				sfc = "sfc كود " + logNum(e.M["code"])
				if v, ok := e.M["verdict"].(string); ok && v != "" {
					sfc += " — " + scrubOut(v)
				}
			case "repair-flow-heal":
				heal = "restorehealth كود " + logNum(e.M["code"])
			case "repair-flow-fail":
				step, _ := e.M["step"].(string)
				why, _ := e.M["why"].(string)
				fail = "وقف عند " + flowStepArabic(step) + ": " + firstN(scrubOut(why), 200)
			case "repair-flow-done":
				done = true
			}
		}
		if restore != "" {
			parts = append(parts, "نقطة استعادة "+restore)
		}
		if sfc != "" {
			parts = append(parts, sfc)
		}
		if heal != "" {
			parts = append(parts, heal)
		}
		at := events[start].T.Local().Format("2006-01-02 15:04")
		head := "آخر إصلاح (" + at + "): "
		if fail != "" {
			flow = head + fail
			if len(parts) > 0 {
				flow += " · اللي خلص قبله: " + strings.Join(parts, " · ")
			}
		} else if done {
			flow = head + strings.Join(parts, " · ")
			if len(parts) == 0 {
				flow = head + "خلص من غير خطوات مسجّلة"
			}
		} else {
			flow = head + "بدأ ومكملش (البرنامج قفل أو الجلسة انتهت)"
			if len(parts) > 0 {
				flow += " · اللي خلص: " + strings.Join(parts, " · ")
			}
		}
	}

	// 1.4.56: آخر إصلاح مكوّنات مستقل (dism-repair) — sfc/restorehealth لوحدهم.
	// الوحدة المحفوظة (حكم + دليل + وقت) هي المرجع، والسجل بديل لو مفيش وحدة.
	standalone := ""
	if u, ok := loadResultUnit("dism-repair"); ok {
		standalone = "آخر إصلاح (" + u.At.Local().Format("2006-01-02 15:04") + "): " + scrubOut(u.Verdict)
	}
	for i := len(events) - 1; standalone == "" && i >= 0; i-- {
		e := events[i]
		if e.Ev != "dism-repair-done" && e.Ev != "dism-repair-fail" {
			continue
		}
		at := ""
		if !e.T.IsZero() {
			at = e.T.Local().Format("2006-01-02 15:04")
		}
		step, _ := e.M["step"].(string)
		name := "فحص ملفات النظام"
		if step == dismStepHeal {
			name = "إصلاح المكوّنات"
		}
		if e.Ev == "dism-repair-fail" {
			why, _ := e.M["why"].(string)
			standalone = "آخر " + name + " (" + at + ") وقف: " + firstN(scrubOut(why), 200)
		} else if v, _ := e.M["verdict"].(string); v != "" {
			standalone = "آخر " + name + " (" + at + "): " + scrubOut(v) + " (كود " + logNum(e.M["code"]) + ")"
		} else {
			standalone = "آخر " + name + " (" + at + ") خلص بكود " + logNum(e.M["code"]) + " — الحكم مش متسجّل في السجل"
		}
		break
	}

	// آخر محاولة تحديث ويندوز
	lcu := ""
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Ev != "lcu-done" && e.Ev != "lcu-fail" {
			continue
		}
		at := ""
		if !e.T.IsZero() {
			at = e.T.Local().Format("2006-01-02 15:04")
		}
		kb, _ := e.M["kb"].(string)
		if e.Ev == "lcu-fail" {
			why, _ := e.M["why"].(string)
			lcu = "آخر تحديث ويندوز (" + at + ") KB" + scrubOut(kb) + " فشل: " + firstN(scrubOut(why), 200)
		} else if ok, _ := e.M["installed"].(bool); ok {
			lcu = "آخر تحديث ويندوز (" + at + ") KB" + scrubOut(kb) + " اتثبت"
			if rb, _ := e.M["reboot"].(bool); rb {
				lcu += " ومحتاج ريستارت"
			}
		} else {
			lcu = "آخر تحديث ويندوز (" + at + ") KB" + scrubOut(kb) + " ماخلصش"
		}
		break
	}

	// 1.4.55: آخر أمر اتعلّق — بيسجل اسمه ومدته وآخر خطوة.
	hang := ""
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Ev != "cmd-timeout" && e.Ev != "publish-timeout" {
			continue
		}
		at := ""
		if !e.T.IsZero() {
			at = e.T.Local().Format("2006-01-02 15:04")
		}
		cmd, _ := e.M["cmd"].(string)
		step, _ := e.M["step"].(string)
		if e.Ev == "publish-timeout" {
			hang = "آخر تعليق في نشر النتيجة (" + at + "): الأمر " + scrubOut(cmd) + " — اتساب والنشر ماخلصش"
		} else {
			hang = "آخر أمر اتعلّق (" + at + "): " + scrubOut(cmd) + " بعد " + logNum(e.M["secs"]) +
				" ثانية — آخر خطوة: " + scrubOut(step) + " — القناة اتحررت"
		}
		break
	}

	if flow == "" && lcu == "" && hang == "" && standalone == "" {
		return "مفيش سجل إصلاح أو تحديث على الجهاز", false
	}
	out := []string{}
	if flow != "" {
		out = append(out, flow)
	}
	if lcu != "" {
		out = append(out, lcu)
	}
	if standalone != "" {
		out = append(out, standalone)
	}
	if hang != "" {
		out = append(out, hang)
	}
	return strings.Join(out, " · "), true
}

// flowStepArabic: اسم الخطوة بالعربي.
func flowStepArabic(step string) string {
	switch step {
	case flowPhaseRestore:
		return "نقطة الاستعادة"
	case flowPhaseSFC:
		return "فحص ملفات النظام"
	case flowPhaseHeal:
		return "إصلاح المكوّنات"
	}
	return "خطوة غير معروفة"
}

// logNum: رقم من السجل كنص، و«مش مقروء» بدل الصفر المخترع.
func logNum(v any) string {
	switch x := v.(type) {
	case float64:
		return itoa(int(x))
	case int:
		return itoa(x)
	case string:
		if x == "" {
			return "مش مقروء"
		}
		return x
	}
	return "مش مقروء"
}
