package main

// 1.4.28: تحديث ويندوز التجميعي (LCU) من كتالوج مايكروسوفت الرسمي.
//
// المسار كامل: بحث في الكتالوج برقم الـKB → صف 22H2 x64 → رابط التنزيل الرسمي →
// تنزيل → تحقق (حجم الكتالوج + إنه ملف CAB/MSU + اسمه فيه الـKB وx64 + توقيع
// مايكروسوفت) → تثبيت بصلاحية مدير بعد موافقة المستخدم على الشاشة.
//
// قواعد ثابتة:
//   - مفيش تنزيل ولا تثبيت من غير ضغطة المستخدم.
//   - مفيش تثبيت لملف ماتحققش. أي فحص فاشل = توقف بسبب عربي.
//   - مفيش إعادة تشغيل تلقائية: التثبيت بيتم بـ/norestart، والريستارت قراره.
//   - كل الأرقام اللي بتطلع مقاسة: الحجم من الكتالوج ومن الملف المنزّل، والنتيجة
//     من كود dism نفسه.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// lcuDefaultKB: آخر تحديث تجميعي لويندوز 10 نسخة 22H2 (ديسمبر 2026).
const lcuDefaultKB = "5143583"

// lcuState: حالة التنزيل/التثبيت اللي بتقراها القناة والواجهة.
type lcuState struct {
	Phase     string    `json:"phase"` // idle | download | verify | install | done | failed
	KB        string    `json:"kb"`
	Pct       int       `json:"pct"`
	Got       int64     `json:"got"`
	Total     int64     `json:"total"`
	Verified  bool      `json:"verified"`
	Installed bool      `json:"installed"`
	Reboot    bool      `json:"reboot"`
	Why       string    `json:"why"`
	// SpaceNote: تحذير المساحة وقت بدء التنزيل — بيتخزن مع الحالة عشان
	// lcu-progress تقدر تقوله للمستخدم في أي وقت، مش يتكتب في السجل وبس.
	SpaceNote string    `json:"spaceNote"`
	Started   time.Time `json:"started"`
	Ended     time.Time `json:"ended"`
}

var (
	lcuMu  sync.Mutex
	lcuCur = &lcuState{Phase: "idle"}
)

func lcuSnapshot() lcuState {
	lcuMu.Lock()
	defer lcuMu.Unlock()
	return *lcuCur
}

func lcuSet(f func(*lcuState)) {
	lcuMu.Lock()
	defer lcuMu.Unlock()
	f(lcuCur)
}

func lcuRunning() bool {
	s := lcuSnapshot()
	return s.Phase == "download" || s.Phase == "verify" || s.Phase == "install"
}

// catalogRow: صف واحد من نتيجة بحث الكتالوج.
type catalogRow struct {
	UpdateID string
	Title    string
	Size     int64
}

var (
	reCatUID   = regexp.MustCompile(`goToDetails\((?:&quot;|")([0-9a-fA-F-]{36})(?:&quot;|")`)
	reCatRowSz = regexp.MustCompile(`([0-9]{6,})\s*$`)
	reCatTitle = regexp.MustCompile(`<td[^>]*>([^<]*Cumulative Update[^<]*)</td>`)
)

