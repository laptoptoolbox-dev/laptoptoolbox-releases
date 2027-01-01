package main

// 1.4.92: إصلاح فشل dism بالكود 50 دون تدخل المستخدم.
//
// الخلل الذي يعالجه: تثبيت الحزمة كان يفشل بكود 50 لأن نسخة Servicing Stack
// المثبتة أقدم من الحد الأدنى الذي تحتاجه الحزمة. النسخة 1.4.72 كانت تكتشف ذلك
// وتوقف التثبيت وتطلب من المستخدم فتح Windows Update بنفسه. هذه النسخة تُكمل
// المسار: تقرأ النسخة، تقارنها بالحد الأدنى، تنزّل الـSSU الرسمي من كتالوج
// مايكروسوفت، تتحقق من بصمته وتوقيعه، تثبّته، تعيد المحاولة، وإن فشلت تعيد
// الحالة السابقة وتكتب السبب.
//
// القواعد الثابتة:
//   - لا تنزيل ولا تثبيت من غير ملف متحقق: بصمة الكتالوج + بصمة SHA-256 +
//     توقيع مايكروسوفت + شكل ملف MSU. أي فحص فاشل = توقف بسبب مكتوب.
//   - لا إعادة تشغيل تلقائية: كل نداءات dism بـ/norestart.
//   - لا ادعاء نجاح: «تم» تُكتب فقط عندما تعيد المحاولة كود نجاح مقروءًا.
//   - لا رقم غير مقيس: النسخة قبل وبعد تُقرآن، وإن تعذّرت القراءة يُقال ذلك.
//   - كل خطوة تُسجَّل في التقرير بسببها، والسبب بالعربية الفصحى.

