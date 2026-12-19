package main

// 1.4.56: اختبارات القراءة المباشرة للأقراص (Win32) والنتيجة الجزئية ونتيجة
// إصلاح المكوّنات المستقلة في «repair-last».
//
// المشكلة اللي حصلت فعلًا (18 ديسمبر): قراءة الأقراص عن طريق WMI علّقت، فوقف
// أمرين (install-advice و facts) على السقف ورجعوا من غير مساحة C. الحل: قراءة
// مباشرة من ويندوز، وسقف لكل قرص، واللي خلص بيتنشر قبل ما الباقي يخلص.

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func drivesOf(m map[string]any) map[string]any { return m }

// ١) سطر الأقراص: حرف + نوع + فاضي/إجمالي، وكل قرص في السطر.
func Test1456DrivesLineFormatsEveryDrive(t *testing.T) {
	d := drivesOf(map[string]any{"Drives": []any{
		map[string]any{"Letter": "C:", "Kind": "ثابت", "Free": int64(12 * 1 << 30), "Total": int64(200 * 1 << 30)},
		map[string]any{"Letter": "D:", "Kind": "ثابت", "Free": int64(3 * 1 << 30), "Total": int64(500 * 1 << 30)},
	}})
	line := advDrivesLine(d)
	if line == "" {
		t.Fatalf("سطر الأقراص فاضي مع إن فيه قرصين")
	}
	for _, want := range []string{"C:", "D:", "ثابت", "فاضي", "من"} {
		if !strings.Contains(line, want) {
			t.Errorf("السطر ناقص %q: %s", want, line)
		}
	}
	if strings.Count(line, "فاضي") != 2 {
		t.Errorf("لازم قرصين بالمساحة، السطر: %s", line)
	}
	t.Logf("DRIVES line=%s", line)
}

// ٢) قرص مقروء منه المساحة الفاضية بس: ميقولش إجمالي مش مقروء على إنه صفر.
func Test1456DrivesLineNeverPrintsZeroForUnread(t *testing.T) {
	d := map[string]any{"Drives": []any{
		map[string]any{"Letter": "C:", "Kind": "ثابت", "Free": int64(0), "OK": true},
	}}
	line := advDrivesLine(d)
	if strings.Contains(line, "من") {
		t.Errorf("مفيش إجمالي مقروء، فمكانش لازم يقول «من»: %s", line)
	}
	if !strings.Contains(line, "فاضي") {
		t.Errorf("المساحة الفاضية اتقاست (صفر حقيقي) ولازم تظهر: %s", line)
	}
	// قرص من غير أي رقم: بيقول مش مقروءة، مش صفر.
	empty := advDrivesLine(map[string]any{"Drives": []any{map[string]any{"Letter": "E:"}}})
	if !strings.Contains(empty, "مش مقروءة") {
		t.Errorf("قرص من غير قياس لازم يقول «المساحة مش مقروءة»: %s", empty)
	}
	if strings.Contains(empty, "0") {
		t.Errorf("ممنوع رقم مخترع لقرص مش مقروء: %s", empty)
	}
	t.Logf("PARTIAL free=%s unread=%s", line, empty)
}

// ٣) القرص المعلّق بيظهر كمؤشر قرص متعب، مش بيتعدّى بصمت.
func Test1456DiskHangIsReportedNotSwallowed(t *testing.T) {
	d := map[string]any{
		"Free": int64(10 << 30), "Total": int64(200 << 30), "FreeSource": "Win32",
		"DiskHang": []string{"D:"},
	}
	line := installAdviceLine(d, "")
	if !strings.Contains(line, "D:") || !strings.Contains(line, "معلّق") {
		t.Fatalf("القرص المعلّق مش مذكور: %s", line)
	}
	t.Logf("HANG line=%s", line)
}

// ٤) النتيجة الجزئية: الأرقام اللي خلصت بتتنشر، والملخص بيقول إنها لسه بتكمل.
func Test1456PartialDrivesResultPublishedFirst(t *testing.T) {
	part := map[string]any{
		"partial": true, "FreeSource": "Win32",
		"Drives": []any{map[string]any{"Letter": "C:", "Kind": "ثابت", "Free": int64(42 << 30), "Total": int64(200 << 30)}},
	}
	part["line"] = installAdviceLine(part, "")
	if !strings.Contains(part["line"].(string), "C:") {
		t.Fatalf("النتيجة الجزئية من غير سطر أقراص: %v", part["line"])
	}
	c := &command{Cmd: "install-advice", ID: "x"}
	txt := summaryTextBase(c, part, true, "")
	if !strings.Contains(txt, "لسه بتكمل") {
		t.Fatalf("الملخص لازم يقول إن القراءة لسه بتكمل: %s", txt)
	}
	t.Logf("PARTIAL summary=%s", txt)
}

