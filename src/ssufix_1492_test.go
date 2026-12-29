package main

// 1.4.92: اختبارات الإصلاح الذاتي لفشل dism كود 50.
// كل نداء خارجي مستبدل هنا، فالمسار كامل يُختبر بلا ويندوز وبلا شبكة:
// لا شيء يُنزَّل ولا يُثبَّت إلا بعد فحص ناجح، ولا «تم» إلا بعد نجاح المحاولة.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSSU: بنية تُعيد كل النداءات، وتسجّل ما نودي عليه.
type fakeSSU struct {
	codes      []int
	opCalls    int
	installed  []string // القراءات المتتالية للنسخة
	readIdx    int
	resolveErr error
	dlErr      error
	verify     ssuVerified
	verifyErr  error
	installC   int
	removeC    int
	pkg        string
	removed    []string
	pkgSame    bool     // اسم الحزمة قبل وبعد التثبيت واحد
	installed_ []string // مسارات نُودي عليها بالتثبيت
	pkgCalls   int
}

func (f *fakeSSU) seams() ssuFixSeams {
	return ssuFixSeams{
		ReadSSU: func() (string, bool) {
			if f.readIdx < len(f.installed) {
				v := f.installed[f.readIdx]
				f.readIdx++
				return v, true
			}
			return "", false
		},
		RunOp: func() (int, string) {
			i := f.opCalls
			f.opCalls++
			if i < len(f.codes) {
				return f.codes[i], "نص الأداة"
			}
			return f.codes[len(f.codes)-1], ""
		},
		Resolve: func(build int, phrase string) (ssuArtifact, error) {
			if f.resolveErr != nil {
				return ssuArtifact{}, f.resolveErr
			}
			return ssuArtifact{KB: "5068780", Title: "2026-12 Servicing Stack Update for " + phrase + " for x64-based Systems (KB5068780)",
				URL: "https://catalog.s.download.windowsupdate.com/x/windows10.0-kb5068780-x64.msu",
				FileName: "windows10.0-kb5068780-x64.msu", CatalogSHA1: "abc", CatalogSize: 100}, nil
		},
		Download: func(a ssuArtifact, dir string) (string, error) {
			if f.dlErr != nil {
				return "", f.dlErr
			}
			return filepath.Join(dir, "ssu.msu"), nil
		},
		Verify: func(path string, a ssuArtifact) (ssuVerified, error) {
			if f.verifyErr != nil {
				return ssuVerified{}, f.verifyErr
			}
			return f.verify, nil
		},
		Install: func(path string) (int, string) {
			f.installed_ = append(f.installed_, path)
			return f.installC, "نص التثبيت"
		},
		Remove: func(pkg string) (int, string) {
			f.removed = append(f.removed, pkg)
			return f.removeC, "نص الإزالة"
		},
		SSUPkg: func() string {
			f.pkgCalls++
			if f.pkgSame {
				return "Package_for_ServicingStack_6088~amd64~~19041.6088.1.1"
			}
			if f.pkgCalls == 1 {
				return "Package_for_ServicingStack_6088~amd64~~19041.6088.1.1"
			}
			return f.pkg
		},
	}
}

func goodVerify() ssuVerified {
	return ssuVerified{Path: "x", Size: 100, SHA256: "deadbeef", SHA1OK: true, SizeOK: true,
		LooksMSU: true, SigOK: true, SigSubject: "CN=Microsoft Windows, O=Microsoft Corporation"}
}

func TestSSUFixHappyPath(t *testing.T) {
	f := &fakeSSU{codes: []int{50, 0}, installed: []string{"10.0.19045.6000", "10.0.19045.6200"},
		verify: goodVerify(), installC: 0, pkg: "Package_for_ServicingStack_6200~31bf3856ad364e35~amd64~~19041.6200.1.1"}
	r := ssuSelfHeal(f.seams(), lcuDefaultKB)
	if r.Verdict != "fixed" {
		t.Fatalf("المسار السعيد لازم ينتهي fixed، طلع %q (%s)", r.Verdict, r.Why)
	}
	if r.FirstCode != 50 || r.RetryCode != 0 || !r.RetryOK {
		t.Fatalf("الأكواد غلط: first=%d retry=%d ok=%v", r.FirstCode, r.RetryCode, r.RetryOK)
	}
	if !r.Moved || r.InstalledAfter != "10.0.19045.6200" {
		t.Fatalf("تغيّر النسخة مش مسجّل: moved=%v after=%q", r.Moved, r.InstalledAfter)
	}
	if len(f.removed) != 0 {
		t.Fatalf("نجحت إعادة المحاولة وفيه رجوع: %v", f.removed)
	}
	if len(f.installed_) != 1 {
		t.Fatalf("التثبيت اتنادى %d مرة", len(f.installed_))
	}
	if !strings.Contains(r.Why, "نجحت المحاولة") {
		t.Fatalf("السبب لازم يقول إن المحاولة نجحت: %q", r.Why)
	}
}