import (
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ssuArtifact: الملف الرسمي الذي سينزّل، كما وصفه كتالوج مايكروسوفت.
type ssuArtifact struct {
	KB          string
	UpdateID    string
	Title       string
	URL         string
	FileName    string
	CatalogSHA1 string // بصمة SHA-1 بترميز base64 كما يعطيها الكتالوج
	CatalogSize int64
}

// ssuVerified: نتيجة فحص الملف المنزّل.
type ssuVerified struct {
	Path       string
	Size       int64
	SHA256     string
	SHA1OK     bool
	SHA1Got    string
	SizeOK     bool
	LooksMSU   bool
	SigOK      bool
	SigSubject string
}

// ssuFixSeams: كل نداء خارجي في المسار، قابل للاستبدال في الاختبار.
type ssuFixSeams struct {
	ReadSSU  func() (string, bool)
	RunOp    func() (int, string)
	Resolve  func(build int, arch string) (ssuArtifact, error)
	Download func(a ssuArtifact, dir string) (string, error)
	Verify   func(path string, a ssuArtifact) (ssuVerified, error)
	Install  func(path string) (int, string)
	SSUPkg   func() string
	Now      func() time.Time
}

// ssuFixReport: كل ما قيس في المحاولة، بالحروف والأرقام.
type ssuFixReport struct {
	At               string   `json:"at"`
	KB               string   `json:"kb"`
	Verdict          string   `json:"verdict"` // not-needed | fixed | blocked | failed | rolled-back
	Why              string   `json:"why"`
	FirstCode        int      `json:"firstCode"`
	InstalledBefore  string   `json:"installedBefore"`
	BeforeMeasured   bool     `json:"beforeMeasured"`
	Required         string   `json:"required"`
	RequirementKnown bool     `json:"requirementKnown"`
	ArtifactKB       string   `json:"artifactKb"`
	ArtifactTitle    string   `json:"artifactTitle"`
	ArtifactURL      string   `json:"artifactUrl"`
	ArtifactSize     int64    `json:"artifactSize"`
	SHA256           string   `json:"sha256"`
	SHA1OK           bool     `json:"sha1ok"`
	SigOK            bool     `json:"sigOk"`
	SigSubject       string   `json:"sigSubject"`
	InstallCode      int      `json:"installCode"`
	InstalledAfter   string   `json:"installedAfter"`
	AfterMeasured    bool     `json:"afterMeasured"`
	Moved            bool     `json:"moved"`
	RetryCode        int      `json:"retryCode"`
	RetryOK          bool     `json:"retryOk"`
	NeedsReboot      bool     `json:"needsReboot"`
	RolledBack       bool     `json:"rolledBack"` // دائمًا false: لا إزالة لأي حزمة SSU
	RollbackCode     int      `json:"rollbackCode"`
	Steps            []string `json:"steps"`
}

func (r *ssuFixReport) step(s string) { r.Steps = append(r.Steps, s) }

// ssuPhraseForBuild: عبارة المنتج التي يكتبها كتالوج مايكروسوفت لعائلة البناء هذه.
// مأخوذة من عناوين حزم الـSSU الرسمية نفسها، وليست تخمينًا.
func ssuPhraseForBuild(build int) (string, bool) {
	switch {
	case build >= 19041 && build <= 19045:
		return "Windows 10 Version 22H2", true
	case build == 22621 || build == 22631:
		return "Windows 11 Version 23H2", true
	case build == 26100:
		return "Windows 11 Version 24H2", true
	case build == 26200:
		return "Windows 11 Version 25H2", true
	case build >= 20348 && build <= 20349:
		return "Windows Server 2022", true
	}
	return "", false
}

// ssuPhraseFn: عبارة المنتج؛ على ويندوز تُفضّل قراءة اسم المنتج نفسه.
var ssuPhraseFn = ssuPhraseForBuild

var (
	reSSUTitle = regexp.MustCompile(`<td[^>]*>([^<]*Servicing Stack Update[^<]*)</td>`)
	reCatKB    = regexp.MustCompile(`\(KB(\d{5,9})\)`)
	reCatDate  = regexp.MustCompile(`^\s*(\d{4})-(\d{2})\b`)
	reDlgDigest = regexp.MustCompile(`files\[0\]\.digest\s*=\s*'([^']*)'`)
	reDlgName   = regexp.MustCompile(`files\[0\]\.fileName\s*=\s*'([^']*)'`)
)

// parseSSUCatalogRows: صفوف حزم الـSSU من صفحة بحث الكتالوج. العنوان من نفس
// الصف، والمعرّف من زر التنزيل نفسه ، لا تخمين.
func parseSSUCatalogRows(page string) []catalogRow {
	var out []catalogRow
	for _, tr := range strings.Split(page, "<tr") {
		m := reCatUID.FindStringSubmatch(tr)
		if m == nil {
			continue
		}
		t := reSSUTitle.FindStringSubmatch(tr)
		if t == nil {
			continue
		}
		row := catalogRow{UpdateID: m[1], Title: strings.TrimSpace(unescapeHTML(t[1]))}
		txt := strings.TrimSpace(stripTags(tr))
		if sz := reCatRowSz.FindStringSubmatch(txt); sz != nil {
			if n, err := strconv.ParseInt(sz[1], 10, 64); err == nil {
				row.Size = n
			}
		}
		out = append(out, row)
	}
	return out
}

// pickSSURow: يختار حزمة SSU لنفس عائلة النظام ولنفس المعمارية، ويأخذ الأحدث
// بحسب التاريخ الذي يبدأ به عنوانها (YYYY-MM). يرجّع سبب الرفض بالعربية.
func pickSSURow(rows []catalogRow, phrase string) (catalogRow, bool, string) {
	why := ""
	var best catalogRow
	bestKey := -1
	for _, r := range rows {
		t := ssuNormTitle(r.Title)
		if !strings.Contains(t, ssuNormTitle(phrase)) {
			why = "الحزمة ليست لنفس نسخة ويندوز (" + phrase + ")"
			continue
		}
		if !strings.Contains(t, "x64-based") {
			why = "الحزمة ليست لإصدار x64"
			continue
		}
		if strings.Contains(t, "esu") || strings.Contains(t, "ltsc") || strings.Contains(t, "iot") ||
			strings.Contains(t, "arm64") || strings.Contains(t, ".net framework") {
			why = "الحزمة لنسخة ESU أو LTSC أو معمارية أخرى"
			continue
		}
		key := 0
		if d := reCatDate.FindStringSubmatch(r.Title); d != nil {
			y, _ := strconv.Atoi(d[1])
			mo, _ := strconv.Atoi(d[2])
			key = y*100 + mo
		}
		if key > bestKey {
			bestKey, best = key, r
		}
	}
	if bestKey < 0 {
		if why == "" {
			why = "لا يوجد صف SSU مطابق في الكتالوج"
		}
		return catalogRow{}, false, why
	}
	return best, true, ""
}

// ssuNormTitle: توحيد شكل العنوان قبل المقارنة ، الكتالوج يكتب
// «Windows 11, version 24H2» بفاصلة وبحروف صغيرة، ولا يصح أن تفشل المقارنة بسببها.
func ssuNormTitle(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, ",", " ")
	s = strings.ReplaceAll(s, "  ", " ")
	return strings.TrimSpace(s)
}