// parseCatalogRows: صفوف الكتالوج من صفحة البحث. كل صف فيه معرّف التحديث،
// وعنوانه، وحجمه بالبايت. العنوان والحجم من نفس الصف — مفيش تخمين.
func parseCatalogRows(page string) []catalogRow {
	var out []catalogRow
	for _, tr := range strings.Split(page, "<tr") {
		m := reCatUID.FindStringSubmatch(tr)
		if m == nil {
			continue
		}
		row := catalogRow{UpdateID: m[1]}
		if t := reCatTitle.FindStringSubmatch(tr); t != nil {
			row.Title = strings.TrimSpace(unescapeHTML(t[1]))
		}
		if row.Title == "" {
			// بعض الصفحات بتحط العنوان في خلية عادية: خد أول نص فيه "Cumulative Update".
			txt := stripTags(tr)
			if i := strings.Index(txt, "Cumulative Update"); i >= 0 {
				row.Title = strings.TrimSpace(txt[i:])
			}
		}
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

// pickCatalogRow: صف 22H2 لمعمارية x64 لنفس الـKB بالظبط.
func pickCatalogRow(rows []catalogRow, kb string) (catalogRow, bool) {
	row, ok, _ := pickCatalogRowWhy(rows, kb)
	return row, ok
}

// pickCatalogRowWhy (1.4.53): نفس الاختيار، وبيرجّع كمان سبب الرفض العربي
// عشان البرنامج يقول السبب قبل ما ينزّل أي حاجة.
func pickCatalogRowWhy(rows []catalogRow, kb string) (catalogRow, bool, string) {
	want := "(KB" + kb + ")"
	why := ""
	for _, r := range rows {
		t := strings.ToLower(r.Title)
		if !strings.Contains(r.Title, want) {
			continue
		}
		if !strings.Contains(t, "version 22h2") {
			why = "الحزمة مش لنسخة 22H2"
			continue
		}
		if !strings.Contains(t, "x64-based") {
			why = "الحزمة مش لإصدار x64"
			continue
		}
		if badCatalogTitle(t) {
			why = "الحزمة دي لـESU أو LTSC مش لنسخة 22H2 العادية"
			continue
		}
		if ok, w := catalogTitleFitsBuild(r.Title); !ok {
			why = w
			continue
		}
		return r, true, ""
	}
	if why == "" {
		why = "مفيش صف 22H2 x64 للرقم " + kb
	}
	return catalogRow{}, false, why
}

// badCatalogTitle: عناوين الحزم اللي مش لنسخة 22H2 العادية.
func badCatalogTitle(t string) bool {
	for _, w := range []string{"esu", "ltsc", "iot", "server", ".net framework"} {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}

// catalogTitleFitsBuild: لو عنوان الحزمة فيه رقم بناء (19045.6456)، لازم يكون
// أحدث من البناء اللي على الجهاز. لو البناء مش مقروء، مفيش رفض — بس مفيش تأكيد كاذب.
func catalogTitleFitsBuild(title string) (bool, string) {
	cur, ok := windowsBuildFn()
	if !ok {
		return false, "بناء الويندوز مش مقروء — مش هختار حزمة من غير ما أعرف بناءك"
	}
	nums := buildNumsInTitle(title)
	if len(nums) == 0 {
		return true, ""
	}
	best := 0
	for _, n := range nums {
		if n > best {
			best = n
		}
	}
	if best <= cur.UBR {
		return false, "الحزمة دي أقدم من البناء اللي على الجهاز (" + cur.Line() + ")"
	}
	return true, ""
}

// windowsBuildFn: قراءة بناء الجهاز — بتتبدّل في الاختبار.
var windowsBuildFn = windowsBuild

// buildNumsInTitle: كل أرقام البناء اللي في العنوان (19045.6456 → 6456).
func buildNumsInTitle(title string) []int {
	out := []int{}
	for _, m := range reBuildInTitle.FindAllStringSubmatch(title, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil {
			out = append(out, n)
		}
	}
	return out
}

var reBuildInTitle = regexp.MustCompile(`1904[45]\.(\d{3,5})`)

var reDlURL = regexp.MustCompile(`url\s*=\s*'([^']+\.msu)'`)

// parseDownloadURL: رابط الـ.msu من رد DownloadDialog.
func parseDownloadURL(page string) string {
	if m := reDlURL.FindStringSubmatch(page); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// checkMsuURL: الرابط لازم يكون https على نطاق مايكروسوفت، واسم الملف فيه الـKB
// والمعمارية. أي حاجة تانية = رفض.
func checkMsuURL(raw, kb string) error {
	u := strings.TrimSpace(raw)
	if u == "" {
		return errors.New("مايكروسوفت مارجّعتش رابط تنزيل للتحديث ده")
	}
	if !strings.HasPrefix(strings.ToLower(u), "https://") {
		return errors.New("رابط التحديث مش مشفّر (https)، فمش هننزّل منه")
	}
	rest := u[len("https://"):]
	host := rest
	if i := strings.Index(rest, "/"); i >= 0 {
		host = rest[:i]
	}
	host = strings.ToLower(host)
	if !strings.HasSuffix(host, ".windowsupdate.com") && host != "catalog.update.microsoft.com" {
		return errors.New("رابط التحديث مش من نطاق مايكروسوفت الرسمي، فمش هننزّل منه")
	}
	name := strings.ToLower(u)
	if !strings.Contains(name, "kb"+kb) {
		return errors.New("اسم ملف التحديث مش فيه رقم الـKB المطلوب")
	}
	if !strings.Contains(name, "x64") {
		return errors.New("ملف التحديث مش نسخة x64")
	}
	if !strings.HasSuffix(name, ".msu") {
		return errors.New("ملف التحديث مش بامتداد msu")
	}
	return nil
}

// msuLooksReal: أول بايتات الملف لازم تكون توقيع CAB ("MSCF") — أي حاجة تانية
// معناها إن اللي نزل مش ملف تحديث.
func msuLooksReal(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var b [4]byte
	if _, err := f.Read(b[:]); err != nil {
		return err
	}
	if string(b[:]) != "MSCF" {
		return errors.New("الملف اللي نزل مش ملف تحديث ويندوز صالح")
	}
	return nil
}

// lcuPaths: مكان التنزيل واسم الملف.
func lcuDir() string { return filepath.Join(os.TempDir(), "LaptopToolbox-updates") }

func lcuFilePath(kb string, row catalogRow) string {
	name := filepath.Base(strings.SplitN(row.UpdateID, "?", 2)[0])
	if name == "" || !strings.HasSuffix(strings.ToLower(name), ".msu") {
		name = "windows10.0-kb" + kb + "-x64.msu"
	}
	return filepath.Join(lcuDir(), name)
}

var (
	// 1.4.37: مهلة استلام الهيدرز. قبل كده العميل كان بمهلة ٣٠ دقيقة كاملة
	// ومفيش مهلة للهيدرز ولا للخمول، فلو اتصال مايكروسوفت اتعلّق قبل أول بايت
	// البرنامج يقعد ساكت نص ساعة وبعدها بس يقول فشل — ده اللي حصل فعلًا.
	lcuHTTPClient = func() *http.Client {
		return &http.Client{
			// 1.4.38: مفيش مهلة كلية. جيجا على نت بطيء ممكن تاخد ساعة، والمهلة
			// الكلية كانت هتقطع تنزيل شغال عادي. الحماية بقت من مهلة الخمول
			// (٦٠ ثانية بدون بايت جديد) ومهلة الهيدرز — دول اللي بيمنعوا التعليق.
			Timeout: 0,
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				ResponseHeaderTimeout: 30 * time.Second,
				TLSHandshakeTimeout:   20 * time.Second,
				IdleConnTimeout:       90 * time.Second,
			},
		}
	}
	// lcuIdleLimit: لو مفيش بايت جديد للمدة دي، التنزيل بيتحسب واقف وبيفشل
	// بسبب واضح بدل ما يفضل معلّق.
	lcuIdleLimit = 60 * time.Second
	lcuCatalogBase = "https://www.catalog.update.microsoft.com"
	lcuUA          = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
)

func lcuGet(url string) (string, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", lcuUA)
	resp, err := lcuHTTPClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("الكتالوج رد بحالة %d", resp.StatusCode)
	}
	buf := make([]byte, 0, 256*1024)
	tmp := make([]byte, 32*1024)
	for {
		n, err := resp.Body.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if err != nil || len(buf) > 4*1024*1024 {
			break
		}
	}
	return string(buf), nil
}

// lcuDownloadDialog: نداء الكتالوج اللي بيرجّع رابط التنزيل.
func lcuDownloadDialog(updateID string) (string, error) {
	body := `updateIDs=[{"size":0,"languages":"","uidInfo":"` + updateID + `","updateID":"` + updateID +
		`"}]&updateIDsBlockedForImport=&wsusApiPresent=&contentImport=&sku=&serverName=&ssl=&portNumber=&version=`
	req, err := http.NewRequest("POST", lcuCatalogBase+"/DownloadDialog.aspx", strings.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", lcuUA)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := lcuHTTPClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("الكتالوج رد بحالة %d", resp.StatusCode)
	}
	buf := make([]byte, 0, 64*1024)
	tmp := make([]byte, 32*1024)
	for {
		n, err := resp.Body.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if err != nil || len(buf) > 2*1024*1024 {
			break
		}
	}
	return parseDownloadURL(string(buf)), nil
}

// lcuPinnedIDs: معرّفات تحديثات مؤكدة من كتالوج مايكروسوفت بنفسي
// (اتفتحت الصفحة واتقرا الصف والحجم منه في 14 ديسمبر 2026).
// بتستخدم كخطة بديلة لما البحث مايرجّعش صف مفهوم من جهاز المستخدم
// (الصفحة بتختلف حسب اللغة/الموقع/صفحات الحماية). كل الفحوصات بعدها شغالة:
// نطاق مايكروسوفت، رقم الـKB، x64، الحجم، ملف CAB، وتوقيع مايكروسوفت.
// lcuPinned: معرّف التحديث + الحجم المتوقع اللي اتقاس من الكتالوج. الحجم لازم
// يفضل مع المعرّف عشان مقارنة الحجم تشتغل في المسارين، مش في مسار البحث بس.
type lcuPinned struct {
	ID   string
	Size int64
}

var lcuPinnedIDs = map[string]lcuPinned{
	"5143583": {ID: "de28e479-3857-4d92-9d23-b18b19bc5636", Size: 1033700528},
}

// lcuResolve: من رقم الـKB لرابط التنزيل الرسمي + الحجم المتوقع.
// winBuildInfo (1.4.53): عائلة البناء ورقم UBR اللي على الجهاز.
type winBuildInfo struct {
	Family int
	UBR    int
}

// Line: «19045.2965» — نفس الشكل اللي بيتكتب في صفحات مايكروسوفت.
func (w winBuildInfo) Line() string {
	return strconv.Itoa(w.Family) + "." + strconv.Itoa(w.UBR)
}

// kbPageApplies (1.4.53): صفحة دعم مايكروسوفت للحزمة بتقول إنها لنسخة 22H2
// العادية؟ لو الصفحة مكتوب عليها ESU أو LTSC في «Applies To» ومش مكتوب فيها
// Home/Pro، يبقى الحزمة مش لنسخته — والسبب بيترجع عربي.
// مش قادر أقرا الصفحة = مفيش منع (مفيش رفض من غير دليل).
func kbPageApplies(kb string) (bool, string) {
	page, err := lcuGet("https://support.microsoft.com/help/" + kb)
	if err != nil {
		// 1.4.53 (مراجعة أنيسة): أهلية مجهولة = مفيش تنزيل ولا تثبيت.
		return false, "مش قادر أتأكد إن الحزمة مناسبة لبناءك (صفحة مايكروسوفت مش مقروءة) — مش هعمل حاجة"
	}
	return kbAppliesFromText(stripTags(page))
}

// kbAppliesFromText: نفس القاعدة على نص جاهز — قابلة للاختبار من غير نت.
func kbAppliesFromText(raw string) (bool, string) {
	txt := strings.ToLower(raw)
	i := strings.Index(txt, "applies to")
	if i < 0 {
		return false, "صفحة مايكروسوفت مفيهاش قسم Applies To — أهلية الحزمة غير معروفة، ومش هعمل حاجة"
	}
	block := txt[i:]
	if len(block) > 400 {
		block = block[:400]
	}
	esu := strings.Contains(block, "esu") || strings.Contains(block, "ltsc")
	normal := strings.Contains(block, "home") || strings.Contains(block, "pro")
	if esu && !normal {
		return false, "الحزمة دي مكتوب عند مايكروسوفت إنها لـESU أو LTSC، مش لنسخة 22H2 العادية — مش هتنزّل حاجة"
	}
	return true, ""
}

func lcuResolve(kb string) (url string, size int64, err error) {
	page, perr := lcuGet(lcuCatalogBase + "/Search.aspx?q=KB" + kb)
	var rows []catalogRow
	if perr == nil {
		rows = parseCatalogRows(page)
	}
	row, ok, _ := pickCatalogRowWhy(rows, kb)
	if !ok {
		if pin, has := lcuPinnedIDs[kb]; has && pin.ID != "" {
			logEv("lcu-pinned-id", map[string]any{"kb": kb, "rows": len(rows), "bytes": len(page), "getErr": perr != nil, "size": pin.Size})
			row, ok = catalogRow{UpdateID: pin.ID, Size: pin.Size}, true
		}
	}
	if !ok {
		if perr != nil {
			return "", 0, errors.New("مش قادر أوصل لكتالوج مايكروسوفت: " + perr.Error())
		}
		// 1.4.53: السبب الحقيقي للرفض، مش «مفيش صف» بس.
		_, _, why := pickCatalogRowWhy(rows, kb)
		return "", 0, errors.New("الكتالوج رجّع " + strconv.Itoa(len(rows)) + " صف، والرفض: " + why)
	}
	u, err := lcuDownloadDialog(row.UpdateID)
	if err != nil {
		return "", 0, err
	}
	if err := checkMsuURL(u, kb); err != nil {
		return "", 0, err
	}
	return u, row.Size, nil
}

// lcuDownload: تنزيل الملف مع تحديث النسبة. بيرجع عدد البايتات المنزّلة.
// lcuDownload: تنزيل بمحاولة واحدة إضافية لو الاتصال علّق. السبب بيتكتب في
// حالة التحديث عشان يبان في lcu-progress، مش يتسجل في السجل وبس.
func lcuDownload(url, path string, total int64) (int64, error) {
	got, err := lcuDownloadOnce(url, path, total)
	if err == nil || !lcuStalled(err) {
		return got, err
	}
	lcuSet(func(s *lcuState) { s.Why = "الاتصال بمايكروسوفت متعلّق — هنجرب تاني" })
	logEv("lcu-retry", map[string]any{"why": firstN(err.Error(), 200)})
	_ = os.Remove(path)
	got2, err2 := lcuDownloadOnce(url, path, total)
	if err2 != nil {
		return got2, err2
	}
	lcuSet(func(s *lcuState) { s.Why = "" })
	return got2, nil
}

// lcuStalled: الفشل كان بسبب تعليق الاتصال (مهلة أو خمول) ولا حاجة تانية.
func lcuStalled(err error) bool {
	if err == nil {
		return false
	}
	m := err.Error()
	return strings.Contains(m, "واقف") || strings.Contains(m, "ما ردّتش") || strings.Contains(m, "أوصل")
}

func lcuDownloadOnce(url, path string, total int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	// 1.4.37: مهلة خمول — لو مفيش بايت جديد، بنلغي الطلب ونقول السبب.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", lcuUA)
	resp, err := lcuHTTPClient().Do(req)
	if err != nil {
		return 0, errors.New(lcuNetReason(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("سيرفر مايكروسوفت رد بحالة %d", resp.StatusCode)
	}
	if total <= 0 {
		total = resp.ContentLength
	}
	lcuSet(func(s *lcuState) { s.Total = total })
	out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	buf := make([]byte, 256*1024)
	var got int64
	last := time.Now()
	stalled := false
	watchdog := time.AfterFunc(lcuIdleLimit, func() {
		stalled = true
		cancel()
	})
	defer watchdog.Stop()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			watchdog.Reset(lcuIdleLimit)
		}
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return got, werr
			}
			got += int64(n)
			if time.Since(last) > 700*time.Millisecond {
				last = time.Now()
				g := got
				t := total
				lcuSet(func(s *lcuState) {
					s.Got = g
					s.Total = t
					if t > 0 {
						s.Pct = int(g * 100 / t)
					}
				})
			}
		}
		if rerr != nil {
			if stalled {
				lcuSet(func(s *lcuState) { s.Got = got })
				return got, errors.New("التنزيل واقف: مفيش بايت جديد من " + lcuIdleText() + " — الاتصال بمايكروسوفت اتعلّق. جرّب تاني.")
			}
			break
		}
	}
	lcuSet(func(s *lcuState) { s.Got = got })
	if total > 0 && got != total {
		return got, fmt.Errorf("الملف ناقص: نزل %d بايت والمتوقع %d", got, total)
	}
	return got, nil
}

