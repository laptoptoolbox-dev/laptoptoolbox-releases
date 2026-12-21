package main

// 1.4.52: اختبارات الشرط اللي بقى بيقبل نقطة استعادة موجودة على الجهاز،
// ومهلة إنشاء النقطة اللي بقت ١٥ دقيقة.

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// ١) مفيش سجل، لكن فيه نقطة موجودة على الجهاز من آخر ٤٨ ساعة:
// الشرط يعدّي، والسجل بيتكتب بوقت النقطة الحقيقية.
func Test1452GateAdoptsExistingPoint(t *testing.T) {
	dir := t.TempDir()
	oldDir := dataDirPath()
	setDataDir(dir)
	defer setDataDir(oldDir)

	oldBoot := bootRefFn
	defer func() { bootRefFn = oldBoot }()
	bootRefFn = func() (time.Time, bool) { return time.Now().Add(-3 * time.Hour), true }

	oldExist := existingRestorePointFn
	defer func() { existingRestorePointFn = oldExist }()
	asked := time.Duration(0)
	existingRestorePointFn = func(maxAge time.Duration) (restorePointInfo, bool) {
		asked = maxAge
		return restorePointInfo{Seq: 12, Name: "LaptopToolbox 1.4.45 — 2026-12-16 21:32", Created: "2026-12-16 21:32"}, true
	}

	ok, why := restoreGateForBoot()
	if !ok {
		t.Fatalf("نقطة موجودة على الجهاز لازم تعدّي الشرط: %s", why)
	}
	if asked != adoptMaxAge {
		t.Fatalf("السؤال لويندوز لازم يكون بحد ٤٨ ساعة، جه %v", asked)
	}
	b, err := os.ReadFile(restoreRecordPath())
	if err != nil {
		t.Fatalf("السجل مش مكتوب على القرص: %v", err)
	}
	var rec restoreRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatalf("السجل مش مقروء: %v", err)
	}
	if rec.Seq != 12 || rec.When != "2026-12-16 21:32" || rec.Name == "" {
		t.Fatalf("السجل مش فيه بيانات النقطة الحقيقية: %+v", rec)
	}
	if line := restoreGateLine(); !strings.Contains(line, "2026-12-16 21:32") {
		t.Fatalf("السطر لازم يعرض وقت النقطة الحقيقية: %s", line)
	}
}

// ٢) مفيش سجل ومفيش نقطة على الجهاز: الشرط يرفض، والسبب عربي وواضح.
func Test1452GateRefusesWithoutAnyPoint(t *testing.T) {
	dir := t.TempDir()
	oldDir := dataDirPath()
	setDataDir(dir)
	defer setDataDir(oldDir)

	oldBoot := bootRefFn
	defer func() { bootRefFn = oldBoot }()
	bootRefFn = func() (time.Time, bool) { return time.Now().Add(-time.Hour), true }

	oldExist := existingRestorePointFn
	defer func() { existingRestorePointFn = oldExist }()
	existingRestorePointFn = func(maxAge time.Duration) (restorePointInfo, bool) { return restorePointInfo{}, false }

	ok, why := restoreGateForBoot()
	if ok {
		t.Fatal("من غير أي نقطة لازم يرفض")
	}
	if !strings.Contains(why, "نقطة استعادة") {
		t.Fatalf("السبب لازم يذكر نقطة الاستعادة: %s", why)
	}

	// وأمر تحديث ويندوز نفسه يرفض بنفس السبب
	sum, err := lcuStartCmd(&command{Cmd: "lcu-start", Arg: "kb=5143583"}, time.Now())
	if err != nil {
		t.Fatalf("مفروض يرفض بسبب مش خطأ: %v", err)
	}
	if sum["ok"] != false {
		t.Fatal("lcu-start لازم يرفض من غير نقطة")
	}
}

// ٣) سجل بنسخة قديمة (من غير وقت تشغيل) بيتعاد بناؤه من نقطة موجودة،
// ولو مفيش نقطة خالص بيرجع سبب «الويندوز اتشغّل من جديد».
func Test1452StaleRecordWithoutPointStaysRefused(t *testing.T) {
	dir := t.TempDir()
	oldDir := dataDirPath()
	setDataDir(dir)
	defer setDataDir(oldDir)

	oldBoot := bootRefFn
	defer func() { bootRefFn = oldBoot }()
	bootRefFn = func() (time.Time, bool) { return time.Now().Add(-time.Hour), true }

	// سجل قديم زي اللي كتبته 1.4.45: مفيش فيه bootUnix
	if err := os.WriteFile(restoreRecordPath(), []byte(`{"seq":5,"when":"2026-12-16 21:32","name":"قديمة"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	oldExist := existingRestorePointFn
	defer func() { existingRestorePointFn = oldExist }()
	existingRestorePointFn = func(maxAge time.Duration) (restorePointInfo, bool) { return restorePointInfo{}, false }

	ok, why := restoreGateForBoot()
	if ok {
		t.Fatal("سجل من غير وقت تشغيل ومفيش نقطة على الجهاز: لازم يرفض")
	}
	if !strings.Contains(why, "اتشغّل من جديد") {
		t.Fatalf("السبب لازم يقول إن الويندوز اتشغّل من جديد: %s", why)
	}
}

// ٤) مهلة إنشاء نقطة الاستعادة ١٥ دقيقة.
func Test1452RestoreCreateTimeoutIsFifteenMinutes(t *testing.T) {
	if restoreCreateTimeout != 15*time.Minute {
		t.Fatalf("المهلة لازم تكون ١٥ دقيقة، هي %v", restoreCreateTimeout)
	}
}

// ٥) قاعدة «النقطة حديثة»: قديمة أو في المستقبل أو شكل مش مفهوم = مرفوضة.
func Test1452RestorePointFreshRule(t *testing.T) {
	now := time.Date(2026, 12, 18, 0, 30, 0, 0, time.Local)
	mk := func(t time.Time) string { return t.Format("20060102150405") + ".000000+120" }
	if !restorePointFresh(mk(now.Add(-2*time.Hour)), adoptMaxAge, now) {
		t.Fatal("نقطة عمرها ساعتين لازم تتقبل")
	}
	if !restorePointFresh(mk(now.Add(-47*time.Hour)), adoptMaxAge, now) {
		t.Fatal("نقطة عمرها ٤٧ ساعة لازم تتقبل")
	}
	if restorePointFresh(mk(now.Add(-49*time.Hour)), adoptMaxAge, now) {
		t.Fatal("نقطة عمرها ٤٩ ساعة لازم تترفض")
	}
	if restorePointFresh(mk(now.Add(5*time.Hour)), adoptMaxAge, now) {
		t.Fatal("وقت في المستقبل لازم يترفض")
	}
	if restorePointFresh("مش وقت", adoptMaxAge, now) {
		t.Fatal("شكل مش مفهوم لازم يترفض")
	}
}