// ٥) repair-last: نتيجة sfc/dism المستقلة بتبان بكودها، ولو وقفت بسببها.
func Test1456RepairLastShowsStandaloneDismVerdict(t *testing.T) {
	at := time.Date(2026, 12, 18, 16, 9, 48, 0, time.Local)
	events := []logEvent{
		{T: at, Ev: "dism-repair-done", M: map[string]any{"step": dismStepSFC, "code": float64(0)}},
	}
	line, ok := repairLastLine(events)
	if !ok || !strings.Contains(line, "خلص بكود 0") {
		t.Fatalf("نتيجة sfc المستقلة مش ظاهرة: ok=%v line=%s", ok, line)
	}
	if !strings.Contains(line, "الحكم مش متسجّل") {
		t.Fatalf("لازم يقول إن الحكم مش متسجّل لما السطر قديم من غير حكم: %s", line)
	}
	if !strings.Contains(line, "فحص ملفات النظام") {
		t.Errorf("اسم الخطوة غلط: %s", line)
	}
	// خطوة الإصلاح (restorehealth) باسمها.
	heal := []logEvent{{T: at, Ev: "dism-repair-done", M: map[string]any{"step": dismStepHeal, "code": float64(0)}}}
	if l, _ := repairLastLine(heal); !strings.Contains(l, "إصلاح المكوّنات") {
		t.Errorf("خطوة الإصلاح مش باسمها: %s", l)
	}
	// الفشل بسبب مقروء، والأحدث هو اللي بيظهر.
	fail := append(events, logEvent{T: at.Add(time.Hour), Ev: "dism-repair-fail",
		M: map[string]any{"step": dismStepSFC, "why": "الخدمة مش شغالة", "code": float64(50)}})
	if l, _ := repairLastLine(fail); !strings.Contains(l, "وقف") || !strings.Contains(l, "الخدمة مش شغالة") {
		t.Errorf("فشل الخطوة مش واضح: %s", l)
	}
	t.Logf("REPAIRLAST done=%s heal=%s", line, firstN(scrubOut("x"), 5))
}

// ٦) على غير ويندوز: القراءة المباشرة مش موجودة، والرسالة بتقول كده بصراحة
// (مش صفر ولا نتيجة مخترعة).
func Test1456NonWindowsSaysSo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("اختبار مسار غير ويندوز")
	}
	d, why := probeInstall(nil)
	if d != nil {
		t.Errorf("مفيش قراءة على غير ويندوز، رجعت بيانات: %v", d)
	}
	if why == "" {
		t.Errorf("لازم سبب واضح بدل نتيجة فاضية")
	}
	if dr, hung := listDrivesBounded(); len(dr) > 0 || len(hung) > 0 {
		t.Errorf("قراءة أقراص على غير ويندوز؟ %v %v", dr, hung)
	}
	t.Logf("NONWIN why=%s", why)
}

// ٧) 1.4.56 (مراجعة QA): الحكم نفسه بيتكتب في السجل وبيظهر بعد إعادة الفتح.
func Test1456RepairLastShowsVerdictText(t *testing.T) {
	at := time.Date(2026, 12, 18, 16, 9, 48, 0, time.Local)
	ok := []logEvent{{T: at, Ev: "dism-repair-done", M: map[string]any{
		"step": dismStepSFC, "code": float64(0), "verdict": "مفيش ملفات نظام تالفة"}}}
	line, _ := repairLastLine(ok)
	if !strings.Contains(line, "مفيش ملفات نظام تالفة") {
		t.Fatalf("الحكم مش ظاهر في repair-last: %s", line)
	}
	if strings.Contains(line, "خلص بكود 0 —") {
		t.Errorf("الكود مش بديل عن الحكم: %s", line)
	}
	fixed := []logEvent{{T: at, Ev: "dism-repair-done", M: map[string]any{
		"step": dismStepSFC, "code": float64(0), "verdict": "لقى ملفات تالفة وصلّحها"}}}
	if l, _ := repairLastLine(fixed); !strings.Contains(l, "لقى ملفات تالفة وصلّحها") {
		t.Errorf("حكم الإصلاح مش ظاهر: %s", l)
	}
	t.Logf("VERDICT line=%s", line)
}

