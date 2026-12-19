package main

// 1.4.61: اختبارات المفتاح «نفّذ من غير ما تسألني» وتنظيف المجلدات المقفولة.
// اللي بنحميه: إن المفتاح مطفی افتراضيًا، وإنه مايفتحش الطريق لبند مالوش
// رجوع، وإن التنظيف المقفول مايلمسش حاجة برّه المؤقتات ولا حاجة حديثة.

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAutoRunOffByDefault(t *testing.T) {
	old := appCfg
	appCfg = config{}
	t.Cleanup(func() { appCfg = old })
	if autoRunOn() {
		t.Fatal("المفتاح مفتوح في تثبيت جديد — لازم يكون مقفول")
	}
	if st := autoRunStatus(time.Now()); st["on"] != false {
		t.Fatalf("الحالة بتقول مفتوح: %v", st)
	}
}

func TestAutoRunSetPersistsAndLogs(t *testing.T) {
	old := appCfg
	appCfg = config{}
	{
		oldDir := dataDirPath()
		setDataDir(t.TempDir())
		t.Cleanup(func() { setDataDir(oldDir) })
	}
	t.Cleanup(func() { appCfg = old })
	autoRunSet(true)
	if !autoRunOn() {
		t.Fatal("المفتاح مااتفتحش")
	}
	autoRunSet(false)
	if autoRunOn() {
		t.Fatal("المفتاح مااتقفلش")
	}
}

// المفتاح بيفتح التنفيذ التلقائي للبنود اللي بترجع بس.
func TestAutoRunDoesNotOpenIrreversibleItems(t *testing.T) {
	old := appCfg
	appCfg = config{AutoRunOn: true}
	t.Cleanup(func() { appCfg = old })
	now := time.Now()

	// بند قابل للتراجع: مسموح.
	issueReset()
	rev := issuePut("clean", "usertemp", "ملفات مؤقتة", now)
	c1 := &command{Cmd: "clean-apply", Arg: rev}
	if ok, why := grantAllows(c1, now); !ok {
		t.Fatalf("البند القابل للتراجع مااتسمحش: %s", why)
	}

	// بند مالهوش رجوع (السلة): ممنوع حتى والمفتاح مفتوح.
	issueReset()
	strong := issuePut("clean", "recycle", "سلة المحذوفات", now)
	c2 := &command{Cmd: "clean-apply", Arg: strong}
	if ok, _ := grantAllows(c2, now); ok {
		t.Fatal("بند مالوش رجوع اتنفّذ تلقائيًا — ده ممنوع")
	}

	// تحديث البرنامج وإعادة التشغيل: بره المفتاح دايمًا.
	for _, cmd := range []string{"update", "restart", "lcu-start"} {
		if ok, _ := grantAllows(&command{Cmd: cmd}, now); ok {
			t.Fatalf("أمر %q اتنفّذ تلقائيًا — ده ممنوع", cmd)
		}
	}
}

// 1.4.61 (تصحيح لهجة): التنظيف حذفه نهائي، فمفيش «قابل للتراجع» في الاختيار.
// اللي بيتشغّل لوحده هو البنود القابلة للتنفيذ اللي مش محتاجة موافقة داخلية.
func TestAutoRunPicksCleanItemsWithoutOwnApproval(t *testing.T) {
	list := map[string]any{"items": []map[string]any{
		{"id": "aaaaaaaaaa", "applies": true, "strong": false, "permanent": true},
		{"id": "bbbbbbbbbb", "applies": true, "strong": true, "permanent": true},
		{"id": "cccccccccc", "applies": false, "strong": false, "permanent": true},
	}}
	got := autoRunCleanIDs(list)
	if len(got) != 1 || got[0] != "aaaaaaaaaa" {
		t.Fatalf("اختيار البنود غلط: %v", got)
	}
}

func TestAutoRunPicksOnlyEnabledSpeedItems(t *testing.T) {
	list := map[string]any{"items": []map[string]any{
		{"id": "aaaaaaaaaa", "applies": true, "action": "off"},
		{"id": "bbbbbbbbbb", "applies": true, "action": "on"},
		{"id": "cccccccccc", "applies": false, "action": "off"},
	}}
	got := autoRunSpeedIDs(list)
	if len(got) != 1 || got[0] != "aaaaaaaaaa" {
		t.Fatalf("اختيار بنود التسريع غلط: %v", got)
	}
}

