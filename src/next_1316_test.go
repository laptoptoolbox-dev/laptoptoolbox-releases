package main

// اختبارات بنود ٨ و٩ من باك لوج 1.3.15: جذر TEMP الثابت، وإعادة محاولة قراءة
// بدء التشغيل. كل اختبار اتفكّر بكسر متعمّد قبل ما يتحسب.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ٩) مفيش بند «حجمه مش معروف» من غير سبب مكتوب. السبب بيوصل للقناة وللواجهة،
// مش صفر ولا فراغ.
func TestUnknownSizeAlwaysHasAReason(t *testing.T) {
	p := cleanListPayload(time.Now())
	items, _ := p["items"].([]map[string]any)
	if len(items) == 0 {
		t.Fatal("مفيش بنود في القائمة")
	}
	unknown := 0
	for _, it := range items {
		known, _ := it["known"].(bool)
		if known {
			continue
		}
		unknown++
		why, _ := it["why_unknown"].(string)
		if strings.TrimSpace(why) == "" {
			t.Fatalf("بند «%v» حجمه مش معروف ومفيش سبب مكتوب", it["name"])
		}
	}
	if unknown == 0 {
		t.Fatal("مفيش ولا بند مش معروف في بيئة الاختبار — الاختبار مش بيقيس حاجة")
	}
	for _, it := range items {
		if part, _ := it["partial"].(bool); part {
			if why, _ := it["why_unknown"].(string); strings.TrimSpace(why) == "" {
				t.Fatalf("بند «%v» قياسه ناقص ومفيش سبب", it["name"])
			}
		}
	}
}

// ٨) قراءة بدء التشغيل: فشل أول محاولة مابيسقّيش الأمر، والتانية بتنجح.
func TestStartupListRetriesOnce(t *testing.T) {
	// القيم الفعلية في البرنامج، مش قيم الاختبار: محاولة تانية ومهلة أطول.
	if startupListAttempts < 2 {
		t.Fatalf("عدد المحاولات في البرنامج %d، لازم 2 على الأقل", startupListAttempts)
	}
	if startupListTimeout < 60*time.Second {
		t.Fatalf("مهلة قراءة بدء التشغيل %v، لازم 60 ثانية على الأقل", startupListTimeout)
	}
	calls := 0
	old := opsPS2Why
	oldT, oldA := startupListTimeout, startupListAttempts
	startupListTimeout, startupListAttempts = time.Millisecond, 2
	opsPS2Why = func(key, envPath string, timeout time.Duration) (string, bool, string) {
		calls++
		if calls == 1 {
			return "", false, "استغرق أكثر من المهلة"
		}
		return `[{"Name":"OneDrive","State":"on","Hive":"HKCU"}]`, true, ""
	}
	t.Cleanup(func() { opsPS2Why = old; startupListTimeout, startupListAttempts = oldT, oldA })
	rows, err := startupList()
	if err != nil {
		t.Fatalf("المحاولة التانية ماشتغلتش: %v", err)
	}
	if calls != 2 {
		t.Fatalf("عدد المحاولات %d مش 2", calls)
	}
	if len(rows) != 1 || rows[0].Name != "OneDrive" {
		t.Fatalf("الصفوف غلط: %+v", rows)
	}
}

// ٨-ب) لو كل المحاولات فشلت، الخطأ بيقول السبب ومابيرجعش قائمة فاضية كأنها نجاح.
func TestStartupListFailsWithReasonAfterRetries(t *testing.T) {
	calls := 0
	old := opsPS2Why
	oldA := startupListAttempts
	startupListAttempts = 2
	opsPS2Why = func(key, envPath string, timeout time.Duration) (string, bool, string) {
		calls++
		return "", false, "استغرق أكثر من المهلة"
	}
	t.Cleanup(func() { opsPS2Why = old; startupListAttempts = oldA })
	rows, err := startupList()
	if err == nil {
		t.Fatal("رجع نجاح مع إن كل المحاولات فشلت")
	}
	if rows != nil {
		t.Fatal("رجع صفوف مع خطأ")
	}
	if !strings.Contains(err.Error(), "المهلة") {
		t.Fatalf("السبب مش واضح: %v", err)
	}
	if calls != 2 {
		t.Fatalf("عدد المحاولات %d مش 2", calls)
	}
}