// lcuIdleText: مدة الخمول بالنص، مقروءة من الإعداد نفسه.
func lcuIdleText() string {
	sec := int(lcuIdleLimit.Seconds())
	if sec >= 60 {
		return strconv.Itoa(sec/60) + " دقيقة"
	}
	return strconv.Itoa(sec) + " ثانية"
}

// lcuNetReason: سبب عربي واضح لفشل الشبكة، بدل نص Go الخام.
func lcuNetReason(err error) string {
	msg := err.Error()
	if strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline") {
		return "مايكروسوفت ما ردّتش في الوقت المتوقع — الاتصال بطيء أو محجوب. جرّب تاني بعد شوية."
	}
	return "مش قادر أوصل لسيرفر تحديث مايكروسوفت. اتأكد من الإنترنت وجرّب تاني."
}

// lcuStartCmd: بدء تنزيل وتثبيت تحديث تجميعي. بيرد على طول، والشغل بيكمل في
// الخلفية (تنزيل ١ جيجا + تثبيت ممكن ياخدوا نص ساعة)، والنتيجة بتتنشر لوحدها.
func lcuStartCmd(c *command, now time.Time) (map[string]any, error) {
	kb := lcuKBArg(c.Arg)
	if kb == "" {
		return map[string]any{"ok": false, "why": "رقم الـKB غير مفهوم — لازم أرقام بس، زي kb=5143583"}, nil
	}
	if lcuRunning() {
		return map[string]any{"ok": false, "why": "فيه تحديث شغال بالفعل — استنى يخلص"}, nil
	}
	// 1.4.58 (مراجعة QA): مجلد تنزيل التحديث جوه %TEMP%، وهو نفس جذر بند
	// التنظيف. فلو فيه تنظيف شغال، التنزيل بيستنى بدل ما الملفات تتمسح تحته.
	if cleanRunningNow() {
		return map[string]any{"ok": false, "why": "فيه تنظيف شغال على القرص — تحديث ويندوز بيستنى يخلص"}, nil
	}
	// 1.4.41: مفيش تثبيت من غير نقطة استعادة ناجحة — الترتيب بيتمنع في الكود نفسه.
	// 1.4.51: الشرط بقى على تشغيل الويندوز مش على جلسة العملية، لأن قفل
	// البرنامج وفتحه كان بيبطّل نقطة موجودة ومتحققة (حصل فعلًا 16 ديسمبر).
	if ok, why := restoreGateForBoot(); !ok {
		return map[string]any{"ok": false, "why": why}, nil
	}
	lcuSet(func(s *lcuState) { *s = lcuState{Phase: "download", KB: kb, Started: now} })
	logEv("lcu-start", map[string]any{"kb": kb})
	go lcuWorker(c, kb)
	return map[string]any{"ok": true, "started": true, "kb": kb}, nil
}

