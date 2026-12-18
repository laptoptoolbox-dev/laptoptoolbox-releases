package main

// 1.4.57: تاب «الموافقات» + قفل على المورد نفسه.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ١) تاب الموافقات: موجود في الأقسام، فيه زرّين لكل بند، وبيتكلم مع نفس
// مسار الموافقة اللي الكارت بيستخدمه.
func Test1457ApprovalsTabExists(t *testing.T) {
	html := uiFileForTest(t, "index.html")
	if !strings.Contains(html, `data-tab="approvals"`) {
		t.Fatal("مفيش زرار تاب «الموافقات»")
	}
	if !strings.Contains(html, `id="approvals"`) {
		t.Fatal("مفيش قسم للموافقات في الصفحة")
	}
	if !strings.Contains(html, `id="apprlist"`) {
		t.Fatal("مفيش مكان لقايمة الأوامر المستنية")
	}
	js := uiFileForTest(t, "app.js")
	for _, need := range []string{"'approvals'", "async function apprLoad()", "async function apprDecide(",
		"'/api/channel/pending'", "'/api/channel/decide'", "textContent = 'نفّذ'", "textContent = 'إلغاء'"} {
		if !strings.Contains(js, need) {
			t.Fatalf("التاب ناقص: %q مش موجود في app.js", need)
		}
	}
	if !strings.Contains(js, "approvals: { k:") {
		t.Fatal("التاب مفيش له عنوان في MIH")
	}
}

// ٢) أمرين على نفس المورد: واحد بس بيدخل، والتاني بيترفض باسم المورد.
func Test1457SameResourceIsExclusive(t *testing.T) {
	resMu.Lock()
	resClaims = map[string]*resRec{}
	resMu.Unlock()
	old := resourceBusy["مكوّنات النظام"]
	busy := atomic.Bool{}
	resourceBusy["مكوّنات النظام"] = func() bool { return busy.Load() }
	t.Cleanup(func() { resourceBusy["مكوّنات النظام"] = old; resRelease("dism-repair", "x") })

	// محاكاة أمرين متوازيين على نفس المورد.
	var wg sync.WaitGroup
	var okCount atomic.Int32
	var lastErr atomic.Value
	for i, id := range []string{"cmd-a", "cmd-b"} {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			if err := resClaim("dism-repair", id); err == nil {
				okCount.Add(1)
				busy.Store(true) // الأمر الأول بقى شغال فعلًا على المكوّنات
				time.Sleep(50 * time.Millisecond)
				busy.Store(false)
				resRelease("dism-repair", id)
			} else {
				lastErr.Store(err.Error())
			}
		}(i, id)
	}
	wg.Wait()
	if okCount.Load() != 1 {
		t.Fatalf("دخل %d أوامر على نفس المورد، المفروض واحد", okCount.Load())
	}
	if s, _ := lastErr.Load().(string); !strings.Contains(s, "مكوّنات") {
		t.Fatalf("الرفض مش بيسمّي المورد: %q", s)
	}
	// وبعد ما الأول خلص، التاني بيعدي.
	busy.Store(false)
	if err := resClaim("dism-repair", "cmd-c"); err != nil {
		t.Fatalf("المورد فضل مقفول بعد ما الشغل خلص: %v", err)
	}
	resRelease("dism-repair", "cmd-c")
}

