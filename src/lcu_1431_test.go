package main

// 1.4.31: اختبارات تثبيت تحديث ويندوز بعد فشل كود 87، وبعد مراجعة البوابة.
// الفرضية الأصلية: dism رفض شكل الأمر لأنه كان بيتلزق بتنسيق يدوي جوه PowerShell.
// عيوب البوابة اللي الاختبارات دي بتقفلها:
//   (أ) اللي بيروح لـdism لازم يبقى هو الملف اللي اتفحص (بصمة، مش حجم بس).
//   (ب) النسخة الوسيطة بتتمسح بعد النجاح وبعد الفشل، وفيه فحص مساحة قبل التنزيل.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDism: رامي dism مزيّف بيسجّل كل نداء ويرجّع ردود متتالية.
type fakeDism struct {
	calls  [][]string
	codes  []int
	outs   []string
	nextIn int
}

func (f *fakeDism) run(args ...string) (int, string) {
	f.calls = append(f.calls, args)
	i := f.nextIn
	f.nextIn++
	if i >= len(f.codes) {
		return 0, ""
	}
	out := ""
	if i < len(f.outs) {
		out = f.outs[i]
	}
	return f.codes[i], out
}

// fakeHash: بصمة من جدول، عشان الاختبار مايقراش ملفات كبيرة.
func fakeHash(m map[string]string) hashFunc {
	return func(p string) (string, error) { return m[filepath.Base(p)], nil }
}

// recorder: بيسجّل التنظيف.
type recorder struct{ paths []string }

func (r *recorder) clean(p string) { r.paths = append(r.paths, p) }

const testSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// ١) الفحص بيسبق التثبيت: فشل الفحص = مفيش تثبيت خالص، والتنظيف بيحصل.
func TestLCUInstallProbesBeforeInstalling(t *testing.T) {
	f := &fakeDism{codes: []int{87, 0}, outs: []string{"Error: 87", "should not run"}}
	rec := &recorder{}
	installed, reboot, why, out, pcode, icode := lcuInstallFlow("/x/a.msu", "", fakeHash(nil), f.run, rec.clean)
	if installed || reboot {
		t.Fatal("اتثبّت والفحص فشل")
	}
	if pcode != 87 || icode != -1 {
		t.Fatalf("أكواد غلط: probe=%d install=%d", pcode, icode)
	}
	if len(f.calls) != 1 {
		t.Fatalf("لازم نداء واحد بس (الفحص)، حصل %d", len(f.calls))
	}
	if !strings.Contains(why, "قبل أي تثبيت") {
		t.Fatalf("السبب مش بيقول إننا وقفنا قبل التثبيت: %q", why)
	}
	if !strings.Contains(out, "Error: 87") {
		t.Fatalf("نص dism مش محفوظ: %q", out)
	}
	if len(rec.paths) != 1 {
		t.Fatalf("التنظيف ماحصلش بعد فشل الفحص: %v", rec.paths)
	}
}

// ٢) البارامترات منفصلة، مفيش تنصيص يدوي، والمسار من غير مسافات.
func TestLCUInstallArgsAreSeparateAndUnquoted(t *testing.T) {
	pkg := msuSafePath("C:\\ProgramData", "windows10.0-kb5143583-x64.msu")
	args := dismInstallArgs(pkg)
	if len(args) != 5 {
		t.Fatalf("عدد البارامترات %d، لازم 5", len(args))
	}
	for _, a := range args {
		if strings.Contains(a, `"`) {
			t.Fatalf("فيه تنصيص يدوي في بارامتر: %q", a)
		}
		if strings.Contains(a, " ") {
			t.Fatalf("فيه مسافة في بارامتر: %q", a)
		}
	}
	if !strings.HasPrefix(args[2], "/packagepath:") {
		t.Fatalf("بارامتر المسار غلط: %q", args[2])
	}
	if args[3] != "/quiet" || args[4] != "/norestart" {
		t.Fatalf("بارامترات التثبيت غلط: %v", args[3:])
	}
}