// lcuWorker: المسار كامل في الخلفية. أي فشل بيتسجل بسببه العربي وبيتنشر.
func lcuWorker(c *command, kb string) {
	sum := map[string]any{"kb": kb}
	fail := func(why string) {
		lcuSet(func(s *lcuState) { s.Phase = "failed"; s.Why = why; s.Ended = time.Now() })
		logEv("lcu-fail", map[string]any{"kb": kb, "why": why})
		sum["ok"] = false
		sum["why"] = why
		publishResult(c, sum, false, why)
	}
	url, size, err := lcuResolve(kb)
	if err != nil {
		fail(err.Error())
		return
	}
	// 1.4.53: فحص الأهلية قبل تنزيل أي بايت — الحزمة لازم تكون لنسخته.
	if ok, why := kbPageApplies(kb); !ok {
		logEv("lcu-not-applicable", map[string]any{"kb": kb, "why": why})
		fail(why)
		return
	}
	path := lcuFilePath(kb, catalogRow{UpdateID: filepath.Base(url)})
	got := int64(0)
	// 1.4.32: الحساب بقى لقمّة الاستهلاك، مش لحجم الملف. الملف بينزل في Temp،
	// بيتنسخ في ProgramData، وdism بيفك الحزمة في WinSxS — فالتلاتة ممكن
	// يتواجدوا في نفس اللحظة. 1.4.31 كانت بتحسب حجم الملف + ٥١٢ ميجا بس، وده
	// كان بيخلّي الفحص يعدّي والتنزيل يخلص وبعدها التثبيت يقع على المساحة.
	spaceNote := ""
	if size > 0 {
		minNeed, peakNeed := lcuMinNeed(size), lcuPeakNeed(size)
		worst, worstDir := int64(-1), ""
		for _, d := range lcuSpaceDirs(path) {
			dfree, _, ok := freeBytes(d)
			if !ok {
				continue
			}
			if worst < 0 || dfree < worst {
				worst, worstDir = dfree, d
			}
		}
		if worst >= 0 && worst < minNeed {
			fail("المساحة الفاضية مش كفاية لتحديث ويندوز: محتاج " + humanBytes(minNeed) +
				" على الأقل (تنزيل الحزمة + مساحة فكّها) وفاضي " + humanBytes(worst))
			logEv("lcu-space-short", map[string]any{"need": minNeed, "peak": peakNeed, "free": worst, "dir": worstDir})
			return
		}
		if worst >= 0 && worst < peakNeed {
			// مساحة ضيقة: بنكمل، بس بنقول الرقمين بدل ما نمنع التحديث.
			spaceNote = "المساحة الفاضية " + humanBytes(worst) + "، والتحديث ممكن يحتاج لحد " +
				humanBytes(peakNeed) + " في نفس اللحظة. لو وقف في نص الطريق، ده السبب."
			logEv("lcu-space-tight", map[string]any{"peak": peakNeed, "free": worst})
		}
	}
	if spaceNote != "" {
		sum["spaceNote"] = spaceNote
		lcuSet(func(st *lcuState) { st.SpaceNote = spaceNote })
	}
	// 1.4.28: لو الملف اتنزّل واتحقق قبل كده (مثلًا التثبيت اتوقف عشان الصلاحية)
	// بنستخدمه من غير تنزيل تاني — بس بعد إعادة التحقق من حجمه وتوقيعه.
	if st, serr := os.Stat(path); serr == nil && size > 0 && st.Size() == size && msuLooksReal(path) == nil {
		if ok, verr := verifyMSUSignature(path); verr == nil && ok {
			got = st.Size()
			lcuSet(func(s *lcuState) { s.Phase = "verify"; s.Pct = 100; s.Got = got; s.Total = size; s.Verified = true })
			logEv("lcu-reuse-verified", map[string]any{"kb": kb, "bytes": got})
		}
	}
	if got == 0 {
		got, err = lcuDownload(url, path, size)
		if err != nil {
			fail(err.Error())
			return
		}
		lcuSet(func(s *lcuState) { s.Phase = "verify"; s.Pct = 100 })
		if err := msuLooksReal(path); err != nil {
			fail(err.Error())
			return
		}
		sig, serr := verifyMSUSignature(path)
		if serr != nil {
			fail(serr.Error())
			return
		}
		if !sig {
			// ملف مش موثوق مايفضلش على القرص.
			os.Remove(path)
			fail("توقيع ملف التحديث مش توقيع مايكروسوفت صالح، فمش هيتثبّت")
			return
		}
	}
	sum["bytes"] = got
	// 1.4.31: بصمة الملف اللي اتفحص — اللي بيروح لـdism لازم يطابقها.
	sha, herr := msuSHA256(path)
	if herr != nil {
		fail("مش قادر أحسب بصمة ملف التحديث")
		return
	}
	sum["sha256"] = sha
	lcuSet(func(s *lcuState) { s.Verified = true; s.Phase = "install" })
	// 1.4.53 (مراجعة أنيسة): الأهلية بتتأكد تاني قبل التثبيت — تغيّرت بعد
	// التنزيل = مفيش تثبيت.
	if ok, why := kbPageApplies(kb); !ok {
		logEv("lcu-not-applicable-preinstall", map[string]any{"kb": kb, "why": why})
		fail(why)
		return
	}
	// 1.4.71: قبل أي تثبيت، نتأكد إن الـServicing Stack كفاية. لو أقدم من المطلوب،
	// بنوقف قبل أي لمس وبقول السبب — بدل ما نستنى ٨٠ دقيقة ونطلع بكود 50.
	if ssuOK, ssuWhy, ssuVer := ssuGate(); !ssuOK {
		logEv("lcu-ssu-old", map[string]any{"ssu": ssuVer, "kb": kb, "why": ssuWhy})
		fail(ssuWhy)
		return
	}
	inst, err := installMSU(path, sha)
	if err != nil {
		fail(err.Error())
		return
	}
	lcuSet(func(s *lcuState) {
		s.Phase = "done"
		s.Installed = inst.Installed
		s.Reboot = inst.Reboot
		s.Ended = time.Now()
		if !inst.Installed {
			s.Why = inst.Why
		}
	})
	sum["verified"] = true
	sum["installed"] = inst.Installed
	sum["reboot"] = inst.Reboot
	sum["ok"] = inst.Installed
	if inst.Why != "" {
		sum["why"] = inst.Why
	}
	// 1.4.31: نص dism وأكواد الخروج والمسار — عشان أي فشل يتشخّص من نصه.
	if inst.SafePath != "" {
		sum["safe_path"] = inst.SafePath
	}
	sum["dism_probe"] = inst.ProbeCode
	sum["dism_install"] = inst.InstallCode
	if inst.DismOut != "" {
		sum["dism_out"] = lastN(inst.DismOut, 1500)
		logEv("lcu-dism", map[string]any{"probe": inst.ProbeCode, "install": inst.InstallCode,
			"out":         lastN(inst.DismOut, 1500),
			"install_out": lastN(lcuInstallPart(inst.DismOut), 1200)})
	}
	if inst.Installed {
		// الملف اللي نزّله البرنامج نفسه بينمسح بعد نجاح التثبيت (مش ملف للمستخدم).
		if err := os.Remove(path); err == nil {
			logEv("lcu-cleanup", map[string]any{"ok": true})
		}
	}
	logEv("lcu-done", map[string]any{"kb": kb, "installed": inst.Installed, "reboot": inst.Reboot, "bytes": got})
	publishResult(c, sum, inst.Installed, inst.Why)
}