func TestSSUFixNoCode50TouchesNothing(t *testing.T) {
	f := &fakeSSU{codes: []int{0}}
	r := ssuSelfHeal(f.seams(), lcuDefaultKB)
	if r.Verdict != "not-needed" {
		t.Fatalf("محاولة ناجحة = not-needed، طلع %q", r.Verdict)
	}
	if len(f.installed_) != 0 {
		t.Fatal("فيه تثبيت حصل من غير فشل 50")
	}
	// كود فشل آخر غير 50: برضه مفيش تنزيل.
	f2 := &fakeSSU{codes: []int{87}}
	r2 := ssuSelfHeal(f2.seams(), lcuDefaultKB)
	if r2.Verdict != "not-needed" || len(f2.installed_) != 0 {
		t.Fatalf("كود 87 مايتعاملش كـSSU: %q", r2.Verdict)
	}
	if !strings.Contains(r2.Why, "لا علاقة له بالـSSU") {
		t.Fatalf("السبب لازم ينفي علاقة الكود بالـSSU: %q", r2.Why)
	}
}

func TestSSUFixBadHashStopsBeforeInstall(t *testing.T) {
	v := goodVerify()
	v.SHA1OK = false
	f := &fakeSSU{codes: []int{50}, installed: []string{"10.0.19045.6000"}, verify: v, installC: 0}
	r := ssuSelfHeal(f.seams(), lcuDefaultKB)
	if r.Verdict != "blocked" {
		t.Fatalf("بصمة مختلفة لازم توقف، طلع %q", r.Verdict)
	}
	if len(f.installed_) != 0 {
		t.Fatal("اتثبت ملف بصمته مش مطابقة")
	}
	if !strings.Contains(r.Why, "بصمة") {
		t.Fatalf("السبب لازم يذكر البصمة: %q", r.Why)
	}
}

func TestSSUFixBadSignatureStopsBeforeInstall(t *testing.T) {
	v := goodVerify()
	v.SigOK = false
	f := &fakeSSU{codes: []int{50}, installed: []string{"10.0.19045.6000"}, verify: v}
	r := ssuSelfHeal(f.seams(), lcuDefaultKB)
	if r.Verdict != "blocked" || len(f.installed_) != 0 {
		t.Fatalf("توقيع غير صالح لازم يوقف قبل التثبيت: %q installs=%d", r.Verdict, len(f.installed_))
	}
	if !strings.Contains(r.Why, "توقيع") {
		t.Fatalf("السبب لازم يذكر التوقيع: %q", r.Why)
	}
}

func TestSSUFixCatalogMissingBlocks(t *testing.T) {
	f := &fakeSSU{codes: []int{50}, installed: []string{"10.0.19045.6000"}, resolveErr: errors.New("لا يوجد صف SSU مطابق في الكتالوج")}
	r := ssuSelfHeal(f.seams(), lcuDefaultKB)
	if r.Verdict != "blocked" || !strings.Contains(r.Why, "لا يوجد صف") {
		t.Fatalf("غياب الحزمة لازم يوقف بسببها: %q / %q", r.Verdict, r.Why)
	}
	if len(f.installed_) != 0 {
		t.Fatal("فيه تثبيت من غير حزمة")
	}
}

func TestSSUFixRetryFailsRollsBack(t *testing.T) {
	f := &fakeSSU{codes: []int{50, 50}, installed: []string{"10.0.19045.6000", "10.0.19045.6200"},
		verify: goodVerify(), installC: 0, removeC: 0, pkg: "Package_for_ServicingStack_6200~amd64~~19041.6200.1.1"}
	r := ssuSelfHeal(f.seams(), lcuDefaultKB)
	if r.Verdict != "rolled-back" || !r.RolledBack {
		t.Fatalf("فشل بعد التثبيت لازم يرجّع: %q rolled=%v", r.Verdict, r.RolledBack)
	}
	if len(f.removed) != 1 || f.removed[0] != f.pkg {
		t.Fatalf("الرجوع اتنادى على %v", f.removed)
	}
	if !strings.Contains(r.Why, "رجع") {
		t.Fatalf("السبب لازم يقول إن البرنامج رجع: %q", r.Why)
	}
}

