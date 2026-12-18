package main

// 1.4.61 (طلب سبكي، عن طريق main): مفتاح واحد جوه البرنامج — «نفّذ من غير ما
// تسألني». سبكي شكواه الأساسية إنه بيتطلب منه يضغط كل مرة، فالمفتاح ده بيخليه
// هو اللي يقرر: يفتحه بنفسه، ويقفله بنفسه في أي وقت.
//
// القواعد الثابتة:
//   - مطفی افتراضيًا في أي تثبيت، والفتح بضغطته هو من الواجهة.
//   - حالته ظاهرة على الشاشة دايمًا، ومكتوب جنبها إيه اللي بيشتغل لوحده.
//   - بيسري على التنظيف وبنود التسريع اللي بترجع بس. اللي مالهوش رجوع (السلة،
//     Windows.old، $WINDOWS.~BT، MSOCache)، وتحديث البرنامج، وإعادة التشغيل،
//     بيفضلوا على كارت الموافقة مهما كان المفتاح.
//   - كل تنفيذ تلقائي بيتسجل بنوعه ونتيجته وأرقامه، عشان سبكي يشوف اللي حصل
//     من غير ما حد يقول له.
//   - البرنامج بيبدأ بنفسه تنظيف البنود اللي بترجع كل autoRunEvery، مش بس لما
//     أمر ييجي من القناة.

import (
	"strings"
	"sync"
	"time"
)

const (
	// autoRunEvery: كل قد إيه البرنامج يعمل تنظيف تلقائي وهو شغال.
	autoRunEvery = 6 * time.Hour
	// autoRunFirst: أول تشغيل تلقائي بعد ما البرنامج يفتح (مش على طول، عشان
	// مايتقاطعش مع إقلاع الجهاز).
	autoRunFirst = 10 * time.Minute
)

// autoRunOn: حالة المفتاح. مقفول = كل حاجة بتقف على ضغطته.
func autoRunOn() bool { return appCfg.AutoRunOn }

// autoRunSet: فتح أو قفل المفتاح. محفوظ على القرص، ومتسجل.
func autoRunSet(on bool) {
	if appCfg.AutoRunOn == on {
		return
	}
	appCfg.AutoRunOn = on
	saveConfig()
	if on {
		logEv("autorun-on", nil)
	} else {
		logEv("autorun-off", nil)
	}
}

// autoRunStatus: حالة المفتاح للواجهة والقناة — بما فيها آخر تنفيذ تلقائي.
func autoRunStatus(now time.Time) map[string]any {
	out := map[string]any{
		"on":      autoRunOn(),
		"every_h": int(autoRunEvery.Hours()),
	}
	if s := strings.TrimSpace(appCfg.AutoRunLastAt); s != "" {
		out["last_at"] = s
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			out["last_ago_min"] = int(now.Sub(t).Minutes())
		}
	}
	if appCfg.AutoRunLastLine != "" {
		out["last_line"] = appCfg.AutoRunLastLine
	}
	return out
}

var autoRunMu sync.Mutex

// autoRunOnce: تنفيذ واحد تلقائي: تنظيف البنود اللي بترجع، وبعدين بنود
// التسريع اللي بترجع. بيرجع سطر عربي يتحفظ ويتعرض.
//
// الترتيب مهم: كل قائمة بتصفّر المعرّفات الصادرة، فبناخد معرّفات التنظيف
// ونستخدمها قبل ما نقرا قائمة التسريع.
func autoRunOnce(now time.Time) string {
	autoRunMu.Lock()
	defer autoRunMu.Unlock()

	parts := []string{}

	// ١) التنظيف: نفس مسار القناة بالحرف، بنفس الفحوص والقيود.
	list := cleanListPayload(now)
	{
		ids := autoRunCleanIDs(list)
		if len(ids) > 0 {
			if sum, err := cleanApply(strings.Join(ids, ","), now); err == nil {
				freed := numOr(sum["freed_mb"])
				changed := numOr(sum["changed"])
				n := numOr(sum["n"])
				line := "تنظيف تلقائي: " + itoa(changed) + " من " + itoa(n) + " بند، تحرّر " + itoa(freed) + " ميجابايت"
				if sk := numOr(sum["skipped"]); sk > 0 {
					line += "، واتخطى " + itoa(sk)
					if why, _ := sum["why_skipped"].(string); why != "" {
						line += " (" + firstN(why, 120) + ")"
					}
				}
				parts = append(parts, line)
				logEv("autorun-clean", map[string]any{"changed": changed, "n": n, "freed_mb": freed, "skipped": numOr(sum["skipped"])})
			} else {
				parts = append(parts, "التنظيف التلقائي ما اتنفّذش: "+firstN(err.Error(), 120))
				logEv("autorun-clean-fail", map[string]any{"why": firstN(err.Error(), 160)})
			}
		}
	}

	// ٢) بنود التسريع اللي بترجع: البنود اللي بتتقفل بس (اللي شغالة دلوقتي)،
	// ومش بنفتح حاجة كانت مقفولة — الفتح مش «تسريع».
	if list, err := speedListPayload(now); err == nil {
		ids := autoRunSpeedIDs(list)
		if len(ids) > 0 {
			if sum, err := speedApply(strings.Join(ids, ","), now); err == nil {
				changed := numOr(sum["changed"])
				line := "تسريع تلقائي: " + itoa(changed) + " بند اتقفل (وله تراجع من تاب التسريع)"
				parts = append(parts, line)
				logEv("autorun-speed", map[string]any{"changed": changed, "n": numOr(sum["n"])})
			} else {
				parts = append(parts, "التسريع التلقائي ما اتنفّذش: "+firstN(err.Error(), 120))
				logEv("autorun-speed-fail", map[string]any{"why": firstN(err.Error(), 160)})
			}
		}
	}

	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " · ")
}

// autoRunCleanIDs: بنود التنظيف اللي مسموح تتشغّل لوحدها — القابلة للتنفيذ،
// واللي بترجع بس، ومش بنود مالهاش رجوع.
func autoRunCleanIDs(list map[string]any) []string {
	items, _ := list["items"].([]map[string]any)
	out := []string{}
	for _, it := range items {
		if it["applies"] != true {
			continue
		}
		if it["strong"] == true || it["reversible"] == false {
			continue
		}
		id, _ := it["id"].(string)
		if id == "" {
			continue
		}
		out = append(out, id)
	}
	return out
}

// autoRunSpeedIDs: بنود التسريع اللي بتتقفل بس (الحالة الحالية «شغال»).
func autoRunSpeedIDs(list map[string]any) []string {
	items, _ := list["items"].([]map[string]any)
	out := []string{}
	for _, it := range items {
		if it["applies"] != true {
			continue
		}
		if act, _ := it["action"].(string); act != "off" {
			continue
		}
		id, _ := it["id"].(string)
		if id == "" {
			continue
		}
		out = append(out, id)
	}
	return out
}

// startAutoRunLoop: الحلقة اللي بتشتغل طول ما البرنامج شغال. مابتلمسش حاجة
// والمفتاح مقفول — بتنام وتصحى تسأل.
func startAutoRunLoop() {
	go func() {
		t := time.NewTimer(autoRunFirst)
		defer t.Stop()
		for {
			<-t.C
			if autoRunOn() {
				line := autoRunOnce(time.Now())
				if line != "" {
					appCfg.AutoRunLastAt = time.Now().UTC().Format(time.RFC3339)
					appCfg.AutoRunLastLine = line
					saveConfig()
				}
			}
			t.Reset(autoRunEvery)
		}
	}()
}

func numOr(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case float64:
		return int(t)
	}
	return 0
}
