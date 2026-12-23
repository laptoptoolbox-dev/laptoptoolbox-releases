package main

// qa-1325: قاعدة الصدق في الكود مش في النص بس.
// (أ) وعد بند swdist (٤٨ ساعة) لازم يكون هو نفس اللي الكود بينفّذه.
// (ب) لو القياس نفسه فشل، «مش عارف» مش «تم».
// (ج) ملفات صفر بايت بتتحسب ملفات اتمسحت.

import (
	"os"
	"strings"
	"testing"
	"time"
)

// (أ-١) 1.4.57 (طلب المستخدم): مفيش شرط عمر خلاص — النص والكود متطابقين
// على «كل الملفات اللي مش مستخدمة»، والملف المستخدم بيتخطى وبيتسجل.
func TestSwdistMinAgeMatchesItsPromise(t *testing.T) {
	for _, id := range []string{"swdist", "usertemp", "wintemp"} {
		it, ok := findItem(id)
		if !ok {
			t.Fatalf("بند %s مش موجود", id)
		}
		if it.MinAge != 0 {
			t.Fatalf("%s لسه بشرط عمر %v — طلب المستخدم إلغاؤه", id, it.MinAge)
		}
		if strings.Contains(it.Note, "٤٨") || strings.Contains(it.Note, "يومين") {
			t.Fatalf("%s النص لسه بيوعد بشرط عمر: %q", id, it.Note)
		}
		if !strings.Contains(it.Note, "مفيش شرط عمر") {
			t.Fatalf("%s النص مش بيقول إن مفيش شرط عمر: %q", id, it.Note)
		}
	}
}

// (أ-٢) الفلتر نفسه: الأقدم من ٤٨ ساعة يعدّي، والأحدث لأ.
func TestAgeAllowsHonoursMinAge(t *testing.T) {
	now := time.Now()
	if ageAllows(48*time.Hour, now, now.Add(-72*time.Hour)) != true {
		t.Fatal("ملف عمره ٧٢ ساعة لازم يعدّي مع شرط ٤٨")
	}
	if ageAllows(48*time.Hour, now, now.Add(-2*time.Hour)) != false {
		t.Fatal("ملف عمره ساعتين عدّى مع شرط ٤٨ — ده وعد مش صح")
	}
	if ageAllows(48*time.Hour, now, now.Add(-47*time.Hour)) != false {
		t.Fatal("ملف عمره ٤٧ ساعة عدّى مع شرط ٤٨")
	}
	if ageAllows(0, now, now) != true {
		t.Fatal("شرط صفر معناه الكل مسموح")
	}
}

// (ب) القياس الفاشل مش نجاح.
func TestDelivoptVerdictNeverFakesSuccess(t *testing.T) {
	if _, err := delivoptVerdict(1000, false, 0, true); err != errCannotMeasure {
		t.Fatalf("قياس قبل فاشل لازم يكون «مقدرتش أقيس»، طلع %v", err)
	}
	if _, err := delivoptVerdict(1000, true, 0, false); err != errCannotMeasure {
		t.Fatalf("قياس بعد فاشل لازم يكون «مقدرتش أقيس»، طلع %v", err)
	}
	if _, err := delivoptVerdict(1000, true, 1000, true); err != errNothingRemoved {
		t.Fatalf("مفيش تغيير لازم يكون «مفيش حاجة اتشالت»، طلع %v", err)
	}
	if f, err := delivoptVerdict(1000, true, 400, true); err != nil || f != 600 {
		t.Fatalf("المتوقع ٦٠٠ بايت فرق، طلع %d (%v)", f, err)
	}
}

// (ج) ملفات صفر بايت: العدد هو الحكم، مش البايتات.
func TestRecycleCountsZeroByteFilesAsDeleted(t *testing.T) {
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{
		"S-1-5-21-111/empty1.txt": "",
		"S-1-5-21-222/empty2.txt": "",
	})
	freed, deleted, failed, fails, _, err := recycleEmptyDrives([]string{root}, func(string) error { return nil }, os.Remove)
	if err != nil || failed != 0 {
		t.Fatalf("فشل غير متوقع: %v %v", err, fails)
	}
	if deleted != 2 || freed != 0 {
		t.Fatalf("المتوقع ملفين و٠ بايت، طلع %d و%d", deleted, freed)
	}
	if ok, why, _ := finishCleanVerdict(true, freed, deleted); !ok {
		t.Fatalf("بند مسح ملفين صفر بايت اتحسب «%s» — لازم يبقى نجاح", why)
	}
}

// (د) مفيش بند في الواجهة مش شغال: مفيش «مغلق»، وفيه زرار تطبيق حقيقي.
func TestAccelSectionHasNoDisabledPlaceholders(t *testing.T) {
	b, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	if strings.Contains(js, "مغلق في المرحلة 1") {
		t.Fatal("لسه فيه بند مكتوب عليه «مغلق في المرحلة 1» في الواجهة")
	}
	if !strings.Contains(js, "/api/speed/apply") {
		t.Fatal("زرار تطبيق بنود التسريع مش موصّل بالتنفيذ")
	}
	for _, a := range actionList {
		if a["id"] == "temp.move" || a["id"] == "power.plan" {
			t.Fatalf("البند %v مالوش تنفيذ ولسه معروض", a["id"])
		}
	}
}

// (هـ) 1.3.21: ناتج التنفيذ لازم يظهر في مكان ثابت مش بيتمسح مع إعادة رسم القايمة،
// ولازم يكون فيه مؤشر انتظار بعدّاد ثواني.
func TestCleanRunShowsPersistentStatusAndTicker(t *testing.T) {
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(js)
	if !strings.Contains(s, "function clStatus(") || !strings.Contains(s, "function clStart(") {
		t.Fatal("مفيش صندوق حالة ثابت للتنفيذ")
	}
	if !strings.Contains(s, "clStart(it.name)") {
		t.Fatal("مفيش مؤشر انتظار يبدأ قبل الطلب")
	}
	if !strings.Contains(s, "setInterval(") || !strings.Contains(s, "ثانية") {
		t.Fatal("العداد مش بيعرض الثواني — المستخدم مش هيشوف إن فيه شغل جاري")
	}
	// الناتج لازم يتكتب في الصندوق الثابت، مش في سطر البند اللي بيتشال.
	if !strings.Contains(s, "clStatus(line, 'ok')") {
		t.Fatal("ناتج التنفيذ مش مكتوب في الصندوق الثابت")
	}
	html, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `id="clstat"`) {
		t.Fatal("الصندوق الثابت مش موجود في صفحة قسم التنظيف")
	}
}
