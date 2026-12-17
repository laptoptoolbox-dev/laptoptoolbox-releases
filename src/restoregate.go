package main

// 1.4.51: شرط «نقطة استعادة ناجحة» بقى على تشغيل الويندوز مش على جلسة العملية.
//
// المشكلة اللي حصلت فعلًا (16 ديسمبر): نقطة استعادة اتعملت، وبعدين البرنامج
// قفل نفسه (خروج تلقائي) وفتح من جديد — والذاكرة اتصفّرت، فأمر تحديث ويندوز
// اترفض رغم إن النقطة موجودة. الحل: السجل بيتكتب على القرص مع وقت تشغيل
// الويندوز، والشرط بيتقارن بوقت التشغيل الحالي.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

var bootRefFn = bootTimeNow

const bootSlack = 3 * time.Minute

type restoreRecord struct {
	Seq      int       `json:"seq"`
	When     string    `json:"when"`
	Name     string    `json:"name"`
	BootUnix int64     `json:"bootUnix"`
	At       time.Time `json:"at"`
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

// restoreGateForBoot: النقطة صالحة للتحديث في تشغيل الويندوز الحالي؟
func restoreGateForBoot() (bool, string) {
	b, err := os.ReadFile(restoreRecordPath())
	if err != nil {
		return false, "مفيش نقطة استعادة متحققة في تشغيل ويندوز الحالي — اعمل نقطة الأول"
	}
	var rec restoreRecord
	if json.Unmarshal(b, &rec) != nil {
		return false, "سجل نقطة الاستعادة مش مقروء — اعمل نقطة جديدة"
	}
	bt, ok := bootRefFn()
	if !ok {
		return false, "مش قادر أقرا وقت تشغيل ويندوز، فمش هأفترض إن النقطة صالحة — اعمل نقطة جديدة"
	}
	d := bt.Sub(time.Unix(rec.BootUnix, 0))
	if d < 0 {
		d = -d
	}
	if d > bootSlack {
		return false, "الويندوز اتشغّل من جديد بعد النقطة (" + rec.When + ") — لازم نقطة استعادة جديدة قبل التحديث"
	}
	if time.Since(rec.At) > 24*time.Hour {
		return false, "آخر نقطة استعادة أقدم من ٢٤ ساعة — لازم نقطة جديدة قبل التحديث"
	}
	return true, ""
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