// lcuInstallPart: ناتج التثبيت بس من غير ناتج الفحص اللي قبله.
func lcuInstallPart(combined string) string {
	const mark = "--- install ---"
	if i := strings.Index(combined, mark); i >= 0 {
		return strings.TrimSpace(combined[i+len(mark):])
	}
	return combined
}

// lcuKBArg: رقم الـKB من الأمر — «kb=5143583» أو رقم لوحده. أرقام بس.
func lcuKBArg(arg string) string {
	s := strings.TrimSpace(arg)
	if k, v, ok := strings.Cut(s, "="); ok {
		if !strings.EqualFold(strings.TrimSpace(k), "kb") {
			return ""
		}
		s = strings.TrimSpace(v)
	}
	if s == "" {
		return lcuDefaultKB
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return ""
		}
	}
	if len(s) < 5 || len(s) > 8 {
		return ""
	}
	return s
}

// lcuProgressPayload: حالة التحديث — من غير أي مسار.
func lcuProgressPayload() map[string]any {
	s := lcuSnapshot()
	out := map[string]any{
		"ok": true, "phase": s.Phase, "kb": s.KB, "pct": s.Pct,
		"got": s.Got, "total": s.Total, "verified": s.Verified,
		"installed": s.Installed, "reboot": s.Reboot, "running": lcuRunning(),
	}
	if s.Why != "" {
		out["why"] = scrubOut(s.Why)
	}
	if s.SpaceNote != "" {
		out["spaceNote"] = s.SpaceNote
	}
	if !s.Started.IsZero() {
		out["started"] = s.Started.UTC().Format(time.RFC3339)
		// 1.4.31: مؤشر انتظار واضح — التحقق والتثبيت بياخدوا وقت من غير نسبة،
		// فالوقت اللي عدّ هو الدليل إنه شغال مش واقف.
		if s.Phase == "verify" || s.Phase == "install" {
			out["elapsed"] = int(time.Since(s.Started).Seconds())
		}
	}
	if !s.Ended.IsZero() {
		out["took"] = int(s.Ended.Sub(s.Started).Seconds())
	}
	return out
}

