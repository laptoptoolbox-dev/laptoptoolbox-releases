package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// clearBackupMemory: تصفير حالة الذاكرة بين الاختبارات (البرنامج بيبدأ فاضي).
func clearBackupMemory() {
	bkMu.Lock()
	bkLastRun = nil
	bkLastVerified = nil
	bkVerifiedAt = time.Time{}
	bkRunning = false
	bkMu.Unlock()
}

// ١) آخر نسخة متحققة بتفضل موجودة بعد إعادة التشغيل.
func TestQA1342BackupStateSurvivesRestart(t *testing.T) {
	setDataDir(t.TempDir())
	at := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	rep := &BackupReport{OK: true, Verified: true, Files: 1234, Bytes: 5_000_000_000, DstDir: `D:\backup`}
	if err := saveBackupState(rep, at); err != nil {
		t.Fatalf("مش قادر أحفظ: %v", err)
	}
	bkMu.Lock()
	bkLastRun = nil
	bkMu.Unlock()

	got, gotAt, ok := loadBackupState()
	if !ok || got == nil {
		t.Fatal("السجل ضاع بعد إعادة التشغيل")
	}
	if !got.Verified || got.Files != 1234 || got.Bytes != 5_000_000_000 || got.DstDir != `D:\backup` {
		t.Fatalf("السجل رجع ناقص: %+v", got)
	}
	if !gotAt.Equal(at) {
		t.Fatalf("تاريخ النسخة غلط: %v", gotAt)
	}
}