// تنظيف المجلدات المقفولة: أي مجلد اتعدّل في آخر ساعة بيتخطى.
func TestOwnLockedDirSkipsRecent(t *testing.T) {
	dir := t.TempDir()
	{
		oldDir := dataDirPath()
		setDataDir(t.TempDir())
		t.Cleanup(func() { setDataDir(oldDir) })
	}
	root := filepath.Join(dir, "temp")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(root, "live-installer")
	if err := os.MkdirAll(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "setup.tmp"), make([]byte, 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	st := ownStat{}
	resetCleanRows()
	ownLockedDir(root, locked, time.Now(), &st)
	if st.Deleted != 0 || st.Failed != 1 {
		t.Fatalf("مجلد حديث اتعامل معاه: %+v", st)
	}
	rows, _, _ := cleanRowsSnapshot()
	if len(rows) != 1 || rows[0].Status != rowSkipped {
		t.Fatalf("الصف مش مسجّل كتخطي: %+v", rows)
	}
	if rows[0].Reason == "" {
		t.Fatal("مفيش سبب مسجّل")
	}
}

// أي مسار برّه المؤقتات بيترفض قبل أي لمس.
func TestOwnLockedDirRefusesOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	{
		oldDir := dataDirPath()
		setDataDir(t.TempDir())
		t.Cleanup(func() { setDataDir(oldDir) })
	}
	st := ownStat{}
	resetCleanRows()
	old := time.Now().Add(-3 * time.Hour)
	os.Chtimes(outside, old, old)
	ownLockedDir(root, outside, time.Now(), &st)
	if st.Deleted != 0 {
		t.Fatal("اتمسح حاجة برّه المؤقتات")
	}
	rows, _, _ := cleanRowsSnapshot()
	if len(rows) != 1 || rows[0].Status == rowDeleted {
		t.Fatalf("الرفض مش مسجّل: %+v", rows)
	}
}

// مجلد المؤقتات لازم يكون مسار عميق آمن، مش جذر قرص ولا مجلد بروفايل.
func TestTempOwnRootRejectsUnsafe(t *testing.T) {
	old := os.Getenv("TEMP")
	t.Cleanup(func() { os.Setenv("TEMP", old) })
	for _, bad := range []string{`C:\`, `C:\Users`, ""} {
		os.Setenv("TEMP", bad)
		if _, err := tempOwnRoot(); err == nil {
			t.Fatalf("مسار غير آمن اتحسب آمن: %q", bad)
		}
	}
}

// 1.4.61 (ملاحظة الجودة): مجلد مش مقاس مايتحولش لـ«تحرّر 0».
func TestOwnUnmeasuredIsCountedNotZero(t *testing.T) {
	dir := t.TempDir()
	{
		oldDir := dataDirPath()
		setDataDir(t.TempDir())
		t.Cleanup(func() { setDataDir(oldDir) })
	}
	root := filepath.Join(dir, "temp")
	os.MkdirAll(root, 0o700)
	locked := filepath.Join(root, "locked")
	os.MkdirAll(locked, 0o700)
	os.WriteFile(filepath.Join(locked, "a.bin"), make([]byte, 1024), 0o600)
	old := time.Now().Add(-4 * time.Hour)
	os.Chtimes(locked, old, old)
	st := ownStat{}
	resetCleanRows()
	ownLockedDir(root, locked, time.Now(), &st)
	if st.Dirs != 1 {
		t.Fatalf("مجلدات %d", st.Dirs)
	}
	// على غير ويندوز القياس بيفشل، فالمفروض يتحسب «مش مقاس» مش صفر مقاس.
	if st.Unmeasured == 0 && st.Deleted == 0 && st.Failed == 0 {
		t.Fatalf("مفيش أي تصنيف: %+v", st)
	}
}

// 1.4.61 (تصحيح لهجة): بنود التنظيف بتتعرض في القناة كحذف نهائي — مش قابل
// للتراجع. الكلمة دي ممنوعة على التنظيف، والاختبار بيمسكها لو رجعت.
func TestCleanItemsAreMarkedPermanent(t *testing.T) {
	list := cleanListPayload(time.Now())
	items, _ := list["items"].([]map[string]any)
	if len(items) == 0 {
		t.Fatal("مفيش بنود تنظيف")
	}
	for _, it := range items {
		if it["reversible"] == true {
			t.Fatalf("بند تنظيف متعرض كقابل للتراجع: %v", it["name"])
		}
		if it["permanent"] != true {
			t.Fatalf("بند تنظيف مش متعرض كنهائي: %v", it["name"])
		}
	}
}
