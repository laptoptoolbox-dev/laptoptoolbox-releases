package main

// 1.4.57: قفل على المورد نفسه، مش على القناة بس.
//
// المشكلة: تحرير القناة بعد كل أمر بيمنع أمرين على نفس *القناة*، لكنه مايمنعش
// أمرين على نفس *المورد* — أمر تنظيف بيحذف ملفات على C وقرار فحص بيقرا نفس
// القرص، أو إصلاح مكوّنات وتحديث ويندوز في نفس الوقت. القفل هنا على المورد:
// القرص، مكوّنات النظام، تحديث ويندوز، نقطة الاستعادة، النسخة الاحتياطية،
// النسخة الجديدة، الفحص.
//
// المورد بيتحرّر من نفسه: الحالة بتتقرا من النظام اللي بيشتغل (dismRunning،
// lcuRunning، ...) مش من عدّاد في الذاكرة، فمفيش قفل بيتساب مفتوح لو حصل خطأ
// أو البرنامج اتقفل.

import (
	"errors"
	"sort"
	"sync"
)

// resourceFor: المورد اللي الأمر بيلزمه. فاضي = أمر قراءة خفيف مابيلزمش قفل.
var resourceFor = map[string]string{
	"clean-apply":      "القرص (التنظيف)",
	"repair-apply":     "بنود الإصلاح",
	"dism-repair":      "مكوّنات النظام",
	"update":           "تحديث البرنامج",
	"lcu-start":        "تحديث ويندوز",
	"restore-point":    "نقطة الاستعادة",
	"restore-enable":   "حماية النظام",
	"backup-start":     "النسخة الاحتياطية",
	"iso-start":        "تنزيل نسخة ويندوز",
	"speed-apply":      "إعدادات السرعة",
	"clean-list":       "القرص (قياس)",
	"space-top":        "القرص (قياس)",
	"install-advice":   "القرص (قياس)",
	"facts":            "القرص (قياس)",
}

// resourceBusy: هل المورد مشغول دلوقتي؟ الحالة من النظام نفسه.
var resourceBusy = map[string]func() bool{
	"القرص (التنظيف)": func() bool {
		if !cleanMu.TryLock() {
			return true
		}
		cleanMu.Unlock()
		return false
	},
	"القرص (قياس)": func() bool {
		if !cleanMu.TryLock() {
			return true
		}
		cleanMu.Unlock()
		return false
	},
	"مكوّنات النظام":   dismRunning,
	"تحديث ويندوز":    lcuRunning,
	"تحديث البرنامج":   func() bool { return updating.Load() },
	"نقطة الاستعادة":   restoreRunning,
	"حماية النظام":    func() bool { return restoreEnableSnapshot().Phase == "running" },
	"النسخة الاحتياطية": backupRunning,
	"فحص الجهاز":      scanBusy,
	"تنزيل نسخة ويندوز": func() bool {
		st := isoSnapshot()
		return st.Active && !st.Done
	},
	"بنود الإصلاح": flowRunning,
	"إعدادات السرعة": func() bool {
		if !cleanMu.TryLock() {
			return true
		}
		cleanMu.Unlock()
		return false
	},
}

// resMu + resClaims: حجز مؤقت للأمر نفسه، عشان أمرين متزامنين على نفس المورد
// مايعدّوش الاتنين قبل ما أي واحد منهم يبدأ يشتغل.
var (
	resMu     sync.Mutex
	resClaims = map[string]string{}
)

// resClaim: بيحجز المورد للأمر. بيرجع خطأ باسم المورد لو مشغول.
func resClaim(cmd, id string) error {
	res := resourceFor[cmd]
	if res == "" {
		return nil
	}
	resMu.Lock()
	defer resMu.Unlock()
	if owner, taken := resClaims[res]; taken && owner != id {
		return errors.New("فيه أمر شغال على نفس المورد: " + res)
	}
	if busy := resourceBusy[res]; busy != nil && busy() {
		return errors.New("فيه شغل شغال على نفس المورد: " + res)
	}
	resClaims[res] = id
	return nil
}

// resRelease: تحرير الحجز. النظام بيفضل هو مصدر الحقيقة لو الحجز ضاع.
func resRelease(cmd, id string) {
	res := resourceFor[cmd]
	if res == "" {
		return
	}
	resMu.Lock()
	if resClaims[res] == id {
		delete(resClaims, res)
	}
	resMu.Unlock()
}

// resSnapshot: المورد المشغول دلوقتي — للوحة والتشخيص.
func resSnapshot() []map[string]any {
	resMu.Lock()
	defer resMu.Unlock()
	out := []map[string]any{}
	names := make([]string, 0, len(resClaims))
	for r := range resClaims {
		names = append(names, r)
	}
	sort.Strings(names)
	for _, r := range names {
		out = append(out, map[string]any{"resource": r, "id": resClaims[r]})
	}
	return out
}
