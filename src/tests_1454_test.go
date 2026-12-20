package main

// 1.4.54: اختبارات أمر «repair-last» — نتيجة آخر إصلاح/تحديث من السجل.
// الحالة اللي دفعت للبند: مسار إصلاح اشتغل، البرنامج قفل، ونتيجة sfc ضاعت.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func evLine(t *testing.T, ev string, when time.Time, extra map[string]any) string {
	t.Helper()
	m := map[string]any{"t": when.Format(time.RFC3339), "ev": ev}
	for k, v := range extra {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ١) مسار إصلاح كامل اتنفّذ: السطر بيسمّي النقطة ونتيجة sfc والحكم.
func Test1454RepairLastShowsFinishedFlow(t *testing.T) {
	base := time.Date(2026, 12, 18, 0, 42, 0, 0, time.Local)
	raw := []string{
		evLine(t, "repair-flow-start", base, nil),
		evLine(t, "repair-flow-restore", base.Add(time.Minute), map[string]any{"seq": 9, "when": "2026-12-16 21:32"}),
		evLine(t, "repair-flow-sfc", base.Add(30*time.Minute), map[string]any{"code": 0, "verdict": "مفيش ملفات نظام تالفة", "took": 1800}),
		evLine(t, "repair-flow-heal", base.Add(75*time.Minute), map[string]any{"code": 0, "took": 2600}),
		evLine(t, "repair-flow-done", base.Add(76*time.Minute), map[string]any{"took": 4560}),
	}
	line, ok := repairLastLine(eventsFromLines(t, raw))
	if !ok {
		t.Fatal("لازم يلاقي آخر إصلاح")
	}
	for _, want := range []string{"آخر إصلاح", "2026-12-16 21:32", "sfc كود 0", "مفيش ملفات نظام تالفة", "restorehealth كود 0"} {
		if !strings.Contains(line, want) {
			t.Fatalf("السطر ناقص %q: %s", want, line)
		}
	}
}

// ٢) مسار بدأ ومكملش (البرنامج قفل): السطر بيقول ده بصراحة.
func Test1454RepairLastShowsUnfinishedFlow(t *testing.T) {
	base := time.Date(2026, 12, 18, 0, 42, 0, 0, time.Local)
	raw := []string{
		evLine(t, "repair-flow-start", base, nil),
		evLine(t, "repair-flow-restore", base.Add(time.Minute), map[string]any{"seq": 9, "when": "2026-12-16 21:32"}),
	}
	line, _ := repairLastLine(eventsFromLines(t, raw))
	if !strings.Contains(line, "مكملش") {
		t.Fatalf("لازم يقول إن المسار مكملش: %s", line)
	}
	if !strings.Contains(line, "2026-12-16 21:32") {
		t.Fatalf("لازم يقول إن نقطة الاستعادة اعتمدت على النقطة الموجودة: %s", line)
	}
}

// ٣) مسار فشل: السطر بيقول الخطوة والسبب بالحرف.
func Test1454RepairLastShowsFailureReason(t *testing.T) {
	base := time.Date(2026, 12, 17, 0, 14, 0, 0, time.Local)
	raw := []string{
		evLine(t, "repair-flow-start", base, nil),
		evLine(t, "repair-flow-fail", base.Add(5*time.Minute), map[string]any{
			"step": "restore", "why": "نقطة الاستعادة خدت وقت أطول من المسموح فوقفت، ومش متأكد إنها اتعملت", "code": -1}),
	}
	line, _ := repairLastLine(eventsFromLines(t, raw))
	if !strings.Contains(line, "نقطة الاستعادة") || !strings.Contains(line, "أطول من المسموح") {
		t.Fatalf("السطر لازم يقول الخطوة والسبب: %s", line)
	}
}