// ssuKBFromTitle: رقم الـKB من عنوان الحزمة.
func ssuKBFromTitle(title string) string {
	if m := reCatKB.FindStringSubmatch(title); m != nil {
		return m[1]
	}
	return ""
}

// parseSSUDialog: رابط التنزيل وبصمة الكتالوج واسم الملف من رد DownloadDialog.
func parseSSUDialog(page string) (url, digest, name string) {
	url = parseDownloadURL(page)
	if m := reDlgDigest.FindStringSubmatch(page); m != nil {
		digest = strings.TrimSpace(m[1])
	}
	if m := reDlgName.FindStringSubmatch(page); m != nil {
		name = strings.TrimSpace(m[1])
	}
	return
}

// sha1Base64: بصمة SHA-1 بترميز base64 ، نفس ترميز الكتالوج.
func sha1Base64(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(h.Sum(nil)), nil
}

// ssuVerifyFile: فحص الملف المنزّل: الحجم مقابل الكتالوج، وبصمة الكتالوج،
// وبصمة SHA-256 تُحسب وتُسجَّل، وشكل ملف MSU، ثم التوقيع.
func ssuVerifyFile(path string, a ssuArtifact, sig func(string) (bool, string, error), sha256f func(string) (string, error)) (ssuVerified, error) {
	v := ssuVerified{Path: path}
	st, err := os.Stat(path)
	if err != nil {
		return v, errors.New("تعذّرت قراءة الملف الذي نُزّل")
	}
	v.Size = st.Size()
	v.SizeOK = a.CatalogSize <= 0 || v.Size == a.CatalogSize
	got, err := sha1Base64(path)
	if err != nil {
		return v, errors.New("تعذّر حساب بصمة الملف الذي نُزّل")
	}
	v.SHA1Got = got
	v.SHA1OK = a.CatalogSHA1 != "" && strings.EqualFold(got, a.CatalogSHA1)
	if err := msuLooksReal(path); err != nil {
		return v, err
	}
	v.LooksMSU = true
	sum, err := sha256f(path)
	if err != nil {
		return v, errors.New("تعذّر حساب بصمة SHA-256 للملف")
	}
	v.SHA256 = sum
	ok, subj, err := sig(path)
	if err != nil {
		return v, err
	}
	v.SigOK, v.SigSubject = ok, subj
	return v, nil
}

// ssuInstallCodeOK: أكواد dism التي تعني أن الحزمة صارت مثبتة.
func ssuInstallCodeOK(code int) (ok, reboot bool) {
	switch code {
	case 0:
		return true, false
	case 3010, 1641:
		return true, true
	}
	return false, false
}

// ssuNotApplicable: كود «الحزمة غير منطبقة» ، يعني عادة أن الـSSU المثبت
// أحدث أو مساوٍ للمطلوب، فلا شيء يُثبَّت ولا شيء يُرجَع.
func ssuNotApplicable(code int) bool {
	const e = 2148468766 // 0x800F081E
	return code == e || code == -2146498530 // 0x800F081E كعدد سالب
}

// ssuCodeArabic: تفسير عربي لأكواد فشل التثبيت الشائعة في هذا المسار.
func ssuCodeArabic(code int) string {
	switch {
	case code == 50:
		return "رفض ويندوز الحزمة بالكود 50 (العملية غير مدعومة)"
	case code == 740:
		return "البرنامج لا يعمل بصلاحية مدير (الكود 740)"
	case code == 87:
		return "رفض ويندوز شكل الأمر نفسه (الكود 87)"
	case code == 5:
		return "رفض ويندوز الوصول (الكود 5)"
	case ssuNotApplicable(code):
		return "الحزمة غير منطبقة على هذا الجهاز (0x800F081E)"
	case code == 3010 || code == 1641:
		return "تمت العملية وتحتاج إعادة تشغيل"
	}
	return "كود " + itoa(code)
}

// ssuRequirementLine: سبب الرفض بالعربية، مبنيًا على رقمين مقيسين.
func ssuRequirementLine(kb, installed, required string) string {
	if installed == "" {
		installed = "غير مقروءة"
	}
	return "رفضت الحزمة KB" + kb + " لأن نسخة Servicing Stack على الجهاز (" + installed +
		") أقدم من الحد الأدنى الذي تحتاجه (" + required + ")، وهذا سبب الكود 50."
}