// stripTags: نص الصف من غير وسوم HTML.
func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
			b.WriteRune(' ')
		case !in:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// unescapeHTML: فك أكواد HTML الشائعة اللي بتظهر في عناوين الكتالوج.
func unescapeHTML(s string) string {
	r := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", "\"", "&#39;", "'", "&nbsp;", " ")
	return r.Replace(s)
}

// ===== 1.4.31: مسار التثبيت الآمن + نداء dism من غير أي تنصيص يدوي =====
//
// ليه: محاولة 1.4.30 رجّعت كود ٨٧ من dism (ERROR_INVALID_PARAMETER)، يعني
// dism رفض شكل الأمر نفسه. السبب المشتبه فيه إن الأمر كان بيتبنى جوه PowerShell
// Start-Process بعلامات تنصيص مكتوبة بإيدنا حوالين مسار الملف، والملف كان في
// مجلد Temp داخل بروفايل المستخدم — ولو اسم المستخدم فيه مسافة، المسار بيتقسم.
// التصحيح: (١) الملف بيتنقل لمسار من غير مسافات، (٢) dism بيتنادى ببارامترات
// منفصلة من غير PowerShell، (٣) فحص قراءة بـdism قبل أي تثبيت — لو الأمر نفسه
// مرفوض، بنوقف قبل ما نلمس أي حاجة، (٤) نص dism الكامل بيتسجل.
//
// 1.4.31 (بعد مراجعة البوابة): اللي بيروح لـdism لازم يبقى هو الملف اللي اتفحص
// بالبصمة — مفيش إعادة استخدام لأي ملف بنفس الحجم من غير مطابقة بصمة. وكمان:
// النسخة الوسيطة بتتمسح بعد النجاح وبعد الفشل، وفيه فحص مساحة قبل التنزيل.

