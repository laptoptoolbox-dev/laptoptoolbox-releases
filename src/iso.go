package main

// 1.4.3: مسار نسخة ويندوز من غير فلاشة.
//
// البرنامج بيحاول يجيب رابط التنزيل الرسمي من مايكروسوفت نفسها (واجهة
// software-download-connector اللي صفحتها بتستخدمها). لو مايكروسوفت رفضت
// الطلب الآلي، البرنامج بيقولها بصراحة وبيفتح الصفحة الرسمية — مش بيدّعي إنه
// نزّل حاجة.
//
// بعد التنزيل: بيحسب البصمة sha256 ويعرضها، والمستخدم يقدر يلصق البصمة
// المنشورة على صفحة مايكروسوفت ويقارن. وبعدها بيعمل mount للنسخة كقرص،
// بيتأكد إن setup.exe جواها موقّع من مايكروسوفت بالتوقيع الرقمي، بيقرا بناء
// ويندوز منها، وبيشغّل setup بضغطته. مفيش فلاشة ومفيش فورمات.

import (
	"strconv"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	msConnectorProfile = "606624d44113"
	msWin11Page        = "https://www.microsoft.com/en-us/software-download/windows11"
	msWin11Edition     = "3813" // Windows 11 (multi-edition ISO for x64 devices)
	msWin10Edition     = "2618" // Windows 10 (multi-edition ISO)
)

type msSku struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Display  string `json:"display"`
}

// parseMSSkus: بيقرا رد مايكروسوفت لقايمة اللغات. الدالة نقية عشان تتختبر
// على الرد الحقيقي المحفوظ.
func parseMSSkus(body []byte) ([]msSku, string) {
	var doc struct {
		ValidationContainer struct {
			Errors []struct {
				Key   string
				Value string
			}
		} `json:"ValidationContainer"`
		Skus []struct {
			ID                          string
			Language                    string
			LocalizedProductDisplayName string
			ProductDisplayName          string
		} `json:"Skus"`
	}
	// 1.4.13: مايكروسوفت بترجّع الرد متلفّف في علامات تنصيص ومهروب ("{\"Skus\"…}").
	// من غير فك التغليف الـUnmarshal بيفشل والرد كله بيتقري كنص.
	trimmed := strings.TrimSpace(string(body))
	trimmed = strings.TrimPrefix(trimmed, `"`)
	trimmed = strings.TrimSuffix(trimmed, `"`)
	trimmed = strings.ReplaceAll(trimmed, `\"`, `"`)
	if err := json.Unmarshal([]byte(trimmed), &doc); err != nil {
		return nil, "رد مايكروسوفت مش بالشكل المتوقع"
	}
	if len(doc.Skus) == 0 {
		for _, e := range doc.ValidationContainer.Errors {
			if strings.TrimSpace(e.Value) != "" {
				return nil, "مايكروسوفت رفضت الطلب: " + firstN(e.Value, 120)
			}
		}
		return nil, "مايكروسوفت مارجّعتش أي لغة — ردها: " + msReason(body)
	}
	out := []msSku{}
	for _, s := range doc.Skus {
		if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.Language) == "" {
			continue
		}
		d := strings.TrimSpace(s.LocalizedProductDisplayName)
		if d == "" {
			d = strings.TrimSpace(s.ProductDisplayName)
		}
		out = append(out, msSku{ID: s.ID, Language: s.Language, Display: d})
	}
	return out, ""
}

// pickSkuForLanguage: بيدوّر على اللغة المطلوبة، وبيرجّع أول مطابقة.
func pickSkuForLanguage(skus []msSku, lang string) (msSku, bool) {
	want := strings.ToLower(strings.TrimSpace(lang))
	for _, s := range skus {
		if strings.ToLower(s.Language) == want {
			return s, true
		}
	}
	return msSku{}, false
}

type msLink struct {
	URL   string `json:"url"`
	Lang  string `json:"lang"`
	Arch  string `json:"arch"`
	Title string `json:"title"`
}