// ٤) آخر تحديث ويندوز فاشل بكوده.
func Test1454RepairLastShowsLCUFailure(t *testing.T) {
	base := time.Date(2026, 12, 18, 1, 7, 0, 0, time.Local)
	raw := []string{
		evLine(t, "lcu-fail", base, map[string]any{"kb": "5143583", "why": "ويندوز رفض تثبيت التحديث: كود 50"}),
	}
	line, ok := repairLastLine(eventsFromLines(t, raw))
	if !ok {
		t.Fatal("لازم يلاقي محاولة تحديث")
	}
	if !strings.Contains(line, "KB5143583") || !strings.Contains(line, "كود 50") {
		t.Fatalf("السطر ناقص: %s", line)
	}
}

// ٥) سجل فاضي: «مفيش سجل» — مفيش اختراع نتيجة.
func Test1454RepairLastEmpty(t *testing.T) {
	line, ok := repairLastLine(nil)
	if ok {
		t.Fatal("سجل فاضي مش المفروض يدّعي نتيجة")
	}
	if !strings.Contains(line, "مفيش سجل") {
		t.Fatalf("السطر لازم يقول مفيش سجل: %s", line)
	}
}

// ٦) الأمر مقروء من الملف على القرص (زي الحالة الحقيقية بعد إعادة فتح البرنامج).
func Test1454RepairLastReadsLogFromDisk(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)

	base := time.Date(2026, 12, 18, 0, 42, 0, 0, time.Local)
	body := strings.Join([]string{
		evLine(t, "repair-flow-start", base, nil),
		evLine(t, "repair-flow-sfc", base.Add(33*time.Minute), map[string]any{"code": 0, "verdict": "مفيش ملفات نظام تالفة"}),
		evLine(t, "repair-flow-done", base.Add(34*time.Minute), map[string]any{"took": 2040}),
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "app.log"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	line, ok := repairLastLine(readLogEvents(512 * 1024))
	if !ok || !strings.Contains(line, "sfc كود 0") {
		t.Fatalf("القراءة من القرص فشلت: %q ok=%v", line, ok)
	}
}

// ٧) الأمر مسجّل كقراءة فقط في القايمتين المثبّتتين.
func Test1454RepairLastIsReadOnly(t *testing.T) {
	if !readOnly["repair-last"] {
		t.Fatal("repair-last لازم يكون قراءة فقط")
	}
	if _, ok := allowedCmds["repair-last"]; !ok {
		t.Fatal("repair-last لازم يكون أمر مسموح")
	}
	if cmdTitle("repair-last") == "أمر" {
		t.Fatal("لازم يكون له اسم عربي")
	}
}

// eventsFromLines: بناء الأحداث من سطور JSON زي ما السجل بيكتبها.
func eventsFromLines(t *testing.T, lines []string) []logEvent {
	t.Helper()
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)
	body := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "app.log"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return readLogEvents(512 * 1024)
}

// ٨) (مراجعة QA) مسار ويندوز باسم مستخدم مايطلعش على القناة.
func Test1454RepairLastScrubsPaths(t *testing.T) {
	base := time.Date(2026, 12, 18, 0, 42, 0, 0, time.Local)
	raw := []string{
		evLine(t, "repair-flow-start", base, nil),
		evLine(t, "repair-flow-fail", base.Add(time.Minute), map[string]any{
			"step": "sfc", "why": `failed: C:\Users\ahmed\AppData\Local\Temp\CBS.log`, "code": 50}),
	}
	line, _ := repairLastLine(eventsFromLines(t, raw))
	if strings.Contains(line, "ahmed") || strings.Contains(line, `C:\Users`) {
		t.Fatalf("المسار واسم المستخدم لازم يتنقّوا: %s", line)
	}
	if !strings.Contains(line, "«مسار»") {
		t.Fatalf("لازم يبان إن فيه مسار اتشال: %s", line)
	}
}