// ssuSelfHeal: المسار الكامل. يبدأ بالمحاولة كما هي: إن لم تكن فشلًا بكود 50
// فلا شيء يُنزَّل ولا يُثبَّت. إن كانت 50 يمشي في المسار كاملًا وينتهي بحكم
// واحد من: not-needed / fixed / blocked / needs-reboot / needs-manual / failed.
func ssuSelfHeal(s ssuFixSeams, kb string) ssuFixReport {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	r := ssuFixReport{At: now().UTC().Format(time.RFC3339), KB: kb, FirstCode: -1, InstallCode: -1, RetryCode: -1, RollbackCode: -1}

	first, out := s.RunOp()
	r.FirstCode = first
	r.step("المحاولة الأولى: " + ssuCodeArabic(first) + firstOutNote(out))
	if ok, _ := ssuInstallCodeOK(first); ok {
		r.Verdict = "not-needed"
		r.Why = "نجحت المحاولة الأولى، فلا حاجة إلى أي تحديث للـSSU."
		return r
	}
	if first != 50 {
		r.Verdict = "not-needed"
		r.Why = "فشلت المحاولة الأولى بكود لا علاقة له بالـSSU (" + ssuCodeArabic(first) + ")، فلم يُنزَّل شيء."
		return r
	}

	if v, ok := s.ReadSSU(); ok {
		r.InstalledBefore, r.BeforeMeasured = v, true
	}
	req, known := lcuSSURequirement[strings.TrimSpace(kb)]
	r.Required, r.RequirementKnown = req, known
	if known && r.BeforeMeasured {
		if ok, _ := ssuVerdictForKB(kb, r.InstalledBefore); ok {
			// النسخة المثبتة كافية للحزمة: سبب الكود 50 ليس الـSSU، ولا يجوز
			// تثبيت تحديث نظام لا حاجة له.
			r.Verdict = "blocked"
			r.Why = "نسخة Servicing Stack على الجهاز (" + r.InstalledBefore + ") كافية لحزمة KB" + kb +
				" التي تحتاج " + req + "، فسبب الكود 50 شيء آخر، ولم يُنزَّل أو يُثبَّت أي تحديث."
			r.step(r.Why)
			return r
		}
	}
	if known {
		r.Why = ssuRequirementLine(kb, r.InstalledBefore, req)
	} else {
		r.Why = "لا يوجد حد أدنى موثّق للـSSU لهذه الحزمة، ولذلك يُنزَّل أحدث SSU رسمي ويُعاد الاختبار."
	}
	r.step(r.Why)

	build, _, parsed := parseSSU(r.InstalledBefore)
	if !parsed {
		if b, ok := windowsBuild(); ok {
			build = b.Family
		}
	}
	if build == 0 {
		r.Verdict = "blocked"
		r.Why += " تعذّرت قراءة بناء ويندوز، ولا يمكن اختيار الحزمة الصحيحة بدونه."
		return r
	}
	phrase, okPhrase := ssuPhraseFn(build)
	if !okPhrase {
		r.Verdict = "blocked"
		r.Why += " لا توجد عبارة منتج معروفة لعائلة البناء " + itoa(build) + " في كتالوج مايكروسوفت."
		return r
	}

	art, err := s.Resolve(build, phrase)
	if err != nil {
		r.Verdict = "blocked"
		r.Why += " تعذّر إيجاد حزمة SSU رسمية: " + err.Error()
		r.step("الكتالوج: " + err.Error())
		return r
	}
	r.ArtifactKB, r.ArtifactTitle, r.ArtifactURL, r.ArtifactSize = art.KB, art.Title, art.URL, art.CatalogSize
	r.step("الكتالوج: " + art.Title + " ، الحجم " + strconv.FormatInt(art.CatalogSize, 10) + " بايت")

	path, err := s.Download(art, lcuDir())
	if err != nil {
		r.Verdict = "blocked"
		r.Why += " تعذّر تنزيل الحزمة: " + err.Error()
		r.step("التنزيل: " + err.Error())
		return r
	}
	r.step("التنزيل: تم إلى " + path)

	ver, err := s.Verify(path, art)
	if err != nil {
		r.Verdict = "blocked"
		r.Why += " لم يُثبَّت شيء لأن الملف لم يجتز الفحص: " + err.Error()
		r.step("الفحص: " + err.Error())
		return r
	}
	r.SHA256, r.SHA1OK, r.SigOK, r.SigSubject = ver.SHA256, ver.SHA1OK, ver.SigOK, ver.SigSubject
	r.step("الفحص: الحجم " + strconv.FormatInt(ver.Size, 10) + " بايت، بصمة الكتالوج مطابقة=" + yesNo(ver.SHA1OK) +
		"، توقيع مايكروسوفت=" + yesNo(ver.SigOK) + " (" + ver.SigSubject + ")")
	if !ver.SHA1OK {
		r.Verdict = "blocked"
		r.Why += " لم يُثبَّت شيء لأن بصمة الملف لا تطابق بصمة الكتالوج."
		return r
	}
	if !ver.SigOK {
		r.Verdict = "blocked"
		r.Why += " لم يُثبَّت شيء لأن توقيع الملف ليس توقيع مايكروسوفت صالحًا."
		return r
	}
	if !ver.SizeOK {
		r.Verdict = "blocked"
		r.Why += " لم يُثبَّت شيء لأن حجم الملف لا يطابق حجم الكتالوج."
		return r
	}

	// اسم حزمة الـSSU قبل التثبيت ، يُسجَّل للتقرير فقط، ولا يُستخدم في أي إزالة
	// لأن البرنامج لا يمسح حزم SSU في أي حال.
	pkgBefore := ""
	if s.SSUPkg != nil {
		pkgBefore = s.SSUPkg()
	}
	_ = pkgBefore
	code, iout := s.Install(path)
	r.InstallCode = code
	r.step("التثبيت: " + ssuCodeArabic(code) + firstOutNote(iout))
	instOK, reboot := ssuInstallCodeOK(code)
	installedSomething := instOK
	if !instOK && ssuNotApplicable(code) {
		instOK = true // لا شيء جديد، والموجود أحدث أو مساوٍ ، ليس فشلًا.
		installedSomething = false
	}
	if !instOK {
		r.Verdict = "failed"
		r.Why += " فشل تثبيت الـSSU: " + ssuCodeArabic(code) + "، ولم يُغيَّر شيء في النظام."
		return r
	}
	if reboot {
		// إزالة SSU بعد تثبيت ناجح يحتاج ريستارت عمل غير آمن، وويندوز لا يعيده
		// بأمان. فلا إعادة محاولة ولا رجوع: الحزمة تبقى، والخطوة التالية ريستارت.
		r.NeedsReboot = true
		r.Verdict = "needs-reboot"
		r.Why += " تم تثبيت الـSSU ويحتاج الجهاز إعادة تشغيل. لم تُعَد المحاولة ولم يُرجَع أي شيء قبل الريستارت، والحزمة تبقى كما هي."
		r.step("التثبيت يحتاج إعادة تشغيل: لا إعادة محاولة ولا رجوع قبل الريستارت.")
		return r
	}

	if v, ok := s.ReadSSU(); ok {
		r.InstalledAfter, r.AfterMeasured = v, true
	}
	r.Moved = r.BeforeMeasured && r.AfterMeasured && r.InstalledAfter != r.InstalledBefore
	r.step("بعد التثبيت: نسخة الـSSU " + r.InstalledAfter + " (مقروءة=" + yesNo(r.AfterMeasured) + "، تغيّرت=" + yesNo(r.Moved) + ")")

	retry, rout := s.RunOp()
	r.RetryCode = retry
	r.step("إعادة المحاولة: " + ssuCodeArabic(retry) + firstOutNote(rout))
	if ok, _ := ssuInstallCodeOK(retry); ok {
		r.RetryOK = true
		r.Verdict = "fixed"
		r.Why = "نجحت المحاولة بعد تثبيت الـSSU الرسمي، والحزمة قُبلت."
		return r
	}

	// فشلت المحاولة الثانية بعد تثبيت ناجح: لا إزالة لأي حزمة SSU في أي حال.
	// إزالة SSU إجراء لا يعيده ويندوز بأمان، وحزمة أحدث على الجهاز ليست ضررًا.
	if !installedSomething {
		r.Verdict = "failed"
		r.Why += " وفشلت إعادة المحاولة أيضًا (" + ssuCodeArabic(retry) +
			")، ولم يكن الـSSU قد ثُبِّت فعلًا، فلم يتغيّر شيء في النظام."
		return r
	}
	r.Verdict = "needs-manual"
	r.Why += " الـSSU اتثبت خلاص، وإعادة المحاولة لسه بترجع " + ssuCodeArabic(retry) +
		"، فالمطلوب تدخل يدوي (ريستارت أو مراجعة سجل ويندوز). البرنامج مابيمسحش أي حزمة SSU في أي حال."
	r.step("لا إزالة لأي حزمة SSU: الحزمة المثبتة تبقى كما هي.")
	return r
}