// lastN: آخر n حرف من نص طويل (بالأحرف مش البايت، عشان العربي مايتقطّعش).
func lastN(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n:])
}

// msuSafePath: مكان التثبيت الآمن — ProgramData، من غير مسافات في الطريق.
func msuSafePath(programData, base string) string {
	return filepath.Join(programData, "LaptopToolbox", "updates", base)
}

// lcuPeakNeed: قمّة المساحة اللي التحديث ممكن يستهلكها في نفس اللحظة:
// الملف المنزّل + نسخته في ProgramData + مساحة فك الحزمة في WinSxS
// (dism بيفكّها لضعف حجمها تقريبًا)، وزوّدنا جيجا هامش.
// lcuMinNeed: أقل مساحة يقدر التحديث يبدأ بيها: الحزمة المنزّلة + مساحة فكّها.
func lcuMinNeed(size int64) int64 { return 2*size + (512 << 20) }

// lcuPeakNeed: قمّة الاستهلاك لو كل حاجة موجودة في نفس اللحظة: الحزمة + نسختها
// في ProgramData + مساحة فكّها. ده تحذير مش رفض.
func lcuPeakNeed(size int64) int64 { return 3*size + (512 << 20) }

// lcuSpaceDirs: كل الأماكن اللي التحديث بيكتب فيها على قرص النظام.
func lcuSpaceDirs(downloadPath string) []string {
	dirs := []string{filepath.Dir(downloadPath)}
	if pd := os.Getenv("ProgramData"); pd != "" {
		dirs = append(dirs, filepath.Join(pd, "LaptopToolbox", "updates"))
	}
	return dirs
}

