package main

// 1.4.3: اختبارات التنفيذ الحقيقي الجديد — winget، الإصلاحات الموسّعة، ومسار
// نسخة ويندوز من غير فلاشة. كل اختبار هنا بيحرس قاعدة واحدة:
//   • مفيش تنفيذ لمعرّف جايب من برّه القايمة اللي اتقرت على الجهاز،
//   • الحكم على الترقية من إعادة القراءة مش من نجاح الأمر،
//   • البصمة بتتقارن بصرامة، ومفيش «متحقق» من غير مقارنة،
//   • وكل قسم لسه عرض بيتكتب عليه «مقترح — مش بيتنفّذ».

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// ١) جدول winget بيتقرا صح في الشكلين (الفواصل ─ والقديمة -)،
// ومفيش سطر ضوضاء بيتحوّل لبند.
func TestWingetTableParsing(t *testing.T) {
	newStyle := "Name                          Id                      Version   Available  Source\n" +
		"---------------------------------------------------------------------------------\n" +
		"7-Zip 23.01 (x64)             7zip.7zip              23.01     24.08      winget\n" +
		"Microsoft Edge                Microsoft.Edge         130.0.1   131.0.2    winget\n" +
		"  █████████▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒  45%\n"
	items := parseWingetTable(newStyle)
	if len(items) != 2 {
		t.Fatalf("عدد البنود %d مش 2: %+v", len(items), items)
	}
	if items[0].ID != "7zip.7zip" || items[0].Version != "23.01" || items[0].Available != "24.08" {
		t.Fatalf("بند 7zip اتقرا غلط: %+v", items[0])
	}

	oldStyle := "Name              Id                 Version  Available\n" +
		"------------------------------------------------------------\n" +
		"VLC media player  VideoLAN.VLC       3.0.20   3.0.21\n"
	old := parseWingetTable(oldStyle)
	if len(old) != 1 || old[0].ID != "VideoLAN.VLC" {
		t.Fatalf("الشكل القديم ما اتقراش: %+v", old)
	}

	if got := parseWingetTable("winget مش موجود\n"); len(got) != 0 {
		t.Fatalf("نص من غير جدول طلّع بنود: %+v", got)
	}
}

// ٢) معرّف مش صالح مايتنفّذش، والبند اللي مش من آخر قايمة مايتنفّذش.
func TestWingetRefusesUnknownOrUnsafeIDs(t *testing.T) {
	bad := []string{"", "a", "bad id", "x;calc", "a\\.b", "--id", "very-long-" + strings.Repeat("x", 200)}
	for _, b := range bad {
		if wgValidID(b) {
			t.Fatalf("معرّف غير صالح اتقبل: %q", b)
		}
	}
	if !wgValidID("Vendor.App") {
		t.Fatal("معرّف عادي اترفض")
	}
	wgRemember(nil)
	if _, ok := wgKnown("Vendor.App"); ok {
		t.Fatal("بند مش في القايمة اعتُبر معروف")
	}
	if _, _, _, why := wingetUpgradeOne("Vendor.App"); why == "" {
		t.Fatal("التنفيذ اتم لمعرّف مش في آخر قايمة")
	}
}

// ٣) البنود الجديدة: الحالة القديمة غير المعروفة بترفض قبل أي كتابة،
// والقيمة اللي المفروض ترجع بعد التراجع متحسوبة صح.
func TestRepair2PriorValidation(t *testing.T) {
	if validRepair2Prior("hibernate", "2") {
		t.Fatal("قيمة قديمة غريبة اتقبلت لبند السكون")
	}
	if validRepair2Prior("powerplan", "high") {
		t.Fatal("اسم خطة بدل معرّف اتقبل")
	}
	if !validRepair2Prior("powerplan", "381b4222-f694-41f0-9685-ff5bb260df2e") {
		t.Fatal("معرّف خطة صحيح اترفض")
	}
	if !validRepair2Prior("menudelay", "400") || validRepair2Prior("menudelay", "-5") {
		t.Fatal("قيمة MenuShowDelay اتحكمت غلط")
	}
	if got, ok := expectedAfterRestore("hibernate", "absent"); !ok || got != "1" {
		t.Fatalf("السكون بعد التراجع المفروض «مفعّل»، طلع %q", got)
	}
	if got, ok := expectedAfterRestore("hibernate", "0"); !ok || got != "0" {
		t.Fatalf("السكون اللي كان مقفول المفروض يفضل مقفول، طلع %q", got)
	}
}