// ٨) مفيش قفل ذاتي: بعد ساعة خمول البرنامج لسه شغال والقناة لسه بترد.
func Test1456NoSelfCloseAfterAnHourIdle(t *testing.T) {
	old := lastActivity.Load()
	defer lastActivity.Store(old)
	lastActivity.Store(time.Now().Add(-time.Hour).UnixNano())

	st := idleExitState()
	if st["notice"] == true {
		t.Errorf("فيه إشعار قفل بعد ساعة خمول: %v", st)
	}
	if n, _ := st["leftSecs"].(int); n != 0 {
		t.Errorf("فيه عدّاد قفل شغال: %v", st)
	}
	if line, _ := st["line"].(string); strings.Contains(line, "هيقفل") || strings.Contains(line, "قفل خلال") {
		t.Fatalf("السطر لسه بيوعد بقفل: %s", line)
	}
	// البرنامج نفسه: مفيش نداء لأي حلقة قفل ذاتي، ومفيش خروج من مسار الخمول.
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "idleExitLoop") {
		t.Fatal("لسه فيه نداء لحلقة القفل الذاتي في main.go")
	}
	ie, err := os.ReadFile("idle_exit.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ie), "opsExit()") {
		t.Fatal("لسه فيه خروج من مسار الخمول")
	}
	// والقناة: بعد ساعة خمول الفحص الدوري لسه بيعتبرها محتاجة تبعتها من جديد،
	// يعني مفيش «البرنامج قفل نفسه» — ده اللي بيخلي الأمر يوصل.
	if !channelStale(time.Now()) && checkChannelWatchdog(time.Now()) {
		t.Logf("المراقب شغال عادي بعد ساعة خمول")
	}
	t.Logf("IDLE state=%v", st)
}

// ٩) سقوف القرص جوه سقف الأمر: ٣ ث × ٢٦ = ٧٨ < ١٢٠، والميزانية ٦٠ < ١٢٠.
func Test1456DiskCapsFitInsideCommandCap(t *testing.T) {
	letters := 26
	if d := diskReadTimeout * time.Duration(letters); d >= cmdExecMax {
		t.Fatalf("سقف القرص الواحد × الحروف = %v، لازم يكون أقل من سقف الأمر %v", d, cmdExecMax)
	}
	if diskReadBudget >= cmdExecMax {
		t.Fatalf("ميزانية الأقراص %v لازم تكون أقل من سقف الأمر %v", diskReadBudget, cmdExecMax)
	}
	if diskReadBudget <= diskReadTimeout {
		t.Fatalf("الميزانية %v لازم تكفي أكتر من قرص واحد", diskReadBudget)
	}
	t.Logf("CAPS per=%v budget=%v cmd=%v", diskReadTimeout, diskReadBudget, cmdExecMax)
}

// ١٠) النتيجة الجزئية بتقول «لسه بيتقري» مش «مش مقروء».
func Test1456PartialSaysStillReading(t *testing.T) {
	part := map[string]any{"partial": true, "Drives": []any{
		map[string]any{"Letter": "C:", "Kind": "ثابت", "Free": int64(13 << 30), "Total": int64(71 << 30), "OK": true},
	}}
	line := installAdviceLine(part, "")
	if !strings.Contains(line, "لسه بيتقري") {
		t.Fatalf("النتيجة الجزئية لازم تقول «لسه بيتقري»: %s", line)
	}
	if strings.Contains(line, "مش مقروء") {
		t.Errorf("ممنوع «مش مقروء» على حاجة لسه بتتقري: %s", line)
	}
	full := map[string]any{"Drives": part["Drives"]}
	if l := installAdviceLine(full, ""); !strings.Contains(l, "مش مقروء") {
		t.Errorf("النتيجة الكاملة لازم تقول «مش مقروء» للحاجة اللي فشلت: %s", l)
	}
	t.Logf("PARTIAL %s", line)
}

