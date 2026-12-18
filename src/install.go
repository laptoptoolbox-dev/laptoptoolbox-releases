package main

// تبويب «تسطيب ويندوز»: فحص الجهاز، تجهيز الخطوات، وتنزيل أداة مايكروسوفت الرسمية.
// مفيش أي حساب، ومفيش أي حاجة بتترفع على النت. التنزيل من سيرفرات مايكروسوفت بس.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	isoPageWin11 = "https://www.microsoft.com/software-download/windows11"
	isoPageWin10 = "https://www.microsoft.com/software-download/windows10ISO"
	// روابط مايكروسوفت الرسمية المختصرة لأداة إنشاء الوسائط (اتأكدت إنها بتوصّل لملف من download.microsoft.com)
	mctLink11 = "https://go.microsoft.com/fwlink/?linkid=2156295"
	mctLink10 = "https://go.microsoft.com/fwlink/?linkid=691209"
)

type dlState struct {
	Active bool   `json:"active"`
	Ver    string `json:"ver"`
	Got    int64  `json:"got"`
	Total  int64  `json:"total"`
	Done   bool   `json:"done"`
	Err    string `json:"err"`
	Path   string `json:"path"`
	Sig    string `json:"sig"`
	Signer string `json:"signer"`
}

var (
	dlMu sync.Mutex
	dl   = dlState{}
)

func downloadsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	d := filepath.Join(home, "Downloads")
	if st, err := os.Stat(d); err == nil && st.IsDir() {
		return d
	}
	return home
}

// allowedOpenHosts: النطاقات المسموح بفتحها في المتصفح من البرنامج. القائمة
// ثابتة في الكود، مش جاية من أي ريكوست.
var allowedOpenHosts = []string{"microsoft.com", "aka.ms", "support.microsoft.com"}

// safeExternalURL: https بس، ونطاق من القائمة (أو نطاق فرعي منه). أي حاجة تانية
// بترجع false — يعني مفيش file:// ولا http:// ولا مسار محلي يتفتح.
func safeExternalURL(u string) bool {
	p, err := neturl.Parse(u)
	if err != nil || p.Scheme != "https" || p.Host == "" {
		return false
	}
	host := strings.ToLower(p.Hostname())
	for _, d := range allowedOpenHosts {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

func openExternal(url string) {
	// 1.3.27: أي عنوان مش https على نطاق مسموح بيترفض ويتسجل، ومش بيتفتح.
	if !safeExternalURL(url) {
		logEv("open-external-rejected", map[string]any{"url": firstN(url, 120)})
		return
	}
	if runtime.GOOS == "windows" {
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
		return
	}
	exec.Command("xdg-open", url).Start()
}

// أقراص ISO موجودة في مجلد التنزيلات (قراءة أسماء وأحجام بس)
func isoFiles() []map[string]any {
	out := []map[string]any{}
	d := downloadsDir()
	if d == "" {
		return out
	}
	ents, err := os.ReadDir(d)
	if err != nil {
		return out
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".iso") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, map[string]any{"name": e.Name(), "bytes": info.Size(), "at": info.ModTime().Format("2006-01-02 15:04"), "path": filepath.Join(d, e.Name())})
	}
	return out
}

func gb(b float64) string { return fmt.Sprintf("%.1f جيجابايت", b/GB) }

