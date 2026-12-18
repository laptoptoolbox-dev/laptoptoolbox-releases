package main

// أمر «أرقام الجهاز» (1.4.6): أرقام مطلقة مقيسة من الجهاز نفسه — الرام كلها
// وفاضيها، كل قرص بحجمه وفاضيه، وعدد بنود بدء التشغيل.
//
// القواعد:
//   - مفيش سكريبت جديد: بنستخدم نفس السكريبتات المدمجة المتحقق من بصمتها
//     (mem و disks) ونفس قراءة بنود بدء التشغيل اللي القوايم بتستخدمها.
//   - المفتاح الغايب أو الـnull مش صفر: بيتقال في «missing» بسببه. الصفر
//     الحقيقي اللي جاي من ويندوز بيتعرض صفر عادي.
//   - أرقام وحروف أقراص بس: مفيش مسارات ولا أسماء برامج ولا أسماء ملفات.

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// factsProbeTimeout: مهلة كل قياس جوه أمر الأرقام. أقصر من مهلة الفحص الكامل
// لأن المطلوب رقم دلوقتي، مش تقرير.
var factsProbeTimeout = 30 * time.Second

// مآخذ الاختبار.
var (
	factsMemProbe     = func() Probe { return runPSWith("mem", factsProbeTimeout) }
	factsDisksProbe   = func() Probe { return runPSWith("disks", factsProbeTimeout) }
	factsStartupProbe = startupList
)

const (
	factsMB = int64(1024 * 1024)
	factsGB = int64(1024 * 1024 * 1024)
)

// factsWhy: سبب عربي مختصر لقياس مش مقروء.
func factsWhy(p Probe) string {
	if s := strings.TrimSpace(p.Err); s != "" {
		return s
	}
	return "القياس ما رجعش بيانات"
}

func factsGBText(b int64) string {
	return fmt.Sprintf("%.1f", float64(b)/float64(factsGB))
}

// factNum: الرقم لو المفتاح موجود وله قيمة فعلية. المفتاح الغايب أو الـnull
// مش صفر — ده «مش مقروء»، ولازم يتقال كده بدل ما يتحوّل لصفر كدبة.
func factNum(row map[string]any, k string) (int64, bool) {
	v, ok := row[k]
	if !ok || v == nil {
		return 0, false
	}
	return int64(num(row, k)), true
}

// factsPayload: الأرقام المطلقة. بيرجع خطأ بس لو ولا رقم اتقرأ.
func factsPayload(now time.Time) (map[string]any, error) {
	out := map[string]any{"at": now.UTC().Format(time.RFC3339)}
	missing := []map[string]any{}
	line := []string{}
	got := 0

	// —— الرام ——
	pm := factsMemProbe()
	if pm.OK && len(pm.Data) > 0 {
		row := pm.Data[0]
		total, okTotal := factNum(row, "Total")
		if okTotal && total > 0 {
			out["ram_total_bytes"] = total
			out["ram_total_mb"] = total / factsMB
			head := "الرام " + strconv.FormatInt(total/factsMB, 10) + " ميجابايت"
			free, okFree := factNum(row, "Free")
			if okFree && free >= 0 {
				out["ram_free_bytes"] = free
				out["ram_free_mb"] = free / factsMB
				line = append(line, head+"، الفاضي "+strconv.FormatInt(free/factsMB, 10))
			} else {
				line = append(line, head+"، والفاضي مش مقروء")
				missing = append(missing, map[string]any{"what": "الرام الفاضية", "why": "القياس رجّع حجم من غير مساحة فاضية"})
			}
			got++
		} else {
			missing = append(missing, map[string]any{"what": "الرام", "why": "القياس رجع من غير حجم صالح"})
		}
	} else {
		missing = append(missing, map[string]any{"what": "الرام", "why": factsWhy(pm)})
	}

	// —— الأقراص ——
	pd := factsDisksProbe()
	disks := []map[string]any{}
	if pd.OK {
		for _, row := range pd.Data {
			drive := strings.TrimSpace(str(row, "DeviceID"))
			if drive == "" {
				continue
			}
			total, okTotal := factNum(row, "Size")
			if !okTotal || total <= 0 {
				missing = append(missing, map[string]any{"what": "حجم قرص " + drive, "why": "القرص رجع من غير حجم صالح"})
				continue
			}
			entry := map[string]any{"drive": drive, "total_bytes": total, "total_gb": factsGBText(total)}
			if free, okFree := factNum(row, "FreeSpace"); okFree && free >= 0 {
				entry["free_bytes"] = free
				entry["free_gb"] = factsGBText(free)
				entry["free_known"] = true
			} else {
				entry["free_known"] = false
				missing = append(missing, map[string]any{"what": "فاضي قرص " + drive, "why": "القرص رجع حجم من غير مساحة فاضية"})
			}
			disks = append(disks, entry)
		}
	}
	if len(disks) > 0 {
		sort.SliceStable(disks, func(i, j int) bool { return str(disks[i], "drive") < str(disks[j], "drive") })
		out["disks"] = disks
		out["disks_n"] = len(disks)
		parts := make([]string, 0, len(disks))
		for _, d := range disks {
			if known, _ := d["free_known"].(bool); known {
				parts = append(parts, str(d, "drive")+" "+str(d, "total_gb")+" جيجا، فاضي "+str(d, "free_gb"))
			} else {
				parts = append(parts, str(d, "drive")+" "+str(d, "total_gb")+" جيجا، والفاضي مش مقروء")
			}
		}
		line = append(line, strings.Join(parts, " · "))
		got++
	} else {
		why := "مفيش قرص ظاهر"
		if !pd.OK {
			why = factsWhy(pd)
		}
		missing = append(missing, map[string]any{"what": "الأقراص", "why": why})
	}

	// —— بنود بدء التشغيل ——
	if rows, err := factsStartupProbe(); err == nil {
		on := 0
		for _, r := range rows {
			if r.State != "off" {
				on++
			}
		}
		out["startup_count"] = len(rows)
		out["startup_on"] = on
		line = append(line, "بدء التشغيل "+strconv.Itoa(len(rows))+" بند، منها "+strconv.Itoa(on)+" شغال")
		got++
	} else {
		missing = append(missing, map[string]any{"what": "بدء التشغيل", "why": firstN(err.Error(), 160)})
	}

	if got == 0 {
		why := make([]string, 0, len(missing))
		for _, m := range missing {
			why = append(why, str(m, "what")+": "+str(m, "why"))
		}
		return nil, errors.New("مش قادر أقرا ولا رقم من الجهاز — " + strings.Join(why, "؛ "))
	}
	if len(missing) > 0 {
		out["missing"] = missing
	}
	if len(line) > 0 {
		out["line"] = strings.Join(line, " · ")
	}
	return out, nil
}
