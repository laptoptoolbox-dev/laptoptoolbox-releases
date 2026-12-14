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
	"errors"
	"fmt"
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
	want := "(KB" + kb + ")"
	for _, r := range rows {
		t := strings.ToLower(r.Title)
		if !strings.Contains(r.Title, want) {
			continue
		}
		if !strings.Contains(t, "version 22h2") {
			continue
		}
		if !strings.Contains(t, "x64-based") {
			continue
		}
		return r, true
	}
	return catalogRow{}, false
}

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
	lcuHTTPClient  = func() *http.Client { return &http.Client{Timeout: 30 * time.Minute} }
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
func lcuResolve(kb string) (url string, size int64, err error) {
	page, perr := lcuGet(lcuCatalogBase + "/Search.aspx?q=KB" + kb)
	var rows []catalogRow
	if perr == nil {
		rows = parseCatalogRows(page)
	}
	row, ok := pickCatalogRow(rows, kb)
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
		return "", 0, fmt.Errorf("الكتالوج رجّع %d صف في %d بايت، ومفيش صف 22H2 x64 للرقم %s", len(rows), len(page), kb)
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
func lcuDownload(url, path string, total int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", lcuUA)
	resp, err := lcuHTTPClient().Do(req)
	if err != nil {
		return 0, err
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
	for {
		n, rerr := resp.Body.Read(buf)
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
			break
		}
	}
	lcuSet(func(s *lcuState) { s.Got = got })
	if total > 0 && got != total {
		return got, fmt.Errorf("الملف ناقص: نزل %d بايت والمتوقع %d", got, total)
	}
	return got, nil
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
	path := lcuFilePath(kb, catalogRow{UpdateID: filepath.Base(url)})
	got := int64(0)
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
			fail("توقيع ملف التحديث مش توقيع مايكروسوفت صالح، فمش هيتثبّت")
			return
		}
	}
	sum["bytes"] = got
	lcuSet(func(s *lcuState) { s.Verified = true; s.Phase = "install" })
	inst, err := installMSU(path)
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
	if inst.Installed {
		// الملف اللي نزّله البرنامج نفسه بينمسح بعد نجاح التثبيت (مش ملف للمستخدم).
		if err := os.Remove(path); err == nil {
			logEv("lcu-cleanup", map[string]any{"ok": true})
		}
	}
	logEv("lcu-done", map[string]any{"kb": kb, "installed": inst.Installed, "reboot": inst.Reboot, "bytes": got})
	publishResult(c, sum, inst.Installed, inst.Why)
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
	if !s.Started.IsZero() {
		out["started"] = s.Started.UTC().Format(time.RFC3339)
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