// ٢) مفيش ملف = مفيش سجل. وملف تالف = مفيش سجل، من غير panic.
func TestQA1342BackupStateMissingOrCorrupt(t *testing.T) {
	d := t.TempDir()
	setDataDir(d)
	if _, _, ok := loadBackupState(); ok {
		t.Fatal("لقى سجل وهو مفيش ملف")
	}
	if err := os.WriteFile(backupStatePath(), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := loadBackupState(); ok {
		t.Fatal("قرا ملف تالف كأنه سجل")
	}
}

// ٣) نسخة قديمة تفضل دليل، بس بتتعرض بتاريخها وبتنبيه.
func TestQA1342StaleBackupIsCalledOut(t *testing.T) {
	m := base()
	m.BackupAt = time.Now().Add(-45 * 24 * time.Hour)
	a := buildAdvice(m)
	j := strings.Join(a.Notices, " ")
	if !strings.Contains(j, "أعد التحقق") {
		t.Fatalf("نسخة قديمة من غير تنبيه: %v", a.Notices)
	}
	if !strings.Contains(j, m.BackupAt.Format("2006-01-02")) {
		t.Fatalf("التنبيه مش فيه التاريخ: %v", a.Notices)
	}
	m.BackupAt = time.Now().Add(-2 * 24 * time.Hour)
	if j := strings.Join(buildAdvice(m).Notices, " "); strings.Contains(j, "أعد التحقق") {
		t.Fatalf("نسخة طازجة طلّعت تنبيه: %v", j)
	}
}

// ٤) سطر القرص بيقول سبب «مش مقروء» (ملاحظة الـQA).
func TestQA1342DiskLineCarriesReason(t *testing.T) {
	src := adviceSources{Probe: map[string]any{}, ProbeErr: "مهلة الفحص انتهت"}
	m := measurementsFrom(src)
	if m.DiskWhy == "" {
		t.Fatal("مفيش سبب لسطر القرص")
	}
	a := buildAdvice(m)
	if !strings.Contains(line(a, 1), "السبب: مهلة الفحص انتهت") {
		t.Fatalf("سطر القرص مش فيه السبب: %q", line(a, 1))
	}
	ok := measurementsFrom(goodSources(t))
	if ok.DiskWhy != "" {
		t.Fatalf("قرص مقروء وطلع سبب: %q", ok.DiskWhy)
	}
}

// ٥) محاولة فاشلة بعد نسخة متحققة ممنوع تمسح دليل النسخة (عطل الـQA).
func TestQA1343FailedAttemptKeepsVerifiedRecord(t *testing.T) {
	clearBackupMemory()
	setDataDir(t.TempDir())
	good := &BackupReport{OK: true, Verified: true, Files: 900, Bytes: 1_000_000_000, DstDir: `E:\bk`}
	if err := saveBackupState(good, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	bad := &BackupReport{OK: false, Verified: false, Reason: "ملف مقفول", DstDir: `E:\bk`}
	if err := saveBackupState(bad, time.Now()); err != nil {
		t.Fatal(err)
	}

	v, _, ok := loadVerifiedBackup()
	if !ok || v == nil || !v.Verified || v.Files != 900 {
		t.Fatalf("النسخة المتحققة ضاعت بعد محاولة فاشلة: %+v", v)
	}
	last, _, ok := loadBackupState()
	if !ok || last.Verified {
		t.Fatalf("سجل آخر محاولة مش بيوري الفشل: %+v", last)
	}

	// والمسار لازم يفضل شايف النسخة المتحققة.
	src := goodSources(t)
	src.BackupKnown, src.BackupVerified = true, v.Verified
	src.BackupFiles, src.BackupBytes, src.BackupDir = v.Files, v.Bytes, v.DstDir
	a := buildAdvice(measurementsFrom(src))
	if !a.Ready {
		t.Fatalf("مسار التسطيب اتقفل بعد محاولة فاشلة: %v", a.Blockers)
	}
}

// ٦) السعة مش مقروءة والفاضي مقروء: السبب يظهر جنب السعة، ومش جنب الفاضي.
func TestQA1343CapacityReasonOnly(t *testing.T) {
	m := measurementsFrom(adviceSources{Probe: map[string]any{"Free": float64(50 << 30)}, ProbeErr: "قراءة القرص اتأخرت"})
	if m.DiskWhy == "" || m.FreeWhy != "" {
		t.Fatalf("أسباب القرص غلط: disk=%q free=%q", m.DiskWhy, m.FreeWhy)
	}
	a := buildAdvice(m)
	l := line(a, 1)
	if !strings.Contains(l, "السعة مش مقروء (السبب: قراءة القرص اتأخرت)") {
		t.Fatalf("سبب السعة مش جنبها: %q", l)
	}
	if strings.Contains(l, "الفاضي مش مقروء") {
		t.Fatalf("الفاضي اتقال مش مقروء وهو مقروء: %q", l)
	}
	if !strings.Contains(l, "الفاضي 50.0 جيجا") {
		t.Fatalf("الفاضي المقروء مش ظاهر: %q", l)
	}
}

// ٧) البوابة بتقرا من المتحققة مش من آخر محاولة، والفاضي ليه سببه لوحده.
func TestQA1343GateReadsVerifiedOnly(t *testing.T) {
	clearBackupMemory()
	setDataDir(t.TempDir())
	if err := saveBackupState(&BackupReport{Verified: true, Files: 7, DstDir: `F:k`}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := saveBackupState(&BackupReport{Verified: false, Reason: "فشل"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	rep, _, ok := backupForGate()
	if !ok || rep == nil || !rep.Verified || rep.Files != 7 {
		t.Fatalf("البوابة قرات آخر محاولة بدل المتحققة: %+v", rep)
	}

	m := measurementsFrom(adviceSources{Probe: map[string]any{"Total": float64(400 << 30)}, ProbeErr: "مهلة"})
	if m.FreeWhy == "" {
		t.Fatal("الفاضي مش مقروء ومفيش سبب")
	}
	l := line(buildAdvice(m), 1)
	if !strings.Contains(l, "الفاضي مش مقروء (السبب: مهلة)") {
		t.Fatalf("سبب الفاضي مش جنبه: %q", l)
	}
}

// ٨) نفس الجلسة: نسخة متحققة بعدها محاولة فاشلة — البوابة لازم تفضل شايفة
// المتحققة. ده المسار اللي الـQA لقاه بيفشل (الذاكرة كانت بتتقرا الأول).
func TestQA1344SameSessionGateKeepsVerified(t *testing.T) {
	clearBackupMemory()
	setDataDir(t.TempDir())
	if err := recordBackupRun(&BackupReport{OK: true, Verified: true, Files: 42, Bytes: 9_000_000_000, DstDir: `G:\bk`}, time.Now().Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := recordBackupRun(&BackupReport{OK: false, Verified: false, Reason: "ملف مقفول", DstDir: `G:\bk`}, time.Now()); err != nil {
		t.Fatal(err)
	}

	rep, at, ok := backupForGate()
	if !ok || rep == nil || !rep.Verified || rep.Files != 42 {
		t.Fatalf("البوابة خدت المحاولة الفاشلة في نفس الجلسة: %+v", rep)
	}
	if at.IsZero() {
		t.Fatal("تاريخ النسخة المتحققة ضاع")
	}

	// ونفس الشيء بعد «إعادة تشغيل»: الذاكرة تتفضّى والقرص يفضل.
	clearBackupMemory()
	rep2, _, ok2 := backupForGate()
	if !ok2 || rep2 == nil || !rep2.Verified || rep2.Files != 42 {
		t.Fatalf("بعد إعادة التشغيل البوابة ضاعت المتحققة: %+v", rep2)
	}
}

// ٩) لو الكتابة على القرص فشلت، النسخة المتحققة تفضل في الذاكرة والبوابة تشوفها.
func TestQA1344MemoryHoldsVerifiedWhenDiskFails(t *testing.T) {
	clearBackupMemory()
	dir := t.TempDir()
	blocker := filepath.Join(dir, "f")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	setDataDir(filepath.Join(blocker, "sub")) // مستحيل يتعمل

	err := recordBackupRun(&BackupReport{OK: true, Verified: true, Files: 7, DstDir: `H:\bk`}, time.Now())
	if err == nil {
		t.Fatal("الحفظ كان لازم يفشل على مسار مستحيل")
	}
	rep, _, ok := backupForGate()
	if !ok || rep == nil || rep.Files != 7 {
		t.Fatalf("الذاكرة ضاعت النسخة المتحققة لما القرص فشل: %+v", rep)
	}
}

// ١٠) الذاكرة الأحدث بتغلب القرص الأقدم (القرص ممكن يتأخر أو يفشل).
func TestQA1344MemoryBeatsStaleDisk(t *testing.T) {
	clearBackupMemory()
	setDataDir(t.TempDir())
	old := &BackupReport{OK: true, Verified: true, Files: 1, DstDir: `H:\bk`}
	cur := &BackupReport{OK: true, Verified: true, Files: 42, DstDir: `H:\bk`}
	if err := recordBackupRun(old, time.Now().Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := recordBackupRun(cur, time.Now()); err != nil {
		t.Fatal(err)
	}
	// نخلي القرص فيه النسخة القديمة بس، زي ما يحصل لو كتابة الحالية فشلت.
	if err := writeStateFile(backupVerifiedPath(), old, time.Now().Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	rep, _, ok := backupForGate()
	if !ok || rep == nil || rep.Files != 42 {
		t.Fatalf("البوابة خدت القرص الأقدم بدل الذاكرة: %+v", rep)
	}
}
