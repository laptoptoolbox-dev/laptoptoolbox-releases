package main

// 1.3.42: آخر نسخة احتياطية متحققة بتتحفظ على القرص، مش في الذاكرة بس.
// قبل كده كان البرنامج بينسى النسخة بعد أي إعادة تشغيل، ويقول للمستخدم
// «مفيش نسخة متحققة مسجّلة» وهو عاملها فعلًا. ده كان بيوقّف مسار التسطيب
// بغير حق، أو يخليه يعيد نسخة مالهاش لزوم.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type backupStateFile struct {
	SavedAt time.Time     `json:"saved_at"`
	Report  *BackupReport `json:"report"`
}

func backupStatePath() string {
	d := dataDirPath()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "backup-last.json")
}

// saveBackupState: كتابة ذرية (ملف مؤقت ثم إعادة تسمية) عشان ما يبقاش عندنا
// ملف نصف مكتوب لو الجهاز اتقفل في النص.
func saveBackupState(rep *BackupReport, at time.Time) error {
	p := backupStatePath()
	if p == "" || rep == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(backupStateFile{SavedAt: at, Report: rep})
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// loadBackupState: بيرجّع آخر نسخة محفوظة وتاريخها. مفيش ملف = مفيش سجل.
func loadBackupState() (*BackupReport, time.Time, bool) {
	p := backupStatePath()
	if p == "" {
		return nil, time.Time{}, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, time.Time{}, false
	}
	var f backupStateFile
	if json.Unmarshal(b, &f) != nil || f.Report == nil {
		return nil, time.Time{}, false
	}
	return f.Report, f.SavedAt, true
}

// backupAgeNotice: النسخة القديمة تفضل دليل، بس لازم تتقال بتاريخها.
const backupStaleAfter = 30 * 24 * time.Hour

func backupAgeNotice(verified bool, at time.Time) string {
	if !verified || at.IsZero() {
		return ""
	}
	if time.Since(at) <= backupStaleAfter {
		return ""
	}
	return "آخر نسخة متحققة كانت في " + at.Format("2006-01-02") + " — أعد التحقق لو ملفاتك اتغيرت من ساعتها."
}