// ١) بنود مجلد بدء التشغيل بتظهر في قائمة السرعة للعلم بس: مالهاش تعديل من هنا،
// وعمرها ما بتنفّذ. (قبل كده كانت ناقصة، فالعدد في اللوحة كان أقل من الفحص.)
func TestStartupFolderItemsAreListedReadOnly(t *testing.T) {
	old := opsPS2Why
	opsPS2Why = func(key, envPath string, timeout time.Duration) (string, bool, string) {
		return `[{"Name":"OneDrive","State":"on","Hive":"HKCU"},{"Name":"Send to OneNote","State":"off","Hive":"STARTUP"}]`, true, ""
	}
	t.Cleanup(func() { opsPS2Why = old })
	opsElevated = func() bool { return true }
	t.Cleanup(func() { opsElevated = func() bool { return true } })

	p, err := speedListPayload(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	items, _ := p["items"].([]map[string]any)
	if len(items) != 2 {
		t.Fatalf("عدد البنود %d مش 2 — بند المجلد مش ظاهر", len(items))
	}
	var folder map[string]any
	for _, it := range items {
		if it["hive"] == "STARTUP" {
			folder = it
		}
	}
	if folder == nil {
		t.Fatal("بند المجلد مش موجود في القائمة")
	}
	if ed, _ := folder["editable"].(bool); ed {
		t.Fatal("بند المجلد طلع قابل للتعديل")
	}
	if ap, _ := folder["applies"].(bool); ap {
		t.Fatal("بند المجلد طلع قابل للتنفيذ من القناة")
	}
	if why, _ := folder["why_not"].(string); strings.TrimSpace(why) == "" {
		t.Fatal("بند المجلد من غير سبب مكتوب")
	}
	switch n := p["applies"].(type) {
	case int:
		if n != 1 {
			t.Fatalf("عدد القابل للتنفيذ %v مش 1", n)
		}
	case float64:
		if int(n) != 1 {
			t.Fatalf("عدد القابل للتنفيذ %v مش 1", n)
		}
	default:
		t.Fatalf("نوع عدد القابل للتنفيذ غير متوقع: %T", p["applies"])
	}
	// والتعديل على بند مجلد لازم يترفض حتى لو حد بعت معرّفه.
	if _, err := speedApply(folder["id"].(string), time.Now()); err == nil {
		t.Fatal("speedApply قبل بند مجلد")
	}
}

// ٤) كارت التراجع: البند بيتسجل بحالته القديمة، ومستحيل يترجع من غير موافقة،
// وبعد التراجع مابيفضلش معلّق.
func TestUndoRecordsAndReverts(t *testing.T) {
	undoMu.Lock()
	undoList = nil
	undoMu.Unlock()
	var gotHive, gotName, gotMode string
	old := opsStartupSet
	opsStartupSet = func(hive, name, mode string) error {
		gotHive, gotName, gotMode = hive, name, mode
		return nil
	}
	t.Cleanup(func() { opsStartupSet = old })

	id := undoAddSpeed("OneDrive", "HKCU", "on")
	if len(undoPending()) != 1 {
		t.Fatalf("البند ماتسجلش")
	}
	if _, err := undoRun(id, false); err == nil {
		t.Fatal("التراجع اتنفّذ من غير موافقة صريحة")
	}
	if len(undoPending()) != 1 {
		t.Fatal("البند اتشال من غير تنفيذ")
	}
	e, err := undoRun(id, true)
	if err != nil {
		t.Fatalf("التراجع فشل: %v", err)
	}
	if gotHive != "HKCU" || gotName != "OneDrive" || gotMode != "on" {
		t.Fatalf("التراجع نادى %s/%s/%s بدل HKCU/OneDrive/on", gotHive, gotName, gotMode)
	}
	if e.BackTo != "on" {
		t.Fatalf("الحالة المرجّعة %q مش on", e.BackTo)
	}
	if len(undoPending()) != 0 {
		t.Fatal("البند لسه معلّق بعد التراجع — يقدر يترجع مرتين")
	}
	if _, err := undoRun(id, true); err == nil {
		t.Fatal("نفس البند اترجع مرتين")
	}
}

// ٤-ب) لو التراجع نفسه فشل، البند بيفضل معلّق عشان المستخدم يجرب تاني.
func TestUndoKeepsEntryWhenRevertFails(t *testing.T) {
	undoMu.Lock()
	undoList = nil
	undoMu.Unlock()
	old := opsStartupSet
	opsStartupSet = func(hive, name, mode string) error { return errors.New("النظام رفض") }
	t.Cleanup(func() { opsStartupSet = old })
	id := undoAddSpeed("X", "HKCU", "off")
	if _, err := undoRun(id, true); err == nil {
		t.Fatal("رجع نجاح والتنفيذ فشل")
	}
	if len(undoPending()) != 1 {
		t.Fatal("البند اختفى بعد فشل التراجع")
	}
}

// ٦) نص «محتاج مدير» بيتبع حالة الصلاحية الفعلية، مش نوع البند.
func TestAdminHintFollowsRealElevation(t *testing.T) {
	js, err := uiFS.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(js)
	if !strings.Contains(s, "const needAdmin = it.admin && ELEV === false;") {
		t.Fatal("نص الصلاحية مش مربوط بحالة البرنامج الفعلية")
	}
}

// ٤-ج) كارت التراجع موصول بالواجهة فعلًا: عنصر + نداء + مسار تنفيذ + تأكيد.
func TestUndoCardIsWired(t *testing.T) {
	html, err := uiFS.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `id="undobox"`) {
		t.Fatal("مفيش مكان لكارت التراجع في الصفحة")
	}
	js, err := uiFS.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(js)
	for _, need := range []string{"async function loadUndo()", "'/api/undo'", "'/api/undo/run'", "Confirmed: true", "loadUndo();"} {
		if !strings.Contains(s, need) {
			t.Fatalf("كارت التراجع ناقص: %q", need)
		}
	}
}

