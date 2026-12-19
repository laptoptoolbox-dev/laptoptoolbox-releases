package main

// 1.4.51: شرط «نقطة استعادة ناجحة» بقى على تشغيل الويندوز مش على جلسة العملية.
//
// المشكلة اللي حصلت فعلًا (16 ديسمبر): نقطة استعادة اتعملت، وبعدين البرنامج
// قفل نفسه (خروج تلقائي) وفتح من جديد — والذاكرة اتصفّرت، فأمر تحديث ويندوز
// اترفض رغم إن النقطة موجودة. الحل: السجل بيتكتب على القرص مع وقت تشغيل
// الويندوز، والشرط بيتقارن بوقت التشغيل الحالي.
//
// 1.4.52: لو السجل مش صالح (نقطة اتعملت بنسخة قديمة مش بتكتب وقت التشغيل،
// أو الويندوز اتشغّل من جديد)، بنسأل ويندوز نفسه: فيه نقطة استعادة موجودة
// من آخر ٤٨ ساعة؟ النقاط بتفضل صالحة بعد إعادة التشغيل، فوجودها دليل حقيقي
// على إن فيه طريق رجوع. بنكتب سجلها بوقت التشغيل الحالي وبنسيبها تمشي.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

var bootRefFn = bootTimeNow

// existingRestorePointFn: نقطة استعادة موجودة على الجهاز (قراءة بس). بتتبدّل في الاختبار.
var existingRestorePointFn = existingRestorePoint

const bootSlack = 3 * time.Minute

// adoptMaxAge: أقدم نقطة استعادة نقبلها كطريق رجوع بدل ما نعمل واحدة جديدة.
const adoptMaxAge = 48 * time.Hour

type restoreRecord struct {
	Seq      int       `json:"seq"`
	When     string    `json:"when"`
	Name     string    `json:"name"`
	BootUnix int64     `json:"bootUnix"`
	At       time.Time `json:"at"`
}

// restorePointInfo: نقطة استعادة موجودة على الجهاز — من غير أي مسار.
type restorePointInfo struct {
	Seq     int
	Name    string
	Created string
}

func restoreRecordPath() string { return filepath.Join(dataDirPath(), "restore-ok.json") }

// saveRestoreRecord: بيتكتب بعد نقطة استعادة ناجحة ومتحققة.
func saveRestoreRecord(seq int, when, name string) error {
	bt, ok := bootRefFn()
	if !ok {
		return os.ErrInvalid
	}
	rec := restoreRecord{Seq: seq, When: when, Name: name, BootUnix: bt.Unix(), At: time.Now()}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return os.WriteFile(restoreRecordPath(), b, 0o600)
}

// restoreRecordWhen: وقت النقطة المسجّلة، أو فاضي لو مفيش سجل مقروء.
func restoreRecordWhen() string {
	b, err := os.ReadFile(restoreRecordPath())
	if err != nil {
		return ""
	}
	var rec restoreRecord
	if json.Unmarshal(b, &rec) != nil {
		return ""
	}
	return rec.When
}

// restoreGateForBoot: النقطة صالحة للتحديث في تشغيل الويندوز الحالي؟
func restoreGateForBoot() (bool, string) {
	why := ""
	if b, err := os.ReadFile(restoreRecordPath()); err != nil {
		why = "مفيش نقطة استعادة متحققة في تشغيل ويندوز الحالي — اعمل نقطة الأول"
	} else {
		var rec restoreRecord
		switch {
		case json.Unmarshal(b, &rec) != nil:
			why = "سجل نقطة الاستعادة مش مقروء — اعمل نقطة جديدة"
		default:
			bt, ok := bootRefFn()
			if !ok {
				why = "مش قادر أقرا وقت تشغيل ويندوز، فمش هأفترض إن النقطة صالحة — اعمل نقطة جديدة"
				break
			}
			d := bt.Sub(time.Unix(rec.BootUnix, 0))
			if d < 0 {
				d = -d
			}
			switch {
			case d > bootSlack:
				why = "الويندوز اتشغّل من جديد بعد النقطة (" + rec.When + ") — لازم نقطة استعادة جديدة قبل التحديث"
			case time.Since(rec.At) > 24*time.Hour:
				why = "آخر نقطة استعادة أقدم من ٢٤ ساعة — لازم نقطة جديدة قبل التحديث"
			default:
				return true, ""
			}
		}
	}
	// 1.4.52: مفيش سجل صالح — بنسأل ويندوز عن نقطة موجودة من آخر ٤٨ ساعة.
	if p, ok := existingRestorePointFn(adoptMaxAge); ok {
		if err := saveRestoreRecord(p.Seq, p.Created, p.Name); err == nil {
			logEv("restore-adopt", map[string]any{"seq": p.Seq, "when": p.Created})
			return true, ""
		}
	}
	return false, why
}

// restoreGateLine: سطر عربي لحالة الشرط.
func restoreGateLine() string {
	if ok, why := restoreGateForBoot(); !ok {
		return why
	}
	b, _ := os.ReadFile(restoreRecordPath())
	var rec restoreRecord
	_ = json.Unmarshal(b, &rec)
	return "نقطة استعادة متحققة في تشغيل الويندوز الحالي: " + rec.Name + " — " + rec.When
}