// ٣) مسار التثبيت الآمن: ProgramData، ومن غير مسافات.
func TestMSUSafePathHasNoSpaces(t *testing.T) {
	p := msuSafePath("C:\\ProgramData", "kb.msu")
	if strings.Contains(p, " ") {
		t.Fatalf("المسار فيه مسافة: %q", p)
	}
	if !strings.Contains(p, "LaptopToolbox") || !strings.Contains(p, "updates") {
		t.Fatalf("المسار مش تحت مجلد التثبيت: %q", p)
	}
	if strings.Contains(p, "Temp") {
		t.Fatalf("المسار لسه في Temp: %q", p)
	}
}

// ٤) عيب البوابة (أ): ملف بنفس الاسم ونفس الحجم في المسار الآمن مرفوض لو بصمته مختلفة.
func TestMSUCopyRejectsSameSizeDifferentContent(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.msu")
	dst := filepath.Join(dir, "updates", "kb.msu")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	// المصدر الصح، والملف الموجود في المسار بنفس الحجم لكن محتواه مختلف.
	if err := os.WriteFile(src, []byte("AAAA"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("BBBB"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := fakeHash(map[string]string{"src.msu": testSHA, "kb.msu": "bbbb", "kb.msu.part": testSHA})
	got, err := msuCopyTo(src, dst, testSHA, h)
	if err != nil {
		t.Fatalf("النسخ فشل: %v", err)
	}
	b, _ := os.ReadFile(got)
	if string(b) != "AAAA" {
		t.Fatalf("اللي في المسار الآمن لسه المحتوى القديم: %q", string(b))
	}
}

// ٥) لو المصدر نفسه مش مطابق للبصمة المتفق عليها، مفيش نسخ ومفيش تثبيت.
func TestMSUCopyRefusesWhenSourceDoesNotMatch(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.msu")
	dst := filepath.Join(dir, "updates", "kb.msu")
	if err := os.WriteFile(src, []byte("AAAA"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := fakeHash(map[string]string{"src.msu": "cccc", "kb.msu.part": "cccc"})
	if _, err := msuCopyTo(src, dst, testSHA, h); err == nil {
		t.Fatal("قبل ملف مش مطابق للبصمة")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Fatal("كتب ملف في المسار الآمن رغم إن البصمة غلط")
	}
}

// ٦) عيب البوابة (أ) في مسار التثبيت: بصمة مختلفة = مفيش نداء تثبيت، والتنظيف بيحصل.
func TestLCUInstallStopsWhenHashDiffers(t *testing.T) {
	f := &fakeDism{codes: []int{0, 0}, outs: []string{"probe ok", "install should not run"}}
	rec := &recorder{}
	h := fakeHash(map[string]string{"a.msu": "dddd"})
	installed, _, why, _, pcode, icode := lcuInstallFlow("/x/a.msu", testSHA, h, f.run, rec.clean)
	if installed {
		t.Fatal("اتثبّت وملف البصمة مختلفة")
	}
	if len(f.calls) != 1 {
		t.Fatalf("حصل تثبيت رغم اختلاف البصمة: %d نداءات", len(f.calls))
	}
	if pcode != 0 || icode != -1 {
		t.Fatalf("أكواد غلط: probe=%d install=%d", pcode, icode)
	}
	if !strings.Contains(why, "البصمة مختلفة") {
		t.Fatalf("السبب مش بيقول إن البصمة مختلفة: %q", why)
	}
	if len(rec.paths) != 1 {
		t.Fatalf("التنظيف ماحصلش: %v", rec.paths)
	}
}

// ٧) عيب البوابة (ب): التنظيف بيحصل بعد النجاح كمان، مش بعد الفشل بس.
func TestLCUInstallCleansUpAfterSuccess(t *testing.T) {
	f := &fakeDism{codes: []int{0, 0}}
	rec := &recorder{}
	h := fakeHash(map[string]string{"a.msu": testSHA})
	installed, reboot, why, _, _, icode := lcuInstallFlow("/x/a.msu", testSHA, h, f.run, rec.clean)
	if !installed || reboot || why != "" || icode != 0 {
		t.Fatalf("النجاح مش مظبوط: installed=%v reboot=%v why=%q code=%d", installed, reboot, why, icode)
	}
	if len(rec.paths) != 1 {
		t.Fatalf("التنظيف ماحصلش بعد النجاح: %v", rec.paths)
	}
}

// ٨) فشل التثبيت بيحفظ نص dism كامل، والتنظيف بيحصل.
func TestLCUInstallFailureKeepsDismText(t *testing.T) {
	f := &fakeDism{codes: []int{0, 87}, outs: []string{"probe ok", "Error: 87 the parameter is incorrect"}}
	rec := &recorder{}
	h := fakeHash(map[string]string{"a.msu": testSHA})
	installed, _, why, out, pcode, icode := lcuInstallFlow("/x/a.msu", testSHA, h, f.run, rec.clean)
	if installed {
		t.Fatal("اتثبّت والكود 87")
	}
	if pcode != 0 || icode != 87 {
		t.Fatalf("أكواد غلط: probe=%d install=%d", pcode, icode)
	}
	if !strings.Contains(why, "87") {
		t.Fatalf("السبب مش فيه الكود: %q", why)
	}
	if !strings.Contains(out, "the parameter is incorrect") || !strings.Contains(out, "probe ok") {
		t.Fatalf("نص dism مش محفوظ: %q", out)
	}
	if len(rec.paths) != 1 {
		t.Fatalf("التنظيف ماحصلش بعد الفشل: %v", rec.paths)
	}
}

// ٩) 3010 = اتمم ومحتاج إعادة تشغيل، مش فشل.
func TestLCUInstallRebootCodeIsSuccess(t *testing.T) {
	f := &fakeDism{codes: []int{0, 3010}}
	rec := &recorder{}
	h := fakeHash(map[string]string{"a.msu": testSHA})
	installed, reboot, why, _, _, icode := lcuInstallFlow("/x/a.msu", testSHA, h, f.run, rec.clean)
	if !installed || !reboot {
		t.Fatalf("3010 لازم يبقى نجاح مع ريستارت: installed=%v reboot=%v", installed, reboot)
	}
	if why != "" {
		t.Fatalf("3010 مش فشل: %q", why)
	}
	if icode != 3010 {
		t.Fatalf("كود التثبيت غلط: %d", icode)
	}
}

// ١٠) حارس المصدر: ممنوع الرجوع لـPowerShell أو للتنصيص اليدوي، ولازم التوقيع
// يتفحص على النسخة اللي هتتثبّت، ولازم فحص المساحة يبقى موجود.
func TestLCUInstallSourceHasNoManualQuoting(t *testing.T) {
	b, err := os.ReadFile("lcu_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if strings.Contains(src, "Start-Process") {
		t.Fatal("التثبيت رجع لـPowerShell Start-Process")
	}
	if strings.Contains(src, `+ '"' +`) || strings.Contains(src, `'"'`) {
		t.Fatal("فيه تنصيص يدوي حوالين المسار")
	}
	if !strings.Contains(src, "lcuInstallFlow(safe, wantSHA, msuSHA256, runDism") {
		t.Fatal("installMSU مش بينادي lcuInstallFlow بالبصمة والمسار الآمن")
	}
	if !strings.Contains(src, "verifyMSUSignature(safe)") {
		t.Fatal("التوقيع مش بيتفحص على النسخة اللي هتتثبّت")
	}
	l, err := os.ReadFile("lcu.go")
	if err != nil {
		t.Fatal(err)
	}
	// 1.4.32: نص الفحص اتغيّر لأنه بقى يحسب قمّة الاستهلاك مش حجم الملف.
	if !strings.Contains(string(l), "المساحة الفاضية مش كفاية لتحديث ويندوز") {
		t.Fatal("مفيش فحص مساحة قبل التنزيل")
	}
	if !strings.Contains(string(l), "lcuPeakNeed(size)") {
		t.Fatal("الفحص مش بيحسب قمّة الاستهلاك")
	}
}

// ١١) مؤشر انتظار واضح في المراحل اللي مالهاش نسبة.
func TestLCUProgressShowsElapsed(t *testing.T) {
	if got := lcuElapsedNote(map[string]any{"elapsed": 45}); !strings.Contains(got, "45") {
		t.Fatalf("مفيش وقت في السطر: %q", got)
	}
	if got := lcuElapsedNote(map[string]any{"elapsed": float64(12)}); !strings.Contains(got, "12") {
		t.Fatalf("مفيش وقت في السطر (float): %q", got)
	}
	if got := lcuElapsedNote(map[string]any{}); got != "" {
		t.Fatalf("وقت مش مقروء المفروض مايطلعش سطر: %q", got)
	}
}