func TestSSUFixRollbackFailureIsReported(t *testing.T) {
	f := &fakeSSU{codes: []int{50, 50}, installed: []string{"10.0.19045.6000", "10.0.19045.6200"},
		verify: goodVerify(), installC: 0, removeC: 5, pkg: "Package_for_ServicingStack_6200~amd64~~19041.6200.1.1"}
	r := ssuSelfHeal(f.seams(), lcuDefaultKB)
	if r.Verdict != "failed" || r.RolledBack {
		t.Fatalf("فشل الرجوع مايتقالش عنه رجع: %q rolled=%v", r.Verdict, r.RolledBack)
	}
	if !strings.Contains(r.Why, "فشل الرجوع") {
		t.Fatalf("السبب لازم يذكر فشل الرجوع: %q", r.Why)
	}
}

func TestSSUFixInstallFailsNoRollback(t *testing.T) {
	f := &fakeSSU{codes: []int{50}, installed: []string{"10.0.19045.6000"},
		verify: goodVerify(), installC: 87, pkg: "p"}
	r := ssuSelfHeal(f.seams(), lcuDefaultKB)
	if r.Verdict != "failed" {
		t.Fatalf("فشل التثبيت = failed، طلع %q", r.Verdict)
	}
	if len(f.removed) != 0 {
		t.Fatal("فيه رجوع من غير تثبيت ناجح")
	}
	if !strings.Contains(r.Why, "فشل تثبيت") {
		t.Fatalf("السبب لازم يذكر فشل التثبيت: %q", r.Why)
	}
}

func TestSSUFixNotApplicableIsNotFailure(t *testing.T) {
	// 0x800F081E: الحزمة غير منطبقة (الـSSU المثبت أحدث). مش فشل، ومفيش رجوع.
	f := &fakeSSU{codes: []int{50, 0}, installed: []string{"10.0.19045.7000", "10.0.19045.7000"},
		verify: goodVerify(), installC: 2148468766, pkg: "p"}
	r := ssuSelfHeal(f.seams(), "9999999")
	if r.Verdict != "fixed" {
		t.Fatalf("حزمة غير منطبقة ثم نجاح = fixed، طلع %q (%s)", r.Verdict, r.Why)
	}
	if len(f.removed) != 0 {
		t.Fatal("فيه رجوع والحالة مش فشل")
	}
}

func TestSSUFixRebootInstallNeverRollsBack(t *testing.T) {
	// 3010: تم ويحتاج ريستارت. لا إعادة محاولة ولا إزالة — الحزمة تبقى.
	f := &fakeSSU{codes: []int{50, 50}, installed: []string{"10.0.19045.6000", "10.0.19045.6200"},
		verify: goodVerify(), installC: 3010, removeC: 0,
		pkg: "Package_for_ServicingStack_6200~amd64~~19041.6200.1.1"}
	r := ssuSelfHeal(f.seams(), "9999999")
	if r.Verdict != "needs-reboot" {
		t.Fatalf("3010 لازم ينتهي needs-reboot، طلع %q (%s)", r.Verdict, r.Why)
	}
	if !r.NeedsReboot {
		t.Fatal("لازم يقول إنه محتاج ريستارت")
	}
	if len(f.removed) != 0 {
		t.Fatalf("إزالة SSU بعد تثبيت ناجح: %v", f.removed)
	}
	if f.opCalls != 1 {
		t.Fatalf("أعاد المحاولة قبل الريستارت (%d محاولات)", f.opCalls)
	}
	if !strings.Contains(r.Why, "إعادة تشغيل") {
		t.Fatalf("السبب لازم يذكر الريستارت: %q", r.Why)
	}
}

