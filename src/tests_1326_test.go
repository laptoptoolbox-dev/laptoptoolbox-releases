package main

// 1.3.26: إصلاح عيوب رفضتها الجودة في 1.3.25.
// كل اختبار هنا بيفشل لو الإصلاح اترجع (اتأكدت بكسر مقصود في نسخة مؤقتة).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tempRoot بيعمل مجلد TEMP مطابق للبنية اللي الكود بيقبلها (نفس نمط
// clean_test.go)، وبيحط فيه n ملف كلهم أقدم من ٤٨ ساعة.
func tempRoot(t *testing.T, n int) string {
	t.Helper()
	base := t.TempDir()
	home := filepath.Join(base, "home")
	lad := filepath.Join(home, "AppData", "Local")
	tmp := filepath.Join(lad, "Temp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	os.Setenv("LOCALAPPDATA", lad)
	t.Cleanup(func() { os.Unsetenv("LOCALAPPDATA") })
	setTempAll(t, tmp)
	for i := 0; i < n; i++ {
		mk(t, filepath.Join(tmp, "f"+itoa(i)+".tmp"), 100*time.Hour)
	}
	return tmp
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("قراءة المجلد: %v", err)
	}
	for _, e := range ents {
		if !e.IsDir() {
			n++
		}
	}
	return n
}

// العيب الأول: الإلغاء بيكذب. لو العلم العام اتقرا والتنفيذ كمّل لآخره،
// النتيجة كانت بتقول «اتلغى» وهي مسحت كل حاجة. دلوقتي الإلغاء بيتحقق في
// وقت التنفيذ، ولازم يوقف الحلقة فعلًا عشان النتيجة تقول «اتلغى».
func TestCancelStopsTheLoopNotJustTheFlag(t *testing.T) {
	dir := tempRoot(t, 6)
	it, _ := findItem("usertemp")
	progStart("usertemp")
	defer progStop()
	cleanCancel.Store(true) // المستخدم داس إلغاء قبل ما التنفيذ يبدأ

	freed, _, err := cleanDir(it.Root, it.MinAge, false)
	if err != nil {
		t.Fatalf("cleanDir: %v", err)
	}
	if freed != 0 {
		t.Fatalf("الإلغاء كان لازم يوقف قبل أول ملف، بس اتمسح %d بايت", freed)
	}
	if left := countFiles(t, dir); left != 6 {
		t.Fatalf("الإلغاء كان لازم يسيب الملفات الستة، فضل %d", left)
	}
	if !progCancelStopped() {
		t.Fatal("الحلقة وقفت فعلًا، بس العلم «الإلغاء وقف تنفيذ» ماتعلّمش")
	}
}

// التنفيذ اللي بيكمل لآخره من غير إلغاء مايقولش «اتلغى» أبدًا.
func TestCompletedRunIsNotReportedAsCancelled(t *testing.T) {
	dir := tempRoot(t, 6)
	it, _ := findItem("usertemp")
	progStart("usertemp")
	defer progStop()

	if _, _, err := cleanDir(it.Root, it.MinAge, false); err != nil {
		t.Fatalf("cleanDir: %v", err)
	}
	if left := countFiles(t, dir); left != 0 {
		t.Fatalf("التنفيذ الكامل كان لازم يمسح الستة، فضل %d", left)
	}
	if progCancelStopped() {
		t.Fatal("مفيش إلغاء حصل، بس النتيجة هتقول «اتلغى»")
	}
	// العلم العام لوحده مايكفيش: لازم يتصفّر مع بداية كل بند.
	cleanCancel.Store(true)
	progStart("next")
	if progCancelStopped() {
		t.Fatal("بداية بند جديد لازم تبدأ بعلم إلغاء نظيف")
	}
	progStop()
	cleanCancel.Store(false)
}

// العدّاد لكل بنود التنظيف: العدد الكلي بيتقاس قبل التنفيذ، وكل ملف بيتعدّ.
func TestCounterIsMeasuredForEveryItem(t *testing.T) {
	dir := tempRoot(t, 5)
	it, _ := findItem("usertemp")
	if n := countEligibleFiles(dir, it.MinAge, time.Now()); n != 5 {
		t.Fatalf("العدّاد قاس %d بدل ٥", n)
	}
	progStart("usertemp")
	defer progStop()
	if _, _, err := cleanDir(it.Root, it.MinAge, false); err != nil {
		t.Fatalf("cleanDir: %v", err)
	}
	snap := progSnapshot()
	if snap["total"] != 5 {
		t.Fatalf("الإجمالي في اللوحة %v بدل ٥", snap["total"])
	}
	if snap["done"] != 5 {
		t.Fatalf("المنفّذ في اللوحة %v بدل ٥", snap["done"])
	}
}

