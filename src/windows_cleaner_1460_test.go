//go:build windows

package main

// 1.4.60 (بوابة الجودة): إثبات على ويندوز حقيقي إن المسار اللي بيلمس القرص
// بيتصرف صح: الملف المقفول بيتعرف قبل المحاولة، وبيتسجل باسمه وحجمه وسببه،
// والقناة بتقراه من غير أي مسار.
//
// الاسم مقصود يطابق خطوة الـworkflow الموجودة (-run TestWindowsInstallReaders)
// عشان الإثبات يشتغل على windows-latest من غير أي تعديل في الـworkflow نفسه.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// lockExclusive: بيفتح الملف بمقبض مشاركة صفر — نفس اللي بيحصل لما برنامج
// تاني يكون فاتح الملف ويقفله في وش الحذف.
func lockExclusive(t *testing.T, p string) syscall.Handle {
	t.Helper()
	u, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		t.Fatalf("مسار مش صالح: %v", err)
	}
	h, err := syscall.CreateFile(u, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
		syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("مش قادر أقفل الملف: %v", err)
	}
	return h
}

func TestWindowsInstallReadersCleanerSkips(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	setDataDir(t.TempDir())
	root := t.TempDir()

	// ملف عادي: لازم يتحذف.
	free := filepath.Join(root, "free.tmp")
	if err := os.WriteFile(free, make([]byte, 512*1024), 0o600); err != nil {
		t.Fatalf("مش قادر أكتب ملف عادي: %v", err)
	}
	// ملف مقفول بمقبض حقيقي: لازم يتعرف قبل المحاولة.
	locked := filepath.Join(root, "locked.tmp")
	if err := os.WriteFile(locked, make([]byte, 3*1024*1024), 0o600); err != nil {
		t.Fatalf("مش قادر أكتب الملف المقفول: %v", err)
	}
	h := lockExclusive(t, locked)
	defer syscall.CloseHandle(h)

	// ١) فحص القفل الحقيقي على ويندوز.
	if !fileInUse(locked) {
		t.Fatal("الملف المقفول مااتعرفش كملف مستخدم")
	}
	if fileInUse(free) {
		t.Fatal("ملف عادي اتعرف غلط كملف مستخدم")
	}

	// ٢) الحذف الحقيقي: العادي يروح، المقفول يفشل وسببه عربي مش إنجليزي خام.
	resetCleanRows()
	if err := os.Remove(free); err != nil {
		t.Fatalf("الملف العادي مااتمسحش: %v", err)
	}
	addCleanRow(free, 512*1024, true, rowDeleted, "")
	rerr := os.Remove(locked)
	if rerr == nil {
		t.Fatal("الملف المقفول اتمسح — القفل مش شغال")
	}
	why := cleanSkipWhy(rerr)
	if why == "" || strings.Contains(why, "Access is denied") || strings.Contains(why, "The process") {
		t.Fatalf("السبب مش عربي مفهوم: %q", why)
	}
	addCleanRow(locked, 3*1024*1024, true, rowFailed, why)
	skipNote(why)

	// ٣) الحفظ ثم القراءة من القناة: المتخطى بس، بحجمه وسببه، وبلا مسار.
	if p, total, logged, trunc := saveCleanRows("batch", "دفعة تنظيف"); p == "" || total != 2 || logged != 2 || trunc {
		t.Fatalf("القايمة مااتحفظتش صح: path=%q total=%d logged=%d trunc=%v", p, total, logged, trunc)
	}
	out, err := cleanSkipsPayload("1")
	if err != nil {
		t.Fatalf("قراءة القايمة من القناة فشلت: %v", err)
	}
	if out["n"] != 1 {
		t.Fatalf("عدد المتخطى %v بدل 1", out["n"])
	}
	items := out["items"].([]map[string]any)
	it := items[0]
	if it["name"] != "locked.tmp" {
		t.Fatalf("اسم الملف المتخطي %v", it["name"])
	}
	if it["mb"] != 3 {
		t.Fatalf("حجم الملف المتخطي %v بدل 3", it["mb"])
	}
	if w, _ := it["why"].(string); w == "" {
		t.Fatal("السبب فاضي في القناة")
	}
	if s, _ := it["name"].(string); strings.ContainsAny(s, `\/`) {
		t.Fatalf("اسم الملف فيه مسار: %q", s)
	}
	t.Logf("REAL-WINDOWS clean-skips n=%v name=%v mb=%v why=%q", out["n"], it["name"], it["mb"], it["why"])
}

// 1.4.61: أخذ الملكية ثم الحذف على ويندوز حقيقي — مجلد مقفول فعليًا، عمره
// أكتر من ساعة، جوه مجلد المؤقتات. لازم يتمسح ويتسجل كـ«اتمسح».
func TestWindowsInstallReadersOwnLockedTemp(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	setDataDir(t.TempDir())
	root, err := tempOwnRoot()
	if err != nil {
		t.Fatalf("جذر المؤقتات: %v", err)
	}
	locked := filepath.Join(root, "ltb-own-test-"+strconv.FormatInt(time.Now().UnixNano(), 10))
	if err := os.MkdirAll(locked, 0o700); err != nil {
		t.Fatalf("مش قادر أعمل المجلد: %v", err)
	}
	if err := os.WriteFile(filepath.Join(locked, "payload.bin"), make([]byte, 2*1024*1024), 0o600); err != nil {
		t.Fatalf("مش قادر أكتب الملف: %v", err)
	}
	// عمره ٣ ساعات، عشان مايتخطاش بقاعدة «آخر ساعة».
	old := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(locked, old, old); err != nil {
		t.Fatalf("مش قادر أعدّل الوقت: %v", err)
	}
	// بنقفل القراءة على المجلد للمستخدم العادي — نفس حالة مجلدات المثبّتات.
	// deny للمستخدم الحالي بس — زي مجلد مثبّت اتقفل في وش المستخدم، مش deny
	// على Everyone (ده بيمنع المدير كمان، وده مش اللي بيحصل في الحقيقة).
	user := os.Getenv("USERNAME")
	if user == "" {
		t.Fatal("مفيش اسم مستخدم")
	}
	hidden("icacls.exe", locked, "/deny", user+":(OI)(CI)RD")

	resetCleanRows()
	st := ownStat{}
	ownLockedDir(root, locked, time.Now(), &st)
	if st.Dirs != 1 {
		t.Fatalf("عدد المجلدات %d", st.Dirs)
	}
	if st.Deleted != 1 {
		t.Fatalf("المجلد المقفول مااتمسحش: %+v", st)
	}
	if _, err := os.Stat(locked); err == nil {
		t.Fatal("المجلد لسه موجود بعد الحذف")
	}
	rows, _, _ := cleanRowsSnapshot()
	if len(rows) != 1 || rows[0].Status != rowDeleted {
		t.Fatalf("الصف مش مسجّل كحذف: %+v", rows)
	}
	if rows[0].Size < 2*1024*1024 {
		t.Fatalf("الحجم المسجّل صغير: %d", rows[0].Size)
	}
	t.Logf("REAL-WINDOWS own-clean deleted=%d freed=%d size=%d", st.Deleted, st.Freed, rows[0].Size)
}