func TestSSUFixRollbackOnlyForThePackageItInstalled(t *testing.T) {
	// اسم الحزمة ما اتغيّرش بعد التثبيت: مفيش دليل إن البرنامج ثبّت حزمة جديدة،
	// فمفيش إزالة.
	f := &fakeSSU{codes: []int{50, 50}, installed: []string{"10.0.19045.6000", "10.0.19045.6200"},
		verify: goodVerify(), installC: 0, removeC: 0,
		pkg: "Package_for_ServicingStack_6088~amd64~~19041.6088.1.1"}
	f.pkgSame = true
	r := ssuSelfHeal(f.seams(), "9999999")
	if len(f.removed) != 0 {
		t.Fatalf("إزالة حزمة ما ثبّتهاش: %v", f.removed)
	}
	if r.Verdict != "failed" {
		t.Fatalf("لازم failed من غير رجوع، طلع %q", r.Verdict)
	}
	if !strings.Contains(r.Why, "لم يُرجَع") {
		t.Fatalf("السبب لازم ينفي الرجوع: %q", r.Why)
	}
}

func TestSSUFixStopsWhenInstalledSSUIsAlreadyEnough(t *testing.T) {
	// النسخة المثبتة كافية للحزمة: الكود 50 سببه شيء آخر، ولا يجوز تثبيت
	// تحديث نظام لا حاجة له.
	f := &fakeSSU{codes: []int{50}, installed: []string{"10.0.19045.7000"}, verify: goodVerify()}
	r := ssuSelfHeal(f.seams(), lcuDefaultKB)
	if r.Verdict != "blocked" {
		t.Fatalf("لازم يتوقف، طلع %q", r.Verdict)
	}
	if len(f.installed_) != 0 {
		t.Fatal("ثبّت تحديثًا لا حاجة له")
	}
	if !strings.Contains(r.Why, "كافية") || !strings.Contains(r.Why, "شيء آخر") {
		t.Fatalf("السبب لازم ينفي علاقة الـSSU بالكود 50: %q", r.Why)
	}
}

func TestSSURequirementLineNamesBothVersions(t *testing.T) {
	line := ssuRequirementLine(lcuDefaultKB, "10.0.19045.6000", "19044.6088")
	for _, want := range []string{lcuDefaultKB, "10.0.19045.6000", "19044.6088", "50"} {
		if !strings.Contains(line, want) {
			t.Fatalf("السطر لازم يذكر %q: %q", want, line)
		}
	}
	if !strings.Contains(ssuRequirementLine(lcuDefaultKB, "", "19044.6088"), "غير مقروءة") {
		t.Fatal("نسخة مش مقروءة لازم تتقال، مش تتساب فاضية")
	}
}

func TestParseSSUCatalogRowsAndPick(t *testing.T) {
	page := `<tr><td>2026-12 Servicing Stack Update for Windows 11 Version 24H2 for x64-based Systems (KB5071111)</td>` +
		`<td><input type="button" onclick="goToDetails(&quot;11111111-2222-3333-4444-555555555555&quot;);"/></td><td>12345678</td></tr>` +
		`<tr><td>2026-11 Servicing Stack Update for Windows 11 Version 24H2 for x64-based Systems (KB5069999)</td>` +
		`<td><input type="button" onclick="goToDetails(&quot;66666666-7777-8888-9999-000000000000&quot;);"/></td><td>23456789</td></tr>` +
		`<tr><td>2026-12 Servicing Stack Update for Windows 11 Version 24H2 for ARM64-based Systems (KB5072222)</td>` +
		`<td><input type="button" onclick="goToDetails(&quot;aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee&quot;);"/></td><td>999</td></tr>`
	rows := parseSSUCatalogRows(page)
	if len(rows) != 3 {
		t.Fatalf("لازم 3 صفوف، طلع %d", len(rows))
	}
	row, ok, why := pickSSURow(rows, "Windows 11 Version 24H2")
	if !ok {
		t.Fatalf("الاختيار فشل: %s", why)
	}
	if ssuKBFromTitle(row.Title) != "5071111" {
		t.Fatalf("المفروض يختار الأحدث (2026-12)، اختار %q", row.Title)
	}
	if !strings.Contains(row.Title, "x64") {
		t.Fatalf("اختار معمارية غلط: %q", row.Title)
	}
	if row.UpdateID != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("معرّف التحديث غلط: %q", row.UpdateID)
	}
	// نسخة ويندوز مختلفة: مفيش اختيار، وفيه سبب مكتوب.
	if _, ok, why := pickSSURow(rows, "Windows 10 Version 22H2"); ok || why == "" {
		t.Fatalf("اختيار لعائلة غلط: ok=%v why=%q", ok, why)
	}
}