// ٤) البصمة: المقارنة صارمة، ومفيش «مطابقة» من غير بصمة كاملة.
func TestISOCompareIsStrict(t *testing.T) {
	real := strings.Repeat("a", 64)
	if ok, _ := isoCompare(real, ""); ok {
		t.Fatal("مقارنة فاضية طلعت مطابقة")
	}
	if ok, _ := isoCompare(real, "abc"); ok {
		t.Fatal("بصمة ناقصة طلعت مطابقة")
	}
	if ok, _ := isoCompare(real, strings.Repeat("b", 64)); ok {
		t.Fatal("بصمة مختلفة طلعت مطابقة")
	}
	spaced := "  " + strings.ToUpper(strings.Join(splitEvery(real, 8), " ")) + "  "
	if ok, msg := isoCompare(real, spaced); !ok {
		t.Fatalf("بصمة صحيحة بمسافات اترفضت: %s", msg)
	}
}

func splitEvery(s string, n int) []string {
	out := []string{}
	for len(s) > n {
		out = append(out, s[:n])
		s = s[n:]
	}
	if s != "" {
		out = append(out, s)
	}
	return out
}

// ٥) روابط التنزيل: أي رابط مش من سيرفرات مايكروسوفت بيترفض، ومفيش تنزيل
// من دومين تاني حتى لو مايكروسوفت رجّعته.
func TestISOLinksOnlyFromMicrosoft(t *testing.T) {
	ok := msDownloadHostOK("https://software-download.microsoft.com/pr/Win11_Arabic_x64.iso?t=abc")
	if !ok {
		t.Fatal("رابط مايكروسوفت الرسمي اترفض")
	}
	for _, bad := range []string{
		"http://software-download.microsoft.com/pr/x.iso",
		"https://evil.example.com/Win11.iso",
		"https://microsoft.com.evil.example/x.iso",
		"ftp://software-download.microsoft.com/x.iso",
	} {
		if msDownloadHostOK(bad) {
			t.Fatalf("رابط مش رسمي اتقبل: %s", bad)
		}
	}
	body := []byte(`{"ProductDownloadOptions":[{"Uri":"https://software-download.microsoft.com/pr/win11.iso","Language":"Arabic","Architecture":"x64"}]}`)
	links, why := parseMSLinks(body)
	if why != "" || len(links) != 1 || links[0].Arch != "x64" {
		t.Fatalf("رد مايكروسوفت السليم ما اتقراش: %v %s", links, why)
	}
	if _, why := parseMSLinks([]byte(`{"ValidationContainer":{"Errors":[{"Key":"ErrorSettings.SentinelReject","Value":"Sentinel marked this request as rejected."}]}}`)); why == "" {
		t.Fatal("رد الرفض ما اتعرفش كرفض")
	}
}

// ٦) قايمة اللغات من رد مايكروسوفت الحقيقي (محفوظ في testdata) بتتقرا،
// واللغة العربية بتتلقى.
func TestMSSkuParsingFromRealResponse(t *testing.T) {
	b, err := os.ReadFile("testdata/ms_skus_win11.json")
	if err != nil {
		t.Skip("ملف الرد الحقيقي مش موجود")
	}
	skus, why := parseMSSkus(b)
	if why != "" {
		t.Fatalf("الرد الحقيقي ما اتقراش: %s", why)
	}
	if len(skus) < 20 {
		t.Fatalf("عدد اللغات %d قليل — يمكن القارئ باظ", len(skus))
	}
	ar, ok := pickSkuForLanguage(skus, "Arabic")
	if !ok || ar.ID == "" {
		t.Fatal("اللغة العربية مش موجودة في الرد")
	}
}