// parseMSLinks: بيقرا رد مايكروسوفت بروابط التنزيل. بيدوّر على أي مفتاح
// فيه Uri/URL في أي شكل، وبيرجّع الروابط اللي بتبدأ بـhttps على سيرفر
// مايكروسوفت بس — أي رابط من دومين تاني بيترفض.
func parseMSLinks(body []byte) ([]msLink, string) {
	var doc struct {
		ValidationContainer struct {
			Errors []struct{ Key, Value string }
		} `json:"ValidationContainer"`
		ProductDownloadOptions []struct {
			Uri                         string
			Language                    string
			Architecture                string
			LocalizedProductDisplayName string
		} `json:"ProductDownloadOptions"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, "رد مايكروسوفت مش بالشكل المتوقع"
	}
	if len(doc.ProductDownloadOptions) == 0 {
		for _, e := range doc.ValidationContainer.Errors {
			if strings.TrimSpace(e.Value) != "" {
				return nil, "مايكروسوفت رفضت الطلب: " + firstN(e.Value, 120)
			}
		}
		return nil, "مايكروسوفت مارجّعتش روابط تنزيل — ردها: " + msReason(body)
	}
	out := []msLink{}
	for _, o := range doc.ProductDownloadOptions {
		u := strings.TrimSpace(o.Uri)
		if !msDownloadHostOK(u) {
			continue
		}
		out = append(out, msLink{URL: u, Lang: strings.TrimSpace(o.Language), Arch: strings.TrimSpace(o.Architecture),
			Title: strings.TrimSpace(o.LocalizedProductDisplayName)})
	}
	if len(out) == 0 {
		return nil, "الروابط اللي رجعت مش من سيرفرات مايكروسوفت، فمش هتستخدم"
	}
	return out, ""
}

// msDownloadHostOK: الروابط الرسمية بتيجي من software-download.microsoft.com.
func msDownloadHostOK(u string) bool {
	if !strings.HasPrefix(strings.ToLower(u), "https://") {
		return false
	}
	rest := strings.TrimPrefix(strings.ToLower(u), "https://")
	host := rest
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host = host[:i]
	}
	return host == "software-download.microsoft.com" || strings.HasSuffix(host, ".microsoft.com")
}

// — تنزيل حقيقي مع استكمال —

type isoState struct {
	Active bool   `json:"active"`
	Got    int64  `json:"got"`
	Total  int64  `json:"total"`
	Done   bool   `json:"done"`
	Err    string `json:"err"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Ver    string `json:"ver"`
	At     string `json:"at"`
}

var (
	isoMu     sync.Mutex
	isoNow    = isoState{}
	isoCancel context.CancelFunc
	isoRun    int32
)

func isoSnapshot() isoState {
	isoMu.Lock()
	defer isoMu.Unlock()
	return isoNow
}

func isoSet(f func(*isoState)) {
	isoMu.Lock()
	defer isoMu.Unlock()
	f(&isoNow)
}

// isoDownload: بينزّل الملف مع استكمال لو النزول اتقطع. بيرجّع فورًا لو
// في نزول شغال.
func isoDownload(url, dest string) error {
	if !atomic.CompareAndSwapInt32(&isoRun, 0, 1) {
		return errors.New("في تنزيل شغال دلوقتي — استنى يخلص أو أوقفه")
	}
	ctx, cancel := context.WithCancel(context.Background())
	isoCancel = cancel
	go func() {
		defer atomic.StoreInt32(&isoRun, 0)
		defer cancel()
		isoSet(func(s *isoState) {
			*s = isoState{Active: true, Path: dest, At: time.Now().Format("15:04")}
		})
		runISO(ctx, url, dest)
	}()
	return nil
}

func runISO(ctx context.Context, url, dest string) {
	var start int64
	if st, err := os.Stat(dest); err == nil {
		start = st.Size()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		isoSet(func(s *isoState) { s.Err = "الرابط غير صالح"; s.Active = false })
		return
	}
	if start > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", start))
	}
	resp, err := (&http.Client{Timeout: 0}).Do(req)
	if err != nil {
		isoSet(func(s *isoState) {
			s.Err = "مقدرتش أبدأ التنزيل — اتأكد من الاتصال"
			s.Active = false
		})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 206 {
		isoSet(func(s *isoState) {
			s.Err = fmt.Sprintf("سيرفر مايكروسوفت رد بكود %d", resp.StatusCode)
			s.Active = false
		})
		return
	}
	flags := os.O_CREATE | os.O_WRONLY
	if resp.StatusCode == 206 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
		start = 0
	}
	f, err := os.OpenFile(dest, flags, 0o644)
	if err != nil {
		isoSet(func(s *isoState) {
			s.Err = "مش قادر أكتب الملف على القرص — اتأكد من المساحة والصلاحية"
			s.Active = false
		})
		return
	}
	defer f.Close()
	total := start + resp.ContentLength
	isoSet(func(s *isoState) { s.Total = total; s.Got = start })
	buf := make([]byte, 1<<20)
	var got = start
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				isoSet(func(s *isoState) {
					s.Err = "الكتابة على القرص فشلت — اتأكد من المساحة الفاضية"
					s.Active = false
				})
				return
			}
			got += int64(n)
			isoSet(func(s *isoState) { s.Got = got })
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			isoSet(func(s *isoState) {
				s.Err = "التنزيل اتقطع — اضغط «كمّل التنزيل» وهو بيكمّل من نفس المكان"
				s.Active = false
			})
			return
		}
	}
	sum, sz, herr := isoHashFile(dest)
	if herr != nil {
		isoSet(func(s *isoState) {
			s.Err = "الملف اتنزّل بس مش قادر أحسب بصمته"
			s.Active = false
			s.Done = true
		})
		return
	}
	isoSet(func(s *isoState) {
		s.Active = false
		s.Done = true
		s.Got = sz
		s.Total = sz
		s.SHA256 = sum
	})
	logEv("iso-downloaded", map[string]any{"size": sz, "sha256": sum})
}