// dismProbeArgs: أمر قراءة بس — بيثبت إن نداء dism نفسه شغال على الجهاز.
func dismProbeArgs() []string { return []string{"/online", "/get-packages"} }

// dismInstallArgs: بارامترات منفصلة، مفيش علامات تنصيص ولا سلسلة واحدة ملزوقة.
func dismInstallArgs(pkg string) []string {
	return []string{"/online", "/add-package", "/packagepath:" + pkg, "/quiet", "/norestart"}
}

// dismRunner: بينفّذ dism ويرجّع كود الخروج والنص اللي طلع منه.
type dismRunner func(args ...string) (int, string)

// hashFunc: بصمة الملف. متغيّرة عشان الاختبارات تشتغل من غير قراية جيجابايت.
type hashFunc func(path string) (string, error)

// msuSHA256: بصمة SHA-256 للملف، مقروء على أجزاء.
func msuSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// dismCodeArabic: تفسير عربي لأكواد dism المعروفة. غير كده: الكود لوحده.
func dismCodeArabic(code int) string {
	switch code {
	case 87:
		return "dism رفض شكل الأمر نفسه (كود 87)"
	case 740:
		return "محتاج صلاحية مدير (كود 740)"
	case 3010, 1641:
		return "اتمم ومحتاج إعادة تشغيل"
	case 50:
		return "dism رفض الحزمة (كود 50): النظام محتاج تحديث Windows (SSU) قبلها. افتح Windows Update، خلّص التحديثات، وبعدها ارجع ثبّت الحزمة."
	}
	return "كود " + itoa(code)
}

// msuCopyTo: بينقل الملف لمساره الآمن، وبيرجّع المسار اللي فعلاً هيتثبّت.
// القاعدة: إعادة الاستخدام مسموحة بس لو بصمة الملف الموجود = بصمة الملف اللي
// اتفحص. أي اختلاف = نسخ جديد من المصدر، وبعد النسخ بنتأكد من البصمة تاني.
// لو المصدر نفسه مش مطابق للبصمة المتفق عليها، بنرفض — مفيش تثبيت لملف مش متأكدين منه.
func msuCopyTo(src, dst, wantSHA string, hash hashFunc) (string, error) {
	if st, err := os.Stat(dst); err == nil && st.Size() > 0 && wantSHA != "" {
		if got, herr := hash(dst); herr == nil && strings.EqualFold(got, wantSHA) {
			return dst, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", errors.New("مقدرتش أجهّز مجلد التثبيت في ProgramData")
	}
	in, err := os.Open(src)
	if err != nil {
		return "", errors.New("مقدرتش أفتح ملف التحديث اللي اتنزّل")
	}
	defer in.Close()
	tmp := dst + ".part"
	outf, err := os.Create(tmp)
	if err != nil {
		return "", errors.New("مقدرتش أكتب نسخة التثبيت في ProgramData")
	}
	if _, err := io.Copy(outf, in); err != nil {
		outf.Close()
		os.Remove(tmp)
		return "", errors.New("النقل لمسار التثبيت ماخلصش")
	}
	if err := outf.Close(); err != nil {
		os.Remove(tmp)
		return "", errors.New("النقل لمسار التثبيت ماخلصش")
	}
	got, herr := hash(tmp)
	if herr != nil {
		os.Remove(tmp)
		return "", errors.New("مقدرتش أتحقق من بصمة نسخة التثبيت")
	}
	if wantSHA == "" || !strings.EqualFold(got, wantSHA) {
		os.Remove(tmp)
		return "", errors.New("نسخة التثبيت مش مطابقة للملف اللي اتفحص، فوقفت")
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return "", errors.New("مقدرتش أثبّت نسخة التثبيت في مكانها")
	}
	return dst, nil
}

// lcuInstallFlow: الفحص، وبعدين مطابقة البصمة، وبعدين التثبيت — والتنظيف في كل
// الحالات. مفيش تثبيت خالص لو الفحص أو البصمة فشلوا.
func lcuInstallFlow(pkg, wantSHA string, hash hashFunc, run dismRunner, cleanup func(string)) (installed, reboot bool, why, dismOut string, probeCode, installCode int) {
	defer func() {
		if cleanup != nil {
			cleanup(pkg)
		}
	}()
	probeCode, dismOut = run(dismProbeArgs()...)
	if probeCode != 0 {
		return false, false, "نداء dism نفسه مرفوض على الجهاز: " + dismCodeArabic(probeCode) + " — فوقفنا قبل أي تثبيت", dismOut, probeCode, -1
	}
	if wantSHA != "" {
		got, herr := hash(pkg)
		if herr != nil || !strings.EqualFold(got, wantSHA) {
			return false, false, "الملف اللي هيتثبّت مش هو اللي اتفحص (البصمة مختلفة) — فوقفنا قبل التثبيت", dismOut, probeCode, -1
		}
	}
	installCode, out2 := run(dismInstallArgs(pkg)...)
	dismOut += "\n--- install ---\n" + out2
	switch installCode {
	case 0:
		return true, false, "", dismOut, probeCode, installCode
	case 3010, 1641:
		return true, true, "", dismOut, probeCode, installCode
	}
	return false, false, "ويندوز رفض تثبيت التحديث: " + dismCodeArabic(installCode), dismOut, probeCode, installCode
}