// ٧) الواجهة: كل قسم لسه عرض بس لازم يكون مكتوب عليه «مقترح — مش بيتنفّذ»،
// والأقسام اللي بتتنفّذ فعلًا لازم تكون موجودة بزرار تنفيذ.
func TestPanelLabelsWhichSectionsOnlySuggest(t *testing.T) {
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	n := strings.Count(html, "مقترح — مش بيتنفّذ")
	if n < 4 {
		t.Fatalf("عدد الأقسام المعلّمة «مقترح» %d — لازم ٤ على الأقل (التشخيص، الأمان، المساحة، ترشيح التسطيب)", n)
	}
	for _, id := range []string{"bwglist", "bisolang", "bisodl", "bisoprep", "bisorun", "bisoopen"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Fatalf("زرار التنفيذ %s مش موجود في الصفحة", id)
		}
	}
	// كل id في الصفحة لازم يكون مرة واحدة.
	ids := regexp.MustCompile(`\bid="([^"]+)"`).FindAllStringSubmatch(html, -1)
	seen := map[string]bool{}
	for _, m := range ids {
		if seen[m[1]] {
			t.Fatalf("الـid «%s» مكرر", m[1])
		}
		seen[m[1]] = true
	}
}

// ٨) الكود بيقول للمستخدم الحقيقة عن التراجع في winget، مش بيوعد بيه.
func TestWingetUndoIsStatedHonestly(t *testing.T) {
	b, err := os.ReadFile("winget.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, "مفيش تراجع لتحديث برامج") {
		t.Fatal("الكود مش بيقول إن تحديث برامج مفيش له تراجع")
	}
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "postWithTimeout('/api/winget/upgrade'") {
		t.Fatal("الواجهة مش بتنادي تنفيذ الترقية")
	}
}

// ٩) مكان تنزيل النسخة: البرنامج بيقبل مكان يختاره المستخدم (بما فيه D:)،
// وبيرفض المسار النسبي ومجلد مش موجود ومجلدات النظام. وكل كتابة على D:
// لازم تكون بعد اختيار صريح منه — الاختيار الفاضي بيرجع لـDownloads.
func TestISODestinationChoice(t *testing.T) {
	if _, why := isoDestOK(""); why == "" {
		t.Fatal("مسار فاضي اتحسب صالح")
	}
	if _, why := isoDestOK("Downloads"); why == "" {
		t.Fatal("مسار نسبي اتقبل")
	}
	if _, why := isoDestOK("/tmp/مش-موجود-خالص"); why == "" {
		t.Fatal("مجلد مش موجود اتقبل")
	}
	dir := t.TempDir()
	got, why := isoDestOK(dir)
	if why != "" || got != dir {
		t.Fatalf("مجلد صالح اترفض: %s / %s", got, why)
	}
	// مجلد النظام لازم يترفض حتى لو موجود وقابل للكتابة.
	if _, why := isoDestOK(os.TempDir() + "/Windows"); why == "" {
		t.Fatal("مجلد اسمه Windows اتقبل")
	}
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	if !strings.Contains(html, `id="isodest"`) {
		t.Fatal("مفيش خانة مكان التنزيل في الصفحة")
	}
	if !strings.Contains(html, "النسخة بتتكتب على D: بضغطتك") {
		t.Fatal("مفيش نص بيقول إن الكتابة على D: بضغطة منه")
	}
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "Dest: dest") {
		t.Fatal("الواجهة مش بتبعت مكان التنزيل")
	}
}