func TestParseSSUDialogFields(t *testing.T) {
	page := `downloadInformation[0].files[0].url = 'https://catalog.s.download.windowsupdate.com/d/x/windows10.0-kb5068780-x64_abc.msu'
downloadInformation[0].files[0].digest = 'nA2+EWxYCt798jJSN/ciFo6Ga2E='
downloadInformation[0].files[0].fileName = 'windows10.0-kb5068780-x64_abc.msu'`
	u, d, n := parseSSUDialog(page)
	if !strings.Contains(u, "kb5068780") || d != "nA2+EWxYCt798jJSN/ciFo6Ga2E=" || !strings.HasSuffix(n, ".msu") {
		t.Fatalf("قراءة صفحة التنزيل غلط: %q %q %q", u, d, n)
	}
}

func TestSSUVerifyFileChecksHashSizeAndSignature(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.msu")
	if err := os.WriteFile(p, []byte("MSCF-محتويات"), 0o644); err != nil {
		t.Fatal(err)
	}
	want, err := sha1Base64(p)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	a := ssuArtifact{CatalogSHA1: want, CatalogSize: st.Size()}
	sig := func(string) (bool, string, error) { return true, "CN=Microsoft Windows", nil }
	hash := func(string) (string, error) { return "abc123", nil }
	v, err := ssuVerifyFile(p, a, sig, hash)
	if err != nil {
		t.Fatalf("فحص ملف سليم فشل: %v", err)
	}
	if !v.SHA1OK || !v.SigOK || !v.SizeOK || !v.LooksMSU || v.SHA256 != "abc123" {
		t.Fatalf("نتيجة الفحص ناقصة: %+v", v)
	}
	// بصمة مختلفة = رفض.
	a2 := a
	a2.CatalogSHA1 = "AAAA"
	if v2, _ := ssuVerifyFile(p, a2, sig, hash); v2.SHA1OK {
		t.Fatal("بصمة مختلفة عدّت")
	}
	// حجم مختلف = رفض.
	a3 := a
	a3.CatalogSize = st.Size() + 1
	if v3, _ := ssuVerifyFile(p, a3, sig, hash); v3.SizeOK {
		t.Fatal("حجم مختلف عدّى")
	}
	// ملف مش MSCF = رفض بسبب.
	bad := filepath.Join(dir, "bad.msu")
	os.WriteFile(bad, []byte("PK\x03\x04"), 0o644)
	if _, err := ssuVerifyFile(bad, a, sig, hash); err == nil {
		t.Fatal("ملف مش MSU عدّى")
	}
}

func TestSSUCodeArabicExplains50(t *testing.T) {
	if !strings.Contains(ssuCodeArabic(50), "50") || !strings.Contains(ssuCodeArabic(50), "غير مدعومة") {
		t.Fatalf("كود 50 لازم يتشرح: %q", ssuCodeArabic(50))
	}
	if !strings.Contains(ssuCodeArabic(2148468766), "غير منطبقة") {
		t.Fatalf("0x800F081E لازم يتشرح: %q", ssuCodeArabic(2148468766))
	}
}

func TestSSUFixTextNeverClaimsWhenBlocked(t *testing.T) {
	r := ssuFixReport{Verdict: "blocked", Why: "السبب"}
	txt := ssuFixText(r)
	if strings.Contains(txt, "تم:") || !strings.Contains(txt, "لم يُثبَّت") {
		t.Fatalf("نص الحالة الموقوفة لازم ينفي التثبيت: %q", txt)
	}
}

func TestSSUFixRoutesRequireConfirmAndElevation(t *testing.T) {
	mux := http.NewServeMux()
	registerSSUFix(mux)
	// قراءة الخطة: مسموحة، وبتقول السبب والحاجة للإصلاح.
	code, body := guardedGet(t, mux, "/api/ssu/fix/plan")
	if code != 200 || !strings.Contains(string(body), "needsFix") {
		t.Fatalf("خطة الإصلاح لازم ترد 200 بحقل needsFix: %d %s", code, string(body))
	}
	// من غير confirm: 400، ومن غير أي تثبيت.
	r := httptest.NewRequest("POST", "/api/ssu/fix", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("من غير تأكيد لازم 400، رد %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "تأكيد") {
		t.Fatalf("الرفض لازم يشرح إنه محتاج تأكيد: %s", w.Body.String())
	}
}