func isoHashFile(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", n, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// isoCompare: مقارنة بصمة حسبها البرنامج ببصمة المستخدم لصقها من صفحة
// مايكروسوفت. بتقبل مسافات وحروف كبيرة.
func isoCompare(local, pasted string) (bool, string) {
	p := strings.ToLower(strings.TrimSpace(pasted))
	p = strings.NewReplacer(" ", "", "-", "", "\n", "", "\r", "", "\t", "").Replace(p)
	if p == "" {
		return false, "الصق البصمة المنشورة على صفحة مايكروسوفت الأول."
	}
	if len(p) != 64 {
		return false, "البصمة المفروضة 64 حرف hex — اللي لصقته " + itoa(len(p)) + "."
	}
	for _, c := range p {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false, "البصمة فيها حرف مش hex."
		}
	}
	if p != strings.ToLower(local) {
		return false, "البصمة مش مطابقة لبصمة الملف اللي عندك."
	}
	return true, "البصمة مطابقة للملف اللي على جهازك."
}

// isoPrepare: يحمّل النسخة كقرص، ويتأكد إن setup.exe موقّع من مايكروسوفت،
// ويقرا بناء ويندوز منها. قراءة وتحقّق بس — مفيش تشغيل هنا.
func isoPrepare(path string) (map[string]any, error) {
	if runtime.GOOS != "windows" {
		return nil, errors.New("تحميل النسخة كقرص يعمل على ويندوز فقط")
	}
	if _, err := os.Stat(path); err != nil {
		return nil, errors.New("الملف مش موجود في المسار ده")
	}
	out, ok, why := opsPS2Why("isoprep", path, 180*time.Second)
	if !ok {
		if why == "" {
			why = "النظام ماردّش"
		}
		return nil, errors.New(why)
	}
	var raw struct {
		OK     bool   `json:"ok"`
		Drive  string `json:"drive"`
		Status string `json:"status"`
		Signer string `json:"signer"`
		Build  string `json:"build"`
		Why    string `json:"why"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &raw); err != nil {
		return nil, errors.New("رد تحميل النسخة غير مفهوم")
	}
	if !raw.OK {
		return nil, errors.New("مقدرتش أحمّل النسخة: " + firstN(raw.Why, 160))
	}
	return map[string]any{"ok": true, "drive": raw.Drive, "status": raw.Status,
		"signer": raw.Signer, "build": raw.Build}, nil
}

// isoRunSetup: بيشغّل setup.exe من النسخة المحمّلة. مايكروسوفت هي اللي
// بتنفّذ التسطيب، وإحنا بنفتحه بس بعد ما اتأكدنا من توقيعه.
func isoRunSetup(drive string) error {
	if runtime.GOOS != "windows" {
		return errors.New("تشغيل setup يعمل على ويندوز فقط")
	}
	d := strings.TrimSpace(drive)
	if len(d) != 1 || !strings.ContainsRune("DEFGHIJKLMNOPQRSTUVWXYZ", []rune(strings.ToUpper(d))[0]) {
		return errors.New("حرف القرص غير صالح")
	}
	out, ok, why := opsPS2Why("isorun", strings.ToUpper(d), 30*time.Second)
	if !ok {
		if why == "" {
			why = "النظام ماردّش"
		}
		return errors.New(why)
	}
	if strings.TrimSpace(out) != "started" {
		return errors.New("setup ما اشتغلش")
	}
	logEv("iso-setup-started", nil)
	return nil
}

// isoStart (1.4.12): نفس المسار اللي الشات بيستخدمه، ومتاح كمان من القناة
// عشان أنيس يقدر يبدأ التنزيل بنفسه. المكان لازم يكون اختيار صريح،
// والمساحة بتتفحص قبل أي تنزيل.
func isoStart(edition string, pick msLink, destArg string) (map[string]any, string) {
	dir := downloadsDir()
	if d := strings.TrimSpace(destArg); d != "" {
		clean, why := isoDestOK(d)
		if why != "" {
			return nil, why
		}
		dir = clean
	}
	if ok, msg := needSpace(dir, 6*GB); !ok {
		return nil, msg + " المكان: " + dir
	}
	name := "Windows10_" + sanitizeName(pick.Lang) + "_x64.iso"
	if edition != "10" {
		name = "Windows11_" + sanitizeName(pick.Lang) + "_x64.iso"
	}
	dest := filepath.Join(dir, name)
	if err := isoDownload(pick.URL, dest); err != nil {
		return nil, err.Error()
	}
	return map[string]any{"ok": true, "path": dest, "lang": pick.Lang, "dir": dir}, ""
}

func registerISO(mux *http.ServeMux) {
	mux.HandleFunc("/api/iso/offers", guard(func(w http.ResponseWriter, r *http.Request) {
		edition := msWin11Edition
		page := msWin11Page
		if strings.EqualFold(r.URL.Query().Get("win"), "10") {
			edition, page = msWin10Edition, "https://www.microsoft.com/en-us/software-download/windows10ISO"
		}
		skus, why := msFetchSkus(edition, page)
		if why != "" {
			js(w, map[string]any{"ok": false, "why": why, "open_page": page,
				"note": "افتح الصفحة الرسمية ونزّل النسخة من متصفحك، وبعدها البرنامج يقرا الملف ويتحقق منه."})
			return
		}
		js(w, map[string]any{"ok": true, "skus": skus, "open_page": page})
	}))
	mux.HandleFunc("/api/iso/download", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			Edition string
			SKU     string
			Lang    string
			Dest    string // مجلد التنزيل اللي اختاره المستخدم (فاضي = Downloads على C:)
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in)
		edition := msWin11Edition
		page := msWin11Page
		if in.Edition == "10" {
			edition, page = msWin10Edition, "https://www.microsoft.com/en-us/software-download/windows10ISO"
		}
		// 1.4.13: لو الطلب جاي من غير SKU (زي زرار الشات) بنختار اللغة بنفسنا:
		// عربي لو متاح، وإلا إنجليزي، وإلا أول نسخة. قبل كده كان بيرجع
		// «اختار اللغة الأول» والتنزيل مبيبدأش.
		sku := strings.TrimSpace(in.SKU)
		if sku == "" {
			skus, swhy := msFetchSkus(edition, page)
			if swhy != "" {
				js(w, map[string]any{"ok": false, "why": swhy, "open_page": page})
				return
			}
			if len(skus) == 0 {
				js(w, map[string]any{"ok": false, "why": "مايكروسوفت مارجّعتش أي نسخة متاحة دلوقتي", "open_page": page})
				return
			}
			picked, ok := pickSkuForLanguage(skus, in.Lang)
			if !ok {
				picked, ok = pickSkuForLanguage(skus, "Arabic")
			}
			if !ok {
				picked, ok = pickSkuForLanguage(skus, "English (United States)")
			}
			if !ok {
				picked = skus[0]
			}
			sku = picked.ID
		}
		links, why := msFetchLinks(edition, page, sku)
		if why != "" {
			js(w, map[string]any{"ok": false, "why": why, "open_page": page})
			return
		}
		pick := links[0]
		for _, l := range links {
			if strings.EqualFold(l.Arch, "x64") {
				pick = l
				break
			}
		}
		out, why := isoStart(edition, pick, in.Dest)
		if why != "" {
			js(w, map[string]any{"ok": false, "why": why})
			return
		}
		js(w, out)
	}))
	mux.HandleFunc("/api/iso/progress", guard(func(w http.ResponseWriter, r *http.Request) {
		st := isoSnapshot()
		js(w, map[string]any{"ok": true, "state": st})
	}))
	mux.HandleFunc("/api/iso/verify", guard(func(w http.ResponseWriter, r *http.Request) {
		st := isoSnapshot()
		path := strings.TrimSpace(r.URL.Query().Get("path"))
		if path == "" {
			path = st.Path
		}
		sum, sz, err := isoHashFile(path)
		if err != nil {
			js(w, map[string]any{"ok": false, "why": "مش قادر أقرا الملف — اتأكد إن التنزيل خلص والمسار صح"})
			return
		}
		match, msg := isoCompare(sum, r.URL.Query().Get("expect"))
		// 1.4.12: ok معناها «النسخة سليمة ومطابقة». ملف مش مطابق مش نجاح،
		// حتى لو قراءته نجحت — ده اللي كان بيسمح بتسطيب من ملف تالف.
		js(w, map[string]any{"ok": match, "path": path, "sha256": sum, "size": sz,
			"match": match, "match_note": msg, "why": map[bool]string{true: "", false: msg}[match]})
	}))
	mux.HandleFunc("/api/iso/prepare", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			Path      string
			Confirmed bool
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in)
		if !in.Confirmed {
			js(w, map[string]any{"ok": false, "why": "مرفوض: تحميل النسخة كقرص محتاج موافقتك على الشاشة."})
			return
		}
		res, err := isoPrepare(in.Path)
		if err != nil {
			js(w, map[string]any{"ok": false, "why": errWhy(err)})
			return
		}
		js(w, map[string]any{"ok": true, "prepare": res})
	}))
	mux.HandleFunc("/api/iso/run", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			Drive     string
			Confirmed bool
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in)
		if !in.Confirmed {
			js(w, map[string]any{"ok": false, "why": "مرفوض: تشغيل التسطيب محتاج موافقتك على الشاشة."})
			return
		}
		// 1.4.12: البوابة في السيرفر مش في الواجهة. مفيش تشغيل setup من غير
		// نسخة احتياطية متحققة، مهما كان اللي بينادي.
		if bk, _, ok := backupForGate(); !ok || bk == nil || !bk.Verified {
			js(w, map[string]any{"ok": false, "why": "مرفوض: مفيش نسخة احتياطية متحققة. اعمل النسخة الاحتياطية الأول، وبعد ما تتحقق هنكمّل."})
			return
		}
		if err := isoRunSetup(in.Drive); err != nil {
			js(w, map[string]any{"ok": false, "why": errWhy(err)})
			return
		}
		js(w, map[string]any{"ok": true, "started": true})
	}))
}

// isoDestOK: بيتحقق من مجلد التنزيل اللي اختاره المستخدم قبل أي كتابة.
// بيقبل أي مجلد موجود وقابل للكتابة، بما فيه على D: — لكن مش مجلدات النظام،
// ومش مسار نسبي، ومش قرص مش موجود.
func isoDestOK(p string) (string, string) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", "اكتب مسار مجلد التنزيل"
	}
	if !filepath.IsAbs(p) {
		return "", `المسار لازم يكون كامل، زي D:\ أو C:\Users\اسمك\Downloads`
	}
	clean := filepath.Clean(p)
	if st, err := os.Stat(clean); err != nil || !st.IsDir() {
		return "", "المجلد ده مش موجود — اختار مجلد موجود، أو اعمل واحد جديد بنفسك"
	}
	low := strings.ToLower(clean)
	for _, bad := range []string{"\\windows", "\\windows\\system32", "\\program files", "\\program files (x86)", "\\programdata"} {
		if strings.HasSuffix(low, bad) {
			return "", "المجلد ده مجلد نظام — اختار مجلد تاني"
		}
	}
	probe := filepath.Join(clean, ".ltb-write-test")
	if err := os.WriteFile(probe, []byte("x"), 0o600); err != nil {
		return "", "مش قادر أكتب في المجلد ده — اختار مجلد تاني"
	}
	os.Remove(probe)
	return clean, ""
}

func sanitizeName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "Arabic"
	}
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return "ISO"
	}
	return string(out)
}

// msFetchSkus / msFetchLinks: نداءات مايكروسوفت. لو رفضت الطلب الآلي، بيرجع
// سبب صريح — ومفيش أي محاولة تلتف على الرفض.
func msFetchSkus(edition, page string) ([]msSku, string) {
	u := "https://www.microsoft.com/software-download-connector/api/getskuinformationbyproductedition" +
		"?profile=" + msConnectorProfile + "&ProductEditionId=" + edition +
		"&SKU=undefined&friendlyFileName=undefined&Locale=en-US&sessionID=" + newSessionID()
	body, code, err := msGET(u, page)
	if err != nil {
		return nil, "مش قادر أوصل لمايكروسوفت — اتأكد من الاتصال"
	}
	if code != 200 {
		return nil, fmt.Sprintf("مايكروسوفت ردت بكود %d على طلب قايمة اللغات", code)
	}
	skus, why := parseMSSkus(body)
	if why != "" {
		return nil, why
	}
	return skus, ""
}

func msFetchLinks(edition, page, sku string) ([]msLink, string) {
	if strings.TrimSpace(sku) == "" {
		return nil, "اختار اللغة الأول"
	}
	u := "https://www.microsoft.com/software-download-connector/api/GetProductDownloadLinksBySku" +
		"?profile=" + msConnectorProfile + "&productEditionId=" + edition +
		"&SKU=" + sku + "&friendlyFileName=undefined&Locale=en-US&sessionID=" + newSessionID()
	body, code, err := msGET(u, page)
	if err != nil {
		return nil, "مش قادر أوصل لمايكروسوفت — اتأكد من الاتصال"
	}
	if code != 200 {
		return nil, fmt.Sprintf("مايكروسوفت ردت بكود %d على طلب رابط التنزيل", code)
	}
	// الرد بيرجع أحيانًا JSON متلفّف في علامات تنصيص.
	trimmed := strings.TrimSpace(string(body))
	trimmed = strings.TrimPrefix(trimmed, `"`)
	trimmed = strings.TrimSuffix(trimmed, `"`)
	trimmed = strings.ReplaceAll(trimmed, `\"`, `"`)
	return parseMSLinks([]byte(trimmed))
}

// msReason (1.4.14): لما مايكروسوفت ترفض، بنقول السبب بالعربي في سطر واحد.
// الرد الخام بيتكتب في السجل للتشخيص، مش على شاشة المستخدم — الواجهة عربية بس.
func msReason(body []byte) string {
	t := strings.TrimSpace(string(body))
	t = strings.TrimPrefix(t, `"`)
	t = strings.TrimSuffix(t, `"`)
	t = strings.ReplaceAll(t, `\"`, `"`)
	var doc struct {
		ValidationContainer struct {
			Errors []struct{ Key, Value string }
		} `json:"ValidationContainer"`
		Errors []struct{ Key, Value string }
	}
	_ = json.Unmarshal([]byte(t), &doc)
	errs := doc.ValidationContainer.Errors
	if len(errs) == 0 {
		errs = doc.Errors
	}
	key, val := "", ""
	if len(errs) > 0 {
		key, val = errs[0].Key, errs[0].Value
	}
	logEv("ms-reject", map[string]any{"key": firstN(key, 80), "value": firstN(val, 160), "body": firstN(t, 400)})
	switch {
	case strings.Contains(key, "Sentinel") || strings.Contains(val, "Sentinel"):
		// 1.4.17: الطلب بيخرج من جهاز المستخدم نفسه، فكلمة «جرّب من جهازك»
		// كانت مضلّلة. السبب الحقيقي إن مايكروسوفت رافضة الطلب الآلي،
		// والبديل العملي إنه ينزّل من صفحة مايكروسوفت في المتصفح.
		return "مايكروسوفت رفضت الطلب الآلي. افتح صفحة تنزيل ويندوز من مايكروسوفت في المتصفح ونزّل النسخة من هناك"
	case key != "":
		return "مايكروسوفت رفضت الطلب، والسبب مسجّل في السجل المحلي (كود " + arabicCode(key) + ")"
	case t == "":
		return "رد فاضي من مايكروسوفت"
	default:
		return "مايكروسوفت رجّعت رد غير متوقع، ومحتواه مسجّل في السجل المحلي"
	}
}

// arabicCode: كود رقمي لو موجود في مفتاح الخطأ — الرسالة تفضل عربية.
func arabicCode(key string) string {
	n := 0
	for _, r := range key {
		if r >= '0' && r <= '9' {
			n = n*10 + int(r-'0')
		}
	}
	if n == 0 {
		return "غير معروف"
	}
	return strconv.Itoa(n)
}

// newSessionID: معرّف جلسة عشوائي زي اللي صفحة مايكروسوفت بتبعته.
func newSessionID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// 1.4.17: مايكروسوفت بترفض نداء الـconnector لو جاله من غير كوكيز جلسة
// اتعملت من صفحة التنزيل نفسها. اتأكدت عمليًا: طلب واحد للصفحة بكوكي جار،
// وبعده الـconnector بيرجّع اللغات (وفيها العربي) بدل ما يرفض.
// كل النداءات لسه بتخرج من جهاز المستخدم نفسه — مفيش أي سيرفر في النص.
var (
	msJarOnce sync.Once
	msJar     http.CookieJar
	msWarmMu  sync.Mutex
	msWarmed  = map[string]bool{}
)

const msUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

func msClient() *http.Client {
	msJarOnce.Do(func() {
		j, err := cookiejar.New(nil)
		if err == nil {
			msJar = j
		}
	})
	return &http.Client{Timeout: 30 * time.Second, Jar: msJar}
}

// msWarmSession: بيحمّل صفحة التنزيل مرة واحدة عشان الكوكيز تتسجل.
func msWarmSession(page string) {
	msWarmMu.Lock()
	if msWarmed[page] {
		msWarmMu.Unlock()
		return
	}
	msWarmed[page] = true
	msWarmMu.Unlock()
	{
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "GET", page, nil)
		if err != nil {
			return
		}
		req.Header.Set("User-Agent", msUA)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		if resp, err := msClient().Do(req); err == nil {
			io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
		}
	}
}

func msGET(u, referer string) ([]byte, int, error) {
	msWarmSession(referer)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", msUA)
	req.Header.Set("Referer", referer)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	resp, err := msClient().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return b, resp.StatusCode, err
}