// ١٠) تأكيد الترقية: مفيش «اتحدّث» من غير قراءة البند نفسه.
func TestWingetUpgradeNeedsOwnReadBack(t *testing.T) {
	b, err := os.ReadFile("winget.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, "wingetInstalledVersion") {
		t.Fatal("مفيش قراءة للبند نفسه بعد الترقية")
	}
	if !strings.Contains(src, "مش قادر أتأكد") {
		t.Fatal("مفيش نص «مش قادر أتأكد» لما البند يختفي")
	}
	// أسماء فيها نقط: البند لازم يتقرا كامل بمعرّفه مش باسم البرنامج.
	line := "Node.js LTS                 OpenJS.NodeJS.LTS        20.11.0   22.2.0    winget"
	items := parseWingetTable(line)
	if len(items) != 1 || items[0].ID != "OpenJS.NodeJS.LTS" {
		t.Fatalf("سطر فيه اسم بنقطة اتقرا غلط: %+v", items)
	}
	if items[0].Name != "Node.js LTS" || items[0].Version != "20.11.0" {
		t.Fatalf("اسم/نسخة غلط: %+v", items[0])
	}
	inst := parseWingetInstalled("Name        Id                      Version\n" +
		"----------------------------------------------\n" +
		"Node.js LTS OpenJS.NodeJS.LTS       22.2.0\n")
	if len(inst) != 1 || inst[0].Version != "22.2.0" {
		t.Fatalf("قراءة البند المثبّت غلط: %+v", inst)
	}
}

// ١١) كل تاب عرض لازم يبقى عليه تعليم «مقترح» — بما فيها اللي الفحص رجّعه.
func TestAllReadOnlyTabsAreLabelled(t *testing.T) {
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	if n := strings.Count(html, "مقترح — مش بيتنفّذ"); n < 7 {
		t.Fatalf("عدد الأقسام المعلّمة «مقترح» %d — لازم ٧ على الأقل", n)
	}
	for _, id := range []string{"log", "advisor", "health", "ai"} {
		i := strings.Index(html, `<section id="`+id+`"`)
		if i < 0 {
			t.Fatalf("قسم %s مش موجود", id)
		}
		chunk := html[i:min(i+400, len(html))]
		if !strings.Contains(chunk, "مقترح — مش بيتنفّذ") {
			t.Fatalf("قسم %s من غير تعليم «مقترح»", id)
		}
	}
}

// ١٢) ممنوع أي رقم عن جهاز المستخدم يكون مطبوع في الصفحة. الرام والأحجام
// بتتقرا من الجهاز وقت العرض، ولو مش مقروءة بتتكتب «مش مقروءة».
func TestNoHardcodedDeviceNumbersInPage(t *testing.T) {
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	// أي «X جيجا» مكتوب في الصفحة لازم يكون متطلب نظام معروف (٤ جيجا رام
	// لويندوز ١١) أو كلام عن الـISO، مش رقم مقروء من جهازه.
	re := regexp.MustCompile(`([٠-٩0-9]+([.,][٠-٩0-9]+)?)\s*جيجا`)
	for _, m := range re.FindAllStringSubmatch(html, -1) {
		num := m[1]
		switch num {
		case "٤", "4": // متطلب ويندوز ١١ الرسمي
			continue
		}
		// مسموح في وصف أداة الوسائط (حجم الأداة) وفي وصف الـISO العام.
		if strings.Contains(html, "حجمها نحو") {
			// نتحقق إن الرقم مش في سياق «رام جهازك»
			idx := strings.Index(html, num+" جيجا")
			if idx > 0 {
				win := html[max(0, idx-120):min(len(html), idx+120)]
				if strings.Contains(win, "جهازك") || strings.Contains(win, "رامك") {
					t.Fatalf("رقم عن جهازه مطبوع في الصفحة: %q", win)
				}
				continue
			}
		}
		t.Fatalf("رقم جيجا مطبوع في الصفحة من غير سبب معروف: %q", m[0])
	}
	if !strings.Contains(html, `id="isoram"`) {
		t.Fatal("مفيش خانة بتتعرض فيها رام الجهاز من قراءة حقيقية")
	}
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "isoRamNote") || !strings.Contains(string(js), "رام جهازك مش مقروءة") {
		t.Fatal("الواجهة مش بتقرا الرام ولا بتقول «مش مقروءة» لما القراءة تفشل")
	}
	// الافتراضي ١٠، فلازم زرار الصفحة الرسمية يفتح صفحة ١٠.
	if !strings.Contains(string(js), "software-download/windows10ISO") {
		t.Fatal("زرار الصفحة الرسمية مش بيفتح صفحة ويندوز ١٠")
	}
}
