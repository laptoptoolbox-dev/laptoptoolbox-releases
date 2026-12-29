//go:build windows

package main

// 1.4.92: إثبات الإصلاح الذاتي على ويندوز حقيقي (windows-latest).
//
// ما يُقاس فعلًا هنا وبلا أي محاكاة:
//   - قراءة نسخة الـServicing Stack من الجهاز نفسه.
//   - بناء عبارة المنتج من اسم المنتج المقروء من الريجستري.
//   - البحث في كتالوج مايكروسوفت، واختيار حزمة SSU حقيقية، والحصول على رابط
//     تنزيلها وبصمة الكتالوج منها.
//   - تنزيل الملف من نطاق windowsupdate.com الرسمي.
//   - فحصه: الحجم، بصمة الكتالوج (SHA-1)، بصمة SHA-256، شكل MSU، وتوقيع
//     مايكروسوفت على الملف الذي سيُثبَّت.
//   - محاولة تثبيت حقيقية بـdism، والكود الذي يرجعه يُسجَّل كما هو.
//
// ما لا يمكن إنتاجه على الرنر: الكود 50 الحقيقي. سبب ذلك أن نسخة الـSSU على
// الرنر حديثة، وإرجاعها لنسخة أقدم إجراء تخريبي على النظام. لذلك يُثبت تسلسل
// المعالجة بكود 50 مُدخل (مُعلَن في السجل بـSIMULATED-50) مع بقاء التنزيل
// والفحص والتثبيت حقيقيين.

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestWindowsInstallReadersSSUFixCatalog(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("يُشغَّل فقط مع LTB_WIN_READERS=1")
	}
	v, ok := ssuCurrent()
	if !ok {
		t.Fatal("تعذّرت قراءة نسخة الـSSU من ويندوز")
	}
	build, rev, parsed := parseSSU(v)
	if !parsed || build == 0 {
		t.Fatalf("نسخة الـSSU غير مفهومة: %q", v)
	}
	t.Logf("REAL-WINDOWS ssu installed=%s build=%d revision=%d", v, build, rev)

	phrase, okP := ssuPhraseWindows(build)
	if !okP || phrase == "" {
		t.Fatalf("لا توجد عبارة منتج لعائلة البناء %d", build)
	}
	t.Logf("REAL-WINDOWS ssu phrase=%q", phrase)

	art, err := ssuResolveWindows(build, phrase)
	if err != nil {
		t.Fatalf("تعذّر إيجاد حزمة SSU في كتالوج مايكروسوفت: %v", err)
	}
	t.Logf("REAL-WINDOWS ssu catalog kb=%s size=%d title=%q", art.KB, art.CatalogSize, art.Title)
	t.Logf("REAL-WINDOWS ssu url=%s", art.URL)
	if !strings.HasPrefix(art.URL, "https://catalog.s.download.windowsupdate.com/") {
		t.Fatalf("الرابط ليس من نطاق الكتالوج الرسمي: %s", art.URL)
	}
	if art.CatalogSHA1 == "" {
		t.Fatal("الكتالوج لم يعطِ بصمة للملف، ولا يجوز التثبيت بلا بصمة")
	}

	path, err := ssuDownloadArtifact(art, t.TempDir())
	if err != nil {
		t.Fatalf("فشل التنزيل: %v", err)
	}
	ver, err := ssuVerifyFile(path, art, ssuSigCheck, msuSHA256)
	if err != nil {
		t.Fatalf("فشل الفحص: %v", err)
	}
	t.Logf("REAL-WINDOWS ssu verify size=%d sizeOk=%v sha1Ok=%v sha256=%s sigOk=%v subject=%q",
		ver.Size, ver.SizeOK, ver.SHA1OK, ver.SHA256, ver.SigOK, ver.SigSubject)
	if !ver.SizeOK {
		t.Fatalf("حجم الملف لا يطابق الكتالوج: %d مقابل %d", ver.Size, art.CatalogSize)
	}
	if !ver.SHA1OK {
		t.Fatal("بصمة الملف لا تطابق بصمة الكتالوج")
	}
	if !ver.SigOK {
		t.Fatalf("توقيع الملف ليس توقيع مايكروسوفت صالحًا: %q", ver.SigSubject)
	}
	if !ver.LooksMSU {
		t.Fatal("الملف ليس بملف MSU")
	}
	if len(ver.SHA256) != 64 {
		t.Fatalf("بصمة SHA-256 غير صالحة: %q", ver.SHA256)
	}

	// تثبيت حقيقي: النتيجة تُسجَّل كما هي، ولا ادعاء نجاح.
	code, out := runDism(dismInstallArgs(path)...)
	t.Logf("REAL-WINDOWS ssu install code=%d arabic=%q out=%q", code, ssuCodeArabic(code), lastN(strings.TrimSpace(out), 500))
	if okc, _ := ssuInstallCodeOK(code); !okc && !ssuNotApplicable(code) {
		// فشل حقيقي: لازم يكون له تفسير عربي مكتوب، مش كود خام.
		if strings.HasPrefix(ssuCodeArabic(code), "كود ") {
			t.Fatalf("فشل تثبيت من غير تفسير عربي معروف: %d", code)
		}
	}
}

func TestWindowsInstallReadersSSUFixChain(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("يُشغَّل فقط مع LTB_WIN_READERS=1")
	}
	seams := ssuFixSeamsWindows()
	first := true
	seams.RunOp = func() (int, string) {
		if first {
			first = false
			return 50, "SIMULATED-50: الكود مُدخل للاختبار، والتنزيل والفحص والتثبيت حقيقيون"
		}
		return 0, "إعادة المحاولة بعد التثبيت"
	}
	r := ssuSelfHeal(seams, lcuDefaultKB)
	for _, s := range r.Steps {
		t.Logf("REAL-WINDOWS ssu-fix step: %s", s)
	}
	t.Logf("REAL-WINDOWS ssu-fix verdict=%s installCode=%d retryCode=%d moved=%v before=%q after=%q sha256=%s",
		r.Verdict, r.InstallCode, r.RetryCode, r.Moved, r.InstalledBefore, r.InstalledAfter, r.SHA256)
	if r.Verdict != "fixed" {
		t.Fatalf("المسار الكامل لم ينجح: %s — %s", r.Verdict, r.Why)
	}
	if r.SHA256 == "" || !r.SigOK {
		t.Fatalf("المسار قال تم من غير فحص كامل: sha256=%q sig=%v", r.SHA256, r.SigOK)
	}
	if len(r.Steps) < 6 {
		t.Fatalf("الخطوات ناقصة: %v", r.Steps)
	}
}

func TestWindowsInstallReadersSSUFixPlan(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("يُشغَّل فقط مع LTB_WIN_READERS=1")
	}
	mux := http.NewServeMux()
	registerSSUFix(mux)
	code, body := guardedGet(t, mux, "/api/ssu/fix/plan")
	if code != 200 {
		t.Fatalf("خطة الإصلاح ردت %d", code)
	}
	if !strings.Contains(string(body), "installed") {
		t.Fatalf("الخطة لا تذكر النسخة المثبتة: %s", string(body))
	}
	t.Logf("REAL-WINDOWS ssu-fix plan %s", string(body))
}