// ٣) موارد مختلفة مابتتعارضش، والقراءة الخفيفة من غير قفل.
func Test1457DifferentResourcesDoNotBlock(t *testing.T) {
	resMu.Lock()
	resClaims = map[string]*resRec{}
	resMu.Unlock()
	old1 := resourceBusy["مكوّنات النظام"]
	old2 := resourceBusy["تحديث ويندوز"]
	resourceBusy["مكوّنات النظام"] = func() bool { return false }
	resourceBusy["تحديث ويندوز"] = func() bool { return false }
	t.Cleanup(func() {
		resourceBusy["مكوّنات النظام"] = old1
		resourceBusy["تحديث ويندوز"] = old2
		resRelease("dism-repair", "r1")
		resRelease("lcu-start", "r2")
	})
	if err := resClaim("dism-repair", "r1"); err != nil {
		t.Fatal(err)
	}
	if err := resClaim("lcu-start", "r2"); err != nil {
		t.Fatalf("موردين مختلفين اتعارضوا: %v", err)
	}
	if err := resClaim("ping", "r3"); err != nil {
		t.Fatalf("أمر قراءة خفيف اترفض: %v", err)
	}
	// والقايمة بتعرض الموردين.
	if n := len(resSnapshot()); n != 2 {
		t.Fatalf("الموردين المشغولين %d مش ٢", n)
	}
}

// ٤) عدد الأقسام بقى ١٤ بطلب المستخدم — التست القديم كان بيثبّت ١٣.
func Test1457TabsAreFourteen(t *testing.T) {
	html := uiFileForTest(t, "index.html")
	if n := strings.Count(html, `data-tab="`); n != 14 {
		t.Fatalf("عدد أزرار الأقسام %d، المفروض 14", n)
	}
	js := uiFileForTest(t, "app.js")
	if n := strings.Count(js, ", 'approvals']"); n != 1 {
		t.Fatalf("قايمة الأقسام مش متحدّثة: %d", n)
	}
}

// ٥) التنظيف بقى بلا شرط عمر، والملف المستخدم بيتخطى بسببه.
func Test1457CleanHasNoAgeRuleAndReportsSkips(t *testing.T) {
	dir := os.TempDir()
	fresh := filepath.Join(dir, "ltb-fresh-1457.tmp")
	if err := os.WriteFile(fresh, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(fresh) })
	if !ageAllows(0, time.Now(), time.Now()) {
		t.Fatal("minAge=0 لازم يسمح بأي ملف")
	}
	if ageAllows(48*time.Hour, time.Now(), time.Now()) {
		t.Fatal("شرط ٤٨ ساعة لسه بيمنع الملف الجديد — ده العيب الأصلي")
	}
	if n := countEligibleFiles(dir, 0, time.Now()); n < 1 {
		t.Fatalf("الملف الجديد مش مرشح للتنظيف بعد إلغاء شرط العمر: %d", n)
	}
	it, ok := findItem("usertemp")
	if !ok || it.MinAge != 0 {
		t.Fatalf("بند TEMP لسه بشرط عمر: %v", it.MinAge)
	}
	for _, c := range []struct {
		err  error
		want string
	}{
		{errors.New("The process cannot access the file because it is being used by another process."), "الملف مستخدم دلوقتي"},
		{errors.New("Access is denied."), "محتاج صلاحية"},
		{errors.New("The directory is not empty."), "المجلد فيه ملفات مستخدمة"},
	} {
		if got := cleanSkipWhy(c.err); got != c.want {
			t.Fatalf("%v ⇒ %q، المفروض %q", c.err, got, c.want)
		}
	}
}

// ٦) 1.4.58 (مراجعة QA): التنزيل والتنظيف مش بيتقاطعوا في أي اتجاه.
func Test1458DownloadWaitsForClean(t *testing.T) {
	progStart("usertemp")
	defer progStop()
	sum, err := lcuStartCmd(&command{Cmd: "lcu-start", Arg: "kb=5066791"}, time.Now())
	if err != nil {
		t.Fatalf("مفروض يرفض بسبب مش خطأ: %v", err)
	}
	if sum["ok"] != false {
		t.Fatalf("lcu-start دخل والتنظيف شغال: %v", sum)
	}
	if why, _ := sum["why"].(string); !strings.Contains(why, "تنظيف") {
		t.Fatalf("السبب مش بيقول إن فيه تنظيف: %q", why)
	}
	if !inAppDir(filepath.Join(lcuDir(), "windows-lcu.cab")) {
		t.Fatalf("مجلد تنزيل التحديث مش مستثنى: %s", lcuDir())
	}
}