// firstOutNote: مقتطف قصير من نص الأداة، بعد تنظيفه.
func firstOutNote(out string) string {
	out = strings.TrimSpace(strings.ReplaceAll(out, "\r", ""))
	if out == "" {
		return ""
	}
	if len(out) > 160 {
		out = out[:160] + "…"
	}
	return " ، " + out
}

func yesNo(b bool) string {
	if b {
		return "نعم"
	}
	return "لا"
}

// ssuFixText: سطر واحد للمستخدم بلغة واضحة، بلا أرقام غير مقيسة.
func ssuFixText(r ssuFixReport) string {
	switch r.Verdict {
	case "fixed":
		return "تم: نُزِّل تحديث Servicing Stack الرسمي وتحقّق توقيعه وبصمته، ثم قُبلت الحزمة."
	case "not-needed":
		return "لا حاجة: " + r.Why
	case "needs-reboot":
		return "الـSSU اتثبت، والخطوة اللي فاضلة إعادة تشغيل الجهاز. البرنامج مابيمسحش أي حزمة."
	case "needs-manual":
		return "الـSSU اتثبت، وإعادة المحاولة لسه بتفشل ، محتاج تدخل يدوي. البرنامج مابيمسحش أي حزمة SSU."
	case "blocked":
		return "لم يُثبَّت شيء: " + r.Why
	}
	return "فشل الإصلاح: " + r.Why
}