func stepsFor(d map[string]any) []string {
	L := []string{}
	if d == nil {
		return []string{"لم أستطع قراءة معلومات الجهاز. جرّب الزر مرة أخرى، وإن بقي فارغًا فأرسل رسالة الخطأ أعلاه."}
	}
	fw := strings.ToLower(fmt.Sprint(d["Firmware"]))
	ram := num(d, "RAM") / GB
	free := num(d, "Free") / GB
	L = append(L, "الجهاز: "+fmt.Sprint(d["Caption"])+" (بناء "+fmt.Sprint(d["Build"])+") · "+fmt.Sprint(d["Arch"]))
	L = append(L, fmt.Sprintf("الذاكرة: %.0f جيجابايت · المساحة الفارغة على C: %.1f جيجابايتبايت", ram, free))
	if fw == "uefi" || strings.Contains(fw, "uefi") {
		L = append(L, "نظام الإقلاع: UEFI (وهو ما يحتاجه ويندوز 11)")
	} else if fw != "" {
		L = append(L, "نظام الإقلاع: "+fmt.Sprint(d["Firmware"])+" (الجهاز يقلع بالنظام القديم. وإن كنت ستثبّت ويندوز 11 فيلزم تحويل UEFI من البيوس أو اختيار التثبيت بالطريقة المتوافقة)")
	}
	// تحذيرات
	if free < 20 {
		L = append(L, "⚠ المساحة الفارغة أقل من 20 جيجابايت. أفرغ مساحة أولًا (تبويب «تنظيف» و«المساحة») وإلا فشل التثبيت.")
	}
	if v := strings.TrimSpace(fmt.Sprint(d["Tpm"])); v != "" && v != "<nil>" && v != "null" {
		L = append(L, "TPM: "+v)
		if !strings.HasPrefix(v, "2") {
			L = append(L, "⚠ TPM ليس 2.0. وويندوز 11 يحتاجه (يمكن تفعيله من البيوس إن كان الجهاز يدعمه).")
		}
	} else {
		L = append(L, "TPM: غير مقروء. إن كنت ستثبّت ويندوز 11 فتأكد من إعداد TPM في البيوس (PTT أو fTPM).")
	}
	if sb, ok := d["SecureBoot"].(float64); ok {
		if sb == 1 {
			L = append(L, "Secure Boot: مفعّل")
		} else {
			L = append(L, "Secure Boot: مغلق (مطلوب لويندوز 11، يُفعَّل من البيوس)")
		}
	}
	if usb, ok := d["Usb"].([]any); ok {
		if len(usb) == 0 {
			L = append(L, "فلاشة USB: غير موجودة. وصّل فلاشة 8 جيجابايت أو أكثر (ستُمسح بالكامل) قبل تجهيز الوسيط.")
		} else {
			L = append(L, fmt.Sprintf("فلاشة USB: موجودة (%d)", len(usb)))
		}
	}
	L = append(L, "")
	L = append(L, "الخطوات:")
	L = append(L, "1) خُذ نسخة من ملفاتك المهمة على قرص خارجي. فالتثبيت يمسح كل شيء على C: إن اخترت «مخصص/تنسيق».")
	L = append(L, "2) إن كان BitLocker مفعّلًا فاحفظ مفتاح الاسترجاع أولًا (حساب مايكروسوفت أو ملف)، فبدونه تضيع البيانات.")
	L = append(L, "3) نزّل أداة إنشاء الوسائط الرسمية من هنا (زر «نزّل أداة مايكروسوفت»). بلا حسابات ولا تسجيل.")
	L = append(L, "4) شغّل الأداة، واختر «إنشاء وسيط (فلاشة/DVD)»، واختر الفلاشة. فالأداة تنزّل ويندوز الرسمي بنفسها.")
	L = append(L, "5) اترك الفلاشة في الجهاز وأعد التشغيل، وادخل إلى قائمة الإقلاع (F12 أو F9 أو Esc حسب الجهاز) واختر الفلاشة.")
	L = append(L, "6) في التثبيت: «تثبيت مخصص» إن أردت مسح كل شيء، أو «ترقية» إن أردت الإبقاء على ملفاتك.")
	L = append(L, "7) بعد التثبيت: عرّف الشبكة، وشغّل «تحديثات وفحص» من التبويب الثاني لأجل التعريفات.")
	L = append(L, "")
	L = append(L, "ملحوظة: ملف الـISO المباشر من صفحة مايكروسوفت محمي بفحص ضد الروبوتات، فيُفتح في المتصفح (زر «افتح صفحة الـISO») ويُكمل تنزيلًا عاديًا. والأداة الرسمية أسهل لأنها تنزّل بنفسها.")
	return L
}

func registerInstall(mux *http.ServeMux) {
	mux.HandleFunc("/api/install/check", guard(func(w http.ResponseWriter, r *http.Request) {
		logEv("install-check", nil)
		data, errText := probeInstall(nil)
		js(w, map[string]any{"ok": errText == "", "err": errText, "data": data, "iso": isoFiles(), "steps": stepsFor(data), "downloads": downloadsDir()})
	}))

	mux.HandleFunc("/api/install/tool", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Ver string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&in)
		if in.Ver != "10" {
			in.Ver = "11"
		}
		if err := startToolDownload(in.Ver); err != nil {
			js(w, map[string]any{"ok": false, "reason": errWhy(err)})
			return
		}
		js(w, map[string]any{"ok": true})
	}))

	mux.HandleFunc("/api/install/toolstatus", guard(func(w http.ResponseWriter, r *http.Request) {
		dlMu.Lock()
		st := dl
		dlMu.Unlock()
		js(w, st)
	}))

	mux.HandleFunc("/api/install/openpage", guard(func(w http.ResponseWriter, r *http.Request) {
		ver := r.URL.Query().Get("ver")
		u := isoPageWin11
		if ver == "10" {
			u = isoPageWin10
		}
		openExternal(u)
		logEv("install-openpage", map[string]any{"url": u})
		js(w, map[string]any{"ok": true, "url": u})
	}))

	// تقرير التوافق وترشيح النسخة — قراءة بس، من غير أي تغيير في الجهاز.
	mux.HandleFunc("/api/install/advice", guard(func(w http.ResponseWriter, r *http.Request) {
		logEv("install-advice", nil)
		js(w, collectInstallAdvice())
	}))

	mux.HandleFunc("/api/install/iso", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"iso": isoFiles(), "downloads": downloadsDir()})
	}))

	mux.HandleFunc("/install-steps.txt", guard(func(w http.ResponseWriter, r *http.Request) {
		data, _ := probeInstall(nil)
		txt := "\ufeff" + strings.Join(stepsFor(data), "\r\n") + "\r\n"
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=windows-install-steps.txt")
		w.Write([]byte(txt))
	}))
}