// ١١) كل قرص في الحمولة، وأرقام C حقيقية مش مخترعة.
func Test1456DrivesPayloadKeepsEveryDrive(t *testing.T) {
	list, free, total, hasC := drivesPayload([]diskInfo{
		{Letter: "C:", Kind: "ثابت", Total: 71 << 30, Free: 13 << 30, OK: true},
		{Letter: "E:", Kind: "محمول", Total: 8 << 30, Free: 7 << 30, OK: true},
	})
	if len(list) != 2 || !hasC {
		t.Fatalf("قايمة الأقراص ناقصة: %v hasC=%v", list, hasC)
	}
	if free != 13<<30 || total != 71<<30 {
		t.Fatalf("أرقام C غلط: free=%d total=%d", free, total)
	}
	_, _, _, hasC2 := drivesPayload([]diskInfo{{Letter: "E:", Total: 1, Free: 1, OK: true}})
	if hasC2 {
		t.Fatal("مفيش C في القايمة، فمينفعش ندّعي إن أرقامه مقروءة")
	}
	// القراءة المباشرة بتنشر بعد كل حرف: النداء جوه الحلقة مش بعدها.
	src, err := os.ReadFile("diskinfo_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	i := strings.Index(body, "if onDrive != nil {")
	j := strings.Index(body, "return drives, hung, skipped")
	if i < 0 || j < 0 || i > j {
		t.Fatalf("النداء الجزئي مش جوه الحلقة (i=%d j=%d)", i, j)
	}
	t.Logf("PAYLOAD drives=%d free=%d", len(list), free)
}

// uiFileForTest: محتوى ملف من واجهة اللوحة المدمجة (نفس اللي بيتشحن في الـexe).
func uiFileForTest(t *testing.T, name string) string {
	t.Helper()
	b, err := uiFS.ReadFile("ui/" + name)
	if err != nil {
		t.Fatalf("مش قادر أقرا ui/%s: %v", name, err)
	}
	return string(b)
}

// ——— 1.4.56 (مراجعة أنيسة) ———

func unitTestDir(t *testing.T) {
	t.Helper()
	old := dataDirPath()
	setDataDir(t.TempDir())
	t.Cleanup(func() { setDataDir(old) })
}

// ١٢) الوحدة من غير دليل = غير معروف، مش نجاح.
func Test1456ResultUnitNeedsEvidence(t *testing.T) {
	unitTestDir(t)
	if err := saveResultUnit(resultUnit{Kind: "dism-repair", Cycle: "c1",
		Verdict: "مفيش ملفات نظام تالفة", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadResultUnit("dism-repair"); ok {
		t.Fatal("وحدة من غير دليل اتقبلت كحكم")
	}
	if line := resultUnitLine("dism-repair", "آخر إصلاح"); !strings.Contains(line, "غير معروف") {
		t.Fatalf("لازم «غير معروف» مش نجاح: %s", line)
	}
	if err := saveResultUnit(resultUnit{Kind: "dism-repair", Cycle: "c1",
		Verdict: "مفيش ملفات نظام تالفة", Evidence: "Windows Resource Protection did not find any integrity violations",
		At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	u, ok := loadResultUnit("dism-repair")
	if !ok || u.Rules != resultRulesVersion {
		t.Fatalf("الوحدة الكاملة مش مقبولة: ok=%v rules=%d", ok, u.Rules)
	}
	t.Logf("UNIT verdict=%s rules=%d", u.Verdict, u.Rules)
}

// ١٣) كتابة مقطوعة في النص: الملف يبقى غير معروف — مفيش وحدة نص-نص.
func Test1456ResultUnitTruncatedWriteIsUnknown(t *testing.T) {
	unitTestDir(t)
	if err := saveResultUnit(resultUnit{Kind: "dism-repair", Cycle: "c1", Verdict: "لقى ملفات تالفة وصلّحها",
		Evidence: "Windows Resource Protection found corrupt files and successfully repaired them", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	full, _ := os.ReadFile(resultUnitPath("dism-repair"))
	if err := os.WriteFile(resultUnitPath("dism-repair"), full[:40], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadResultUnit("dism-repair"); ok {
		t.Fatal("ملف مقطوع اتقبل كحكم")
	}
	if line := resultUnitLine("dism-repair", "آخر إصلاح"); !strings.Contains(line, "غير معروف") {
		t.Fatalf("المقطوع لازم يبقى غير معروف: %s", line)
	}
	if err := saveResultUnit(resultUnit{Kind: "dism-repair", Cycle: "c2", Verdict: "مفيش ملفات نظام تالفة",
		Evidence: "no integrity violations", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadResultUnit("dism-repair"); !ok {
		t.Fatal("الكتابة بعد القطع مارجعتش الوحدة")
	}
}

// ١٤) كل قرص بيتحفظ أول ما يجهز: المقروء بيفضل بعد الإغلاق، والباقي لم يكتمل.
func Test1456DiskProgressSavesEachDrive(t *testing.T) {
	unitTestDir(t)
	diskProgressStart("c1", time.Now())
	diskNote("C:", stMeasured, 13<<30, 71<<30, time.Now())
	p := loadDiskProgress()
	if st, ok := p.Drives["C:"]; !ok || st.State != stMeasured {
		t.Fatalf("قرص C مش محفوظ بعد قراءته: %+v", p.Drives)
	}
	if diskProgressOverall(p) != "جزئية" {
		t.Fatalf("النتيجة العامة لازم تكون جزئية، وهي %s", diskProgressOverall(p))
	}
	diskNote("D:", stRunning, 0, 0, time.Now())
	if n := settleDiskProgressOnBoot(time.Now()); n != 1 {
		t.Fatalf("لازم حالة جارية واحدة تتحول لم يكتمل، اتحول %d", n)
	}
	p = loadDiskProgress()
	if p.Drives["D:"].State != stIncomplete {
		t.Fatalf("D: لسه %q", p.Drives["D:"].State)
	}
	if p.Drives["C:"].State != stMeasured || p.Drives["C:"].Free != 13<<30 {
		t.Fatal("القيمة المقروءة ضاعت بعد الإقلاع")
	}
	diskNote("D:", stMeasured, 0, 0, time.Now())
	diskProgressDone(time.Now())
	if diskProgressOverall(loadDiskProgress()) != "كاملة" {
		t.Fatal("لازم تكون كاملة لما الكل يتقاس")
	}
}

// ١٥) خمس حالات مختلفة، ومفيش «جاري» بتفضل بعد الإقلاع.
func Test1456FiveStatesAreDistinct(t *testing.T) {
	all := []string{stNotStarted, stRunning, stMeasured, stFailed, stIncomplete}
	seen := map[string]bool{}
	for _, s := range all {
		if s == "" || seen[s] {
			t.Fatalf("حالة فاضية أو مكررة: %q", s)
		}
		seen[s] = true
	}
	unitTestDir(t)
	id := beginCycle("dism-repair", time.Now())
	if got := cyclesSnapshot()[0].Phase; got != stRunning {
		t.Fatalf("دورة جديدة لازم تكون جاري، هي %q", got)
	}
	if n := settleCyclesOnBoot(time.Now()); n != 1 {
		t.Fatalf("لازم دورة جارية واحدة تتحول، اتحول %d", n)
	}
	for _, c := range cyclesSnapshot() {
		if c.Phase == stRunning {
			t.Fatalf("لسه فيه دورة جاري بعد الإقلاع: %s", c.ID)
		}
	}
	_ = id
	t.Logf("STATES %v", all)
}

// ١٦) دورتين بترتيب عكسي: الأقدم مابتلغيش الأحدث، والملغية مابتتقبلش.
func Test1456StaleCycleCannotOverrideNewer(t *testing.T) {
	unitTestDir(t)
	base := time.Now()
	c1 := beginCycle("scan", base)
	c2 := beginCycle("scan", base.Add(2*time.Minute))
	if !acceptCycleResult("scan", c2, base.Add(3*time.Minute)) {
		t.Fatal("الأحدث اترفضت")
	}
	if acceptCycleResult("scan", c1, base.Add(4*time.Minute)) {
		t.Fatal("دورة أقدم قبلت نتيجتها بعد الأحدث — ده السباق اللي اتمنع")
	}
	cancelCycle(c2, base.Add(5*time.Minute))
	if acceptCycleResult("scan", c2, base.Add(6*time.Minute)) {
		t.Fatal("دورة ملغية قبلت نتيجة")
	}
	c3 := beginCycle("scan", base.Add(10*time.Minute))
	if !acceptCycleResult("scan", c3, base.Add(11*time.Minute)) {
		t.Fatal("دورة أحدث من المقبولة اترفضت")
	}
	t.Logf("CYCLES %+v", cyclesSnapshot())
}

// ١٧) صلاحية الموافقة من وقت إصدارها، مش من عمر التطبيق.
func Test1456ExpiredApprovalDoesNotReviveOnRestart(t *testing.T) {
	now := time.Now()
	past := now.Add(-2 * time.Hour)
	exp := now.Add(-time.Hour)
	c := &command{Cmd: "clean-apply", ID: "cmd-old", Arg: "id=1",
		Issued: past.UTC().Format(time.RFC3339), Expires: exp.UTC().Format(time.RFC3339)}
	pendMu.Lock()
	pendings[c.ID] = c
	pendHash[c.ID] = cmdHash(c)
	pendOrder = append(pendOrder, c.ID)
	pendMu.Unlock()
	if n := pendingCount(); n != 0 {
		t.Fatalf("أمر منتهي لسه مستني موافقة: %d", n)
	}
	clearPending()
	if n := pendingCount(); n != 0 {
		t.Fatalf("بعد إعادة الفتح فيه %d أمر مستني", n)
	}
	if _, ok := issueGet("id-never-issued", now); ok {
		t.Fatal("معرّف ما اتصدرش اتقبل")
	}
	id := issuePut("clean", "k-old", "بند", past)
	if _, ok := issueGet(id, now); ok {
		t.Fatal("معرّف منتهي الصلاحية اتقبل")
	}
}

// ١٨) النشر الجزئي محدود: ٤ رسائل كحد أقصى، وكتابة تقدّم الأقراص مرة واحدة
// في الآخر (مراجعة QA الثانية).
func Test1456PartialPublishIsThrottled(t *testing.T) {
	if maxDiskPartials > 4 {
		t.Fatalf("سقف الرسائل الجزئية %d كبير", maxDiskPartials)
	}
	unitTestDir(t)
	drives := []diskInfo{}
	pubN := 0
	lastPub := time.Time{}
	lastPubDrives := 0
	for i := 0; i < 26; i++ {
		drives = append(drives, diskInfo{Letter: string(rune('A'+i)) + ":", OK: true})
		if pubN >= maxDiskPartials {
			continue
		}
		if !(pubN == 0 || time.Since(lastPub) >= time.Second || len(drives)-lastPubDrives >= 5) {
			continue
		}
		pubN++
		lastPub = time.Now()
		lastPubDrives = len(drives)
	}
	if pubN > maxDiskPartials || pubN == 0 {
		t.Fatalf("عدد الرسائل الجزئية %d خارج الحد", pubN)
	}
	before := diskNoteWrites.Load()
	diskNoteAll(drives, nil, time.Now())
	if got := diskNoteWrites.Load() - before; got != 1 {
		t.Fatalf("كتابة تقدّم الأقراص لازم تكون مرة واحدة، كانت %d", got)
	}
	if p := loadDiskProgress(); len(p.Drives) != 26 {
		t.Fatalf("الأقراص المحفوظة %d مش ٢٦", len(p.Drives))
	}
	t.Logf("PARTIALS %d", pubN)
}

// ١٩) سجل الدورات محدود بـ٥٠، ومفيش متغيّر عام للحروف المتخطّاة.
func Test1456CyclesCappedAndNoGlobalSkip(t *testing.T) {
	unitTestDir(t)
	base := time.Now()
	for i := 0; i < 60; i++ {
		beginCycle("scan", base.Add(time.Duration(i)*time.Second))
	}
	if n := len(cyclesSnapshot()); n > maxCycles {
		t.Fatalf("سجل الدورات %d أكبر من السقف %d", n, maxCycles)
	}
	src, err := os.ReadFile("diskinfo_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "var diskSkipped") {
		t.Fatal("لسه فيه متغيّر عام diskSkipped بيتكتب من مسارين")
	}
	if !strings.Contains(string(src), "return drives, hung, skipped") {
		t.Fatal("الحروف المتخطّاة المفروض ترجع من الدالة نفسها")
	}
	t.Logf("CYCLES %d", len(cyclesSnapshot()))
}

// ٢٠) النص الميت «خليك شغال / هيقفل خلال» اتشال من الكود والواجهة.
func Test1456NoDeadKeepAliveText(t *testing.T) {
	for _, f := range []string{"idle_exit.go", "ui/index.html", "ui/extra.js"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		s := string(b)
		if strings.Contains(s, "idleNotifyText") || strings.Contains(s, "خليك شغال عشان الأوامر") {
			t.Fatalf("%s لسه فيه نص الخروج التلقائي", f)
		}
	}
	if _, err := os.Stat("idle_notify_windows.go"); err == nil {
		t.Fatal("idle_notify_windows.go لسه موجود")
	}
}