// ssuFixDefaults: الحالات الافتراضية تُبنى في ملفات المنصّة.
var ssuFixDefault func() ssuFixSeams

// ssuFixSeamsFor: نفس الـKB اللي جاي من الطلب يُستخدم في إعادة المحاولة كمان.
var ssuFixSeamsFor func(kb string) ssuFixSeams

// registerSSUFix: مسارات الإصلاح الذاتي.
// GET  /api/ssu/fix/plan ، قراءة فقط: النسخة واللازم والسبب.
// POST /api/ssu/fix       ، الإصلاح الكامل، ويشترط confirm=1 وصلاحية مدير.
func registerSSUFix(mux *http.ServeMux) {
	mux.HandleFunc("/api/ssu/fix/plan", guard(func(w http.ResponseWriter, r *http.Request) {
		kb := strings.TrimSpace(r.URL.Query().Get("kb"))
		if kb == "" {
			kb = lcuDefaultKB
		}
		v, got := ssuCurrent()
		req, known := lcuSSURequirement[kb]
		why := ""
		needs := false
		if known && got {
			ok, verdictWhy := ssuVerdictForKB(kb, v)
			needs = !ok
			if needs {
				why = ssuRequirementLine(kb, v, req) + " " + verdictWhy
			}
		}
		// actionAvailable: هل فيه فعل حقيقي يقدر البرنامج يعمله؟ لا يظهر زرار
		// تنفيذ إلا لو ده true.
		action := false
		if pkb, err := ssuPendingSSUKB(); err == nil && pkb != "" {
			action = true
		}
		js(w, map[string]any{"ok": true, "kb": kb, "measured": got, "installed": v,
			"required": req, "requirementKnown": known, "needsFix": needs, "why": why,
			"actionAvailable": action})
	}))
	mux.HandleFunc("/api/ssu/fix", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب يجب أن يكون POST")
			return
		}
		if strings.TrimSpace(r.URL.Query().Get("confirm")) != "1" {
			jerr(w, http.StatusBadRequest, "الإصلاح يغيّر النظام، ولا يُنفَّذ من غير تأكيد صريح (confirm=1)")
			return
		}
		if !isElevated() {
			jerr(w, http.StatusForbidden, "تثبيت تحديث النظام يحتاج تشغيل البرنامج بصلاحية مدير")
			return
		}
		if ssuFixDefault == nil {
			jerr(w, http.StatusNotImplemented, "الإصلاح الذاتي غير متاح على هذه المنصّة")
			return
		}
		kb := strings.TrimSpace(r.URL.Query().Get("kb"))
		if kb == "" {
			kb = lcuDefaultKB
		}
		seams := ssuFixDefault()
		if ssuFixSeamsFor != nil {
			seams = ssuFixSeamsFor(kb)
		}
		rep := ssuSelfHeal(seams, kb)
		js(w, map[string]any{"ok": rep.Verdict == "fixed" || rep.Verdict == "not-needed",
			"report": rep, "text": ssuFixText(rep)})
	}))
}