// QA 1.3.15-٢) قفل من عملية ميّتة/زومبي مايمنعش التشغيل.
func TestStaleLockFromDeadProcessIsTaken(t *testing.T) {
	releaseSingle()
	p := filepath.Join(dataDirPath(), "panel.lock")
	if err := os.WriteFile(p, []byte("999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !acquireSingle() {
		t.Fatal("قفل من عملية مش موجودة منع التشغيل")
	}
	releaseSingle()
}

// وقفل من عملية حيّة فعلًا (نفسنا) بيترفض.
func TestLiveLockIsRefused(t *testing.T) {
	releaseSingle()
	if !acquireSingle() {
		t.Fatal("أول قفل فشل")
	}
	if acquireSingle() {
		t.Fatal("قفل تاني اتنفّذ والقفل ماسك")
	}
	releaseSingle()
}

// procAlive: العملية 1 حيّة، ورقم كبير مش موجود مش حي.
func TestProcAlive(t *testing.T) {
	if !procAlive(1) {
		t.Fatal("العملية 1 اتقال عليها ميّتة")
	}
	if procAlive(999999) {
		t.Fatal("رقم عملية مش موجود اتقال عليه حي")
	}
}

// ٢) «مش مدعومة» مش «فشل»: مكوّن مش موجود على الجهاز مابيتحسبش قياس ناقص،
// ومابيتحسبش ضد الجهاز، وبيظهر بسبب مكتوب في قائمته الخاصة.
func TestUnsupportedIsNotAFailure(t *testing.T) {
	r := &Raw{}
	// البطارية: المكوّن نفسه مش موجود → «مش مدعومة».
	r.Battery = Probe{OK: false, Unsupported: true, Err: "غير مدعوم على هذه النسخة من ويندوز: no msft_battery"}
	// الذاكرة: فشل حقيقي → «قياس ناقص».
	r.Mem = Probe{OK: false, Err: "انتهت المهلة"}
	a := analyze(r)
	for _, m := range a.Missing {
		if strings.HasPrefix(m, "البطارية (") {
			t.Fatalf("المكوّن غير المدعوم اتحسب قياس ناقص: %s", m)
		}
	}
	found := false
	for _, u := range a.Unsupported {
		if strings.HasPrefix(u, "البطارية (") && strings.Contains(u, "no msft_battery") {
			found = true
		}
	}
	if !found {
		t.Fatalf("المكوّن غير المدعوم مش في قائمة unsupported: %v", a.Unsupported)
	}
	// ودرجته info مش mid — يعني مابيطلعش كتحذير.
	for _, it := range a.Items {
		if it.Cat == "unsupported" && it.Sev != "info" {
			t.Fatalf("درجة البند %q مش info", it.Sev)
		}
		if it.Cat == "unmeasured" && strings.Contains(it.Title, "البطارية") {
			t.Fatal("البطارية ظهرت كقياس ناقص وهي مش مدعومة")
		}
	}
	// والقياس الفاشل فعلًا (الذاكرة) لسه بيتحسب ناقص.
	seen := false
	for _, m := range a.Missing {
		if strings.HasPrefix(m, "الذاكرة (") {
			seen = true
		}
	}
	if !seen {
		t.Fatalf("القياس الفاشل الحقيقي مش في missing: %v", a.Missing)
	}
}