// العيب الثاني: تاب «تشخيص تلقائي» لسه بينفّذ الحذف المتزامن. دلوقتي بيرفض
// وبيوجّه لقسم التنظيف، ومفيش أي تنفيذ من المسار ده.
func TestAutoAgentApproveNeverExecutesCleanItems(t *testing.T) {
	resetAuto(t)
	st := readAutoState()
	st.Proposals = []autoProposal{sampleProposal("usertemp", 100)}
	st.Proposals[0].State = autoStateProposed
	if err := writeAutoState(st); err != nil {
		t.Fatalf("كتابة الحالة: %v", err)
	}
	autoApplyCalls = 0

	res, err := autoAgentApprove("usertemp", true)
	if err == nil {
		t.Fatalf("المسار ده كان لازم يرفض، بس رجّع %v", res)
	}
	if autoApplyCalls != 0 {
		t.Fatalf("المسار ده نفّذ حذف متزامن: %d مرة", autoApplyCalls)
	}
	if !strings.Contains(err.Error(), "تنظيف") {
		t.Fatalf("الرسالة لازم توجّه لقسم التنظيف: %q", err.Error())
	}
}

// العيب الثالث: عملية اتقفل البرنامج وهي شغالة تفضل «شغالة» للأبد.
func TestJobWithoutHeartbeatIsReportedInterrupted(t *testing.T) {
	withDataDir(t)
	old := time.Now().Add(-2 * time.Hour).Format(time.RFC3339)
	j := &cleanJob{ID: "job-dead", Item: "usertemp", State: "running", Started: old, Beat: old}
	jobMu.Lock()
	curJob = nil
	jobMu.Unlock()
	b, _ := json.Marshal(j)
	if err := os.WriteFile(cleanJobPath(), b, 0o600); err != nil {
		t.Fatalf("كتابة حالة العملية: %v", err)
	}
	snap := jobSnapshot()
	if snap["state"] != "interrupted" {
		t.Fatalf("عملية من ساعتين من غير نبضة اتقال عنها %v", snap["state"])
	}
	if snap["stale"] != true {
		t.Fatal("لازم تتحسب «وقفت» عشان الشاشة تقولها")
	}
	if _, ok := snap["result"]; ok {
		t.Fatal("مفيش نتيجة محفوظة، فممنوع نعرض نتيجة")
	}

	// عملية حيّة بنبضة حديثة تفضل «جارية».
	fresh := &cleanJob{ID: "job-live", Item: "usertemp", State: "running",
		Started: time.Now().Format(time.RFC3339), Beat: time.Now().Format(time.RFC3339)}
	b2, _ := json.Marshal(fresh)
	_ = os.WriteFile(cleanJobPath(), b2, 0o600)
	if s2 := jobSnapshot(); s2["state"] != "running" {
		t.Fatalf("عملية حيّة اتقال عنها %v", s2["state"])
	}
}

// حماية من الرجوع: النتيجة بتقرا «الإلغاء وقف فعلًا» مش العلم العام،
// والحلقة نفسها اللي بتعلّمه.
func TestCancelSourceOfTruthIsTheLoop(t *testing.T) {
	src := readFileOrFail(t, "clean.go")
	if !strings.Contains(src, "out.Cancelled = progCancelStopped()") {
		t.Fatal("النتيجة لازم تقرا الإلغاء اللي وقف التنفيذ فعلًا")
	}
	if strings.Contains(src, "out.Cancelled = cleanCancel.Load()") {
		t.Fatal("رجعت للعلم العام تاني: هتقول «اتلغى» والتنفيذ كمّل")
	}
	if !strings.Contains(src, "progMarkCancel()") {
		t.Fatal("الحلقة لازم تعلّم إن الإلغاء وقفها")
	}
	if !strings.Contains(src, "progSetTotal(countEligibleFiles(") {
		t.Fatal("العدّاد لازم يتقاس لكل بند، مش للسلة بس")
	}
	rec := readFileOrFail(t, "recycle_scan.go")
	if !strings.Contains(rec, "progMarkCancel()") {
		t.Fatal("حلقة السلة كمان لازم تعلّم الإلغاء")
	}
}

// مسار الحذف من تاب «تشخيص تلقائي» ممنوع يرجع: مفيش دايالوج متصفح ولا تنفيذ.
func TestAutoAgentTabHasNoDeletePath(t *testing.T) {
	js := readFileOrFail(t, "ui/app.js")
	if strings.Contains(js, "window.confirm('هيتنفّذ البند ده بس") {
		t.Fatal("دايالوج المتصفح رجع في مسار الحذف")
	}
	if !strings.Contains(js, "افتحه في قسم التنظيف") {
		t.Fatal("التاب لازم يوجّه المستخدم لقسم التنظيف")
	}
	// الاستدعاء المسموح بيه للـendpoint يبقى موجود للاختبار بس، مش للتنفيذ.
	if !strings.Contains(js, "data-tab=\"clean\"") {
		t.Fatal("زرار التوجيه لازم يفتح تاب التنظيف فعلًا")
	}
}

func readFileOrFail(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("قراءة %s: %v", p, err)
	}
	return string(b)
}
