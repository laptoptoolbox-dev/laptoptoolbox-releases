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

	// ١) سؤال Windows Update نفسه: هل هناك SSU معلّق على هذا الجهاز؟
	kb, err := ssuPendingSSUKB()
	if err != nil {
		t.Fatalf("تعذّر سؤال Windows Update عن تحديث Servicing Stack: %v", err)
	}
	t.Logf("REAL-WINDOWS ssu pending-kb=%q", kb)
	if kb == "" {
		// جهاز محدّث: السلوك الصحيح أن يقول البرنامج «لا شيء يُنزَّل» ولا يثبّت
		// تحديث نظام لا حاجة له. أي تنزيل هنا عيب، لا إنجاز.
		if _, err := ssuResolveWindows(build, "x"); err == nil {
			t.Fatal("لا يوجد SSU معلّق ومع ذلك قال المسار إن هناك حزمة تُنزَّل")
		} else {
			t.Logf("REAL-WINDOWS ssu resolve-refused=%q", err.Error())
			if !strings.Contains(err.Error(), "لا يوجد تحديث Servicing Stack معلّق") {
				t.Fatalf("سبب الرفض غير واضح: %v", err)
			}
		}
		return
	}

	// ٢) حزمة حقيقية: كتالوج → تنزيل → فحص كامل.
	art, err := ssuResolveByKB(kb)
	if err != nil {
		t.Fatalf("تعذّر إيجاد حزمة SSU للرقم KB%s: %v", kb, err)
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
	if !ver.SizeOK || !ver.SHA1OK || !ver.SigOK || !ver.LooksMSU {
		t.Fatalf("الملف لم يجتز الفحص: size=%v sha1=%v sig=%v msu=%v", ver.SizeOK, ver.SHA1OK, ver.SigOK, ver.LooksMSU)
	}
	if len(ver.SHA256) != 64 {
		t.Fatalf("بصمة SHA-256 غير صالحة: %q", ver.SHA256)
	}
	code, out := runDism(dismInstallArgs(path)...)
	t.Logf("REAL-WINDOWS ssu install code=%d arabic=%q out=%q", code, ssuCodeArabic(code), lastN(strings.TrimSpace(out), 400))
	if okc, _ := ssuInstallCodeOK(code); !okc && !ssuNotApplicable(code) {
		if strings.HasPrefix(ssuCodeArabic(code), "كود ") {
			t.Fatalf("فشل تثبيت من غير تفسير عربي معروف: %d", code)
		}
	}
}

func TestWindowsInstallReadersSSUFixChain(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("يُشغَّل فقط مع LTB_WIN_READERS=1")
	}
	seams := ssuFixSeamsWindows("9999999")
	first := true
	seams.RunOp = func() (int, string) {
		if first {
			first = false
			return 50, "SIMULATED-50: الكود مُدخل للاختبار، والتنزيل والفحص والتثبيت حقيقيون"
		}
		return 0, "إعادة المحاولة بعد التثبيت"
	}
	r := ssuSelfHeal(seams, "9999999") // حزمة بلا حد أدنى موثّق: المسار يمشي على حقيقته
	for _, s := range r.Steps {
		t.Logf("REAL-WINDOWS ssu-fix step: %s", s)
	}
	t.Logf("REAL-WINDOWS ssu-fix verdict=%s installCode=%d retryCode=%d moved=%v before=%q after=%q sha256=%s",
		r.Verdict, r.InstallCode, r.RetryCode, r.Moved, r.InstalledBefore, r.InstalledAfter, r.SHA256)
	switch r.Verdict {
	case "fixed":
		if r.SHA256 == "" || !r.SigOK {
			t.Fatalf("المسار قال تم من غير فحص كامل: sha256=%q sig=%v", r.SHA256, r.SigOK)
		}
		if len(r.Steps) < 6 {
			t.Fatalf("الخطوات ناقصة: %v", r.Steps)
		}
	case "blocked":
		// جهاز محدّث: لا يوجد SSU معلّق، والسلوك الصحيح أن يتوقف بلا تنزيل ولا
		// تثبيت. أي «تم» هنا سيكون ادّعاءً كاذبًا.
		if !strings.Contains(r.Why, "لا يوجد تحديث Servicing Stack معلّق") {
			t.Fatalf("توقف بسبب غير متوقع: %s", r.Why)
		}
		if r.InstallCode != -1 || r.RetryCode != -1 {
			t.Fatalf("توقف ومع ذلك نادى التثبيت أو إعادة المحاولة: install=%d retry=%d", r.InstallCode, r.RetryCode)
		}
	default:
		t.Fatalf("حكم غير متوقع: %s ، %s", r.Verdict, r.Why)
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