// ٩) (مراجعة QA) سجل كبير: إصلاح مكتمل في أول ملف ٩٢١ كيلو لازم يتلاقى.
func Test1454RepairLastReadsWholeBigLog(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)

	base := time.Date(2026, 12, 18, 0, 42, 0, 0, time.Local)
	head := strings.Join([]string{
		evLine(t, "repair-flow-start", base, nil),
		evLine(t, "repair-flow-sfc", base.Add(33*time.Minute), map[string]any{"code": 0, "verdict": "مفيش ملفات نظام تالفة"}),
		evLine(t, "repair-flow-done", base.Add(34*time.Minute), map[string]any{"took": 2040}),
	}, "\n") + "\n"
	filler := strings.Repeat(`{"t":"2026-12-18T01:00:00Z","ev":"noise","x":"`+strings.Repeat("ا", 200)+`"}`+"\n", 4600)
	if err := os.WriteFile(filepath.Join(dir, "app.log"), []byte(head+filler), 0o600); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "app.log")); fi.Size() < 900*1024 {
		t.Fatalf("الملف التجريبي صغير: %d", fi.Size())
	}
	line, ok := repairLastLine(readLogEvents(0))
	if !ok || !strings.Contains(line, "sfc كود 0") {
		t.Fatalf("الإصلاح المكتمل لازم يتلاقى في السجل الكبير: %q ok=%v", line, ok)
	}
}

// ١٠) (مراجعة QA) الإصلاح في app.log.1 (الملف المدوّر) بيتقرا كمان.
func Test1454RepairLastReadsRotatedLog(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)

	base := time.Date(2026, 12, 17, 20, 50, 0, 0, time.Local)
	body := strings.Join([]string{
		evLine(t, "repair-flow-start", base, nil),
		evLine(t, "repair-flow-sfc", base.Add(33*time.Minute), map[string]any{"code": 0, "verdict": "مفيش ملفات نظام تالفة"}),
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "app.log.1"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.log"), []byte(evLine(t, "noise", base.Add(48*time.Hour), nil)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	line, ok := repairLastLine(readLogEvents(0))
	if !ok || !strings.Contains(line, "sfc كود 0") {
		t.Fatalf("السجل المدوّر لازم يتقرا: %q ok=%v", line, ok)
	}
}

// ١١) (مراجعة QA، قاعدة عامة) أي سطر حالة فيه مسار بيتنقّى: flowLine وrestoreLine
// وsummaryText — مش repair-last بس.
func Test1454AllStatusLinesScrubPaths(t *testing.T) {
	leak := `open C:\Users\Ahmed\AppData\Local\LaptopToolbox\restore-ok.json: Access is denied`

	flowSet(func(st *flowState) { *st = flowState{Phase: "failed", Why: leak} })
	defer flowSet(func(st *flowState) { *st = flowState{} })
	if line := flowLine(); strings.Contains(line, "Ahmed") || strings.Contains(line, `C:\Users`) {
		t.Fatalf("flowLine بيسرّب مسار: %s", line)
	}

	restoreSet(func(st *restoreState) { st.Phase = "failed"; st.Why = leak })
	defer restoreSet(func(st *restoreState) { *st = restoreState{} })
	if line := restoreLine(); strings.Contains(line, "Ahmed") || strings.Contains(line, `C:\Users`) {
		t.Fatalf("restoreLine بيسرّب مسار: %s", line)
	}

	if line := summaryText(&command{Cmd: "repair-flow"}, nil, false, leak); strings.Contains(line, "Ahmed") {
		t.Fatalf("summaryText بيسرّب مسار: %s", line)
	}
}

// ١٢) (مراجعة QA) التدوير بيسيب .1 و.2 و.3 — الإصلاح في app.log.2 لازم يتلاقى.
func Test1454RepairLastReadsAllRotations(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)

	base := time.Date(2026, 12, 16, 20, 50, 0, 0, time.Local)
	body := strings.Join([]string{
		evLine(t, "repair-flow-start", base, nil),
		evLine(t, "repair-flow-sfc", base.Add(33*time.Minute), map[string]any{"code": 0, "verdict": "مفيش ملفات نظام تالفة"}),
		evLine(t, "repair-flow-done", base.Add(34*time.Minute), map[string]any{"took": 2040}),
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "app.log.2"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.log"), []byte(evLine(t, "noise", base.Add(72*time.Hour), nil)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	line, ok := repairLastLine(readLogEvents(0))
	if !ok || !strings.Contains(line, "sfc كود 0") {
		t.Fatalf("app.log.2 لازم يتقرا: %q ok=%v", line, ok)
	}
}