func startToolDownload(ver string) error {
	dlMu.Lock()
	if dl.Active {
		dlMu.Unlock()
		return fmt.Errorf("هناك تنزيل جارٍ بالفعل")
	}
	link := mctLink11
	if ver == "10" {
		link = mctLink10
	}
	dl = dlState{Active: true, Ver: ver}
	dlMu.Unlock()
	logEv("install-tool-start", map[string]any{"ver": ver})
	go func() {
		err := downloadMCT(link, ver)
		dlMu.Lock()
		dl.Active = false
		if err != nil {
			dl.Err = err.Error()
			dl.Done = false
		}
		st := dl
		dlMu.Unlock()
		if err != nil {
			logEv("install-tool-failed", map[string]any{"err": err.Error()})
			return
		}
		// فحص التوقيع الرقمي إلزامي: الملف مش بيتقبل غير لو موقّع من مايكروسوفت
		if runtime.GOOS != "windows" {
			dlMu.Lock()
			dl.Sig = "(الفحص متاح على ويندوز فقط)"
			dlMu.Unlock()
			logEv("install-tool-done", map[string]any{"path": st.Path, "bytes": st.Got, "verified": false})
			return
		}
		out, ok := runPS2("sig", st.Path, 40*time.Second)
		verified := false
		status, signer := "", ""
		if ok {
			if v, ok2 := parseJSON(out).(map[string]any); ok2 {
				status, signer = fmt.Sprint(v["Status"]), fmt.Sprint(v["Signer"])
			}
		}
		verified = status == "Valid" && strings.Contains(strings.ToLower(signer), "microsoft")
		dlMu.Lock()
		dl.Sig, dl.Signer = status, signer
		if !verified {
			dl.Done = false
			dl.Err = "التوقيع الرقمي غير سليم أو ليس من مايكروسوفت (الحالة: " + status + "). حُذف الملف."
			dl.Path = ""
		}
		dlMu.Unlock()
		if !verified {
			os.Remove(st.Path)
			logEv("install-tool-rejected", map[string]any{"status": status, "signer": signer})
			return
		}
		logEv("install-tool-done", map[string]any{"path": st.Path, "bytes": st.Got})
	}()
	return nil
}

func downloadMCT(link, ver string) error {
	dir := downloadsDir()
	if dir == "" {
		return fmt.Errorf("لم أجد مجلد التنزيلات")
	}
	req, err := http.NewRequest("GET", link, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	client := &http.Client{Timeout: 45 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("الاتصال بمايكروسوفت فشل: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("أرجعت مايكروسوفت كود %d", resp.StatusCode)
	}
	if resp.ContentLength > 0 {
		if ok, msg := needSpace(dir, resp.ContentLength+50*MB); !ok {
			return fmt.Errorf("%s", msg)
		}
	}
	// تحقق عقلاني: أداة مايكروسوفت بين 10 و300 ميجا. أي حاجة بره كده مش طبيعية.
	if resp.ContentLength > 0 && (resp.ContentLength < 10*MB || resp.ContentLength > 300*MB) {
		return fmt.Errorf("حجم الملف غير متوقع (%d بايت)، فتوقف التنزيل", resp.ContentLength)
	}
	name := "MediaCreationTool.exe"
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		for _, part := range strings.Split(cd, ";") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(strings.ToLower(part), "filename=") {
				n := strings.Trim(part[len("filename="):], "\" ")
				if strings.HasSuffix(strings.ToLower(n), ".exe") && !strings.ContainsAny(n, "\\/:*?\"<>|") {
					name = n
				}
				break
			}
		}
	}
	final := filepath.Join(dir, name)
	tmp := final + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("لم أستطع الكتابة في مجلد التنزيلات: %v", err)
	}
	dlMu.Lock()
	dl.Total = resp.ContentLength
	dl.Path = final
	dlMu.Unlock()
	// لو التنزيل وقف من غير تقدّم ٦٠ ثانية، بنقطعه بدل ما يعلّق
	var stalled atomic.Bool
	stopWatch := make(chan struct{})
	go func() {
		last, still := int64(-1), 0
		for {
			select {
			case <-stopWatch:
				return
			case <-time.After(10 * time.Second):
			}
			dlMu.Lock()
			cur := dl.Got
			dlMu.Unlock()
			if cur == last {
				still++
				if still >= 6 {
					stalled.Store(true)
					resp.Body.Close()
					return
				}
			} else {
				still, last = 0, cur
			}
		}
	}()
	defer close(stopWatch)
	buf := make([]byte, 256*1024)
	var got int64
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				os.Remove(tmp)
				return fmt.Errorf("الكتابة على القرص فشلت: %v", werr)
			}
			got += int64(n)
			dlMu.Lock()
			dl.Got = got
			dlMu.Unlock()
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(tmp)
			if stalled.Load() {
				return fmt.Errorf("توقف التنزيل دون تقدّم لمدة دقيقة، فانقطع")
			}
			return fmt.Errorf("انقطع التنزيل: %v", rerr)
		}
	}
	f.Close()
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return err
	}
	dlMu.Lock()
	dl.Done = true
	dl.Got = got
	dlMu.Unlock()
	return nil
}
