package main

// التقرير التلقائي (1.3.7): تقرير واحد في اليوم على موضوع ntfy مشتق من سر
// اقتران خاص بالجهاز، مشفّر بـChaCha20-Poly1305 وموقّع بـed25519.
//
// المحتوى مقفول ومحدد: إصدار البرنامج، وقت التقرير، قايمة الأقراص وأحجامها
// والمساحة الفاضية، ونتايج مجموعة فحوصات محددة (نجح/فشل + السبب).
// ممنوع تمامًا: أي مسار، أي اسم ملف، أي اسم برنامج، أي بيانات شخصية، وأي
// إعداد أمان. كل نص جاي من ويندوز بيعدي على scrubOut قبل ما يتحط في التقرير.
//
// الاقتران والتشفير والتوقيع في autoreport_crypto.go.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// موعد التقرير: مرة واحدة في اليوم الساعة ٩ بتوقيت الجهاز.
const autoReportHour = 9

// autoCatchUp: لو البرنامج كان مقفول وقت الموعد، التقرير بيتبعت بعد الفتح
// لما يبقى آخر إرسال أقدم من كده.
const autoCatchUp = 20 * time.Hour

func isHexToken(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// autoTopicNow: موضوع الجهاز مشتق من سر الاقتران. بيتغير لما السر يتغير.
func autoTopicNow() (string, error) {
	secret, err := autoSecret()
	if err != nil {
		return "", err
	}
	return autoTopicOf(secret)
}

type autoDisk struct {
	Letter string  `json:"letter"`
	Total  float64 `json:"totalGB"`
	Free   float64 `json:"freeGB"`
}

type autoProbe struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Why  string `json:"why,omitempty"`
}

type autoFacts struct {
	At     time.Time
	Disks  []autoDisk
	Probes []autoProbe
}

const autoReportFile = "auto-report.json"

type autoSettings struct {
	Enabled    bool   `json:"enabled"`
	CodeShown  bool   `json:"codeShown"`
	Serial     int64  `json:"serial"`
	LastSent   string `json:"lastSent,omitempty"`
	LastSerial int64  `json:"lastSerial,omitempty"`
	// 1.3.39: تليجرام مسار إضافي للتقرير اليومي (نص عادي). التوكن مش هنا:
	// بيتخزن مشفّر في ملف لوحده (telegram.go).
	TelegramOn   bool   `json:"telegramOn,omitempty"`
	TelegramChat string `json:"telegramChat,omitempty"`
	// LastChannel: القناة اللي التقرير الأخير اتبعت عليها فعلاً.
	LastChannel string `json:"lastChannel,omitempty"`
}

func autoSettingsPath() string { return filepath.Join(dataDirPath(), autoReportFile) }

// autoState: الحالة وعلامة التلف.
//   - ملف مش موجود = أول تشغيل: مقفول وغير مقترن، وبنكتب الملف صريح.
//   - ملف سليم = اختيار المستخدم زي ما هو.
//   - ملف تالف أو مش مقروء = مقفول، وعلامة تلف للواجهة.
func autoState() (enabled bool, paired bool, broken bool) {
	b, err := os.ReadFile(autoSettingsPath())
	if err != nil {
		if os.IsNotExist(err) {
			// 1.4.39: أول تشغيل = مفيش أي إرسال. التقرير بيتفعّل بموافقة
			// صريحة من المستخدم بس (زرار «أوافق وأشغّل التقرير التلقائي»).
			_ = saveAutoSettings(autoSettings{Enabled: false})
			return false, false, false
		}
		return false, false, true
	}
	var st autoSettings
	if json.Unmarshal(b, &st) != nil {
		return false, false, true
	}
	_, serr := os.Stat(autoSecretPath())
	return st.Enabled, serr == nil, false
}

func autoReportEnabled() bool {
	on, _, _ := autoState()
	return on
}

// autoReadyToSend: الإرسال بيحصل بس لو التقرير مفعّل، والإعدادات سليمة، والسر موجود.
func autoReadyToSend() ([]byte, bool, string) {
	enabled, _, broken := autoState()
	if broken {
		return nil, false, "ملف إعدادات التقرير تالف، فالتقرير مقفول. شغّله من جديد من الواجهة."
	}
	if !enabled {
		return nil, false, "التقرير التلقائي مقفول"
	}
	secret, err := autoSecret()
	if err != nil {
		return nil, false, "مش قادر أقرا سر الاقتران: " + autoSafeErr(err)
	}
	return secret, true, ""
}

// readAutoSettingsOrStart: قراءة الإعدادات مع افتراضي أول تشغيل. الملف اللي
// لسه ما اتكتبش (طلب POST قبل أي GET) مش خطأ: بنرجّع الافتراضي — التقرير مقفول.
// الملف التالف يفضل خطأ زي ما هو.
func readAutoSettingsOrStart() (autoSettings, error) {
	st, err := readAutoSettings()
	if err != nil {
		if os.IsNotExist(err) {
			return autoSettings{Enabled: false}, nil
		}
		return autoSettings{}, err
	}
	return st, nil
}

func readAutoSettings() (autoSettings, error) {
	var st autoSettings
	b, err := os.ReadFile(autoSettingsPath())
	if err != nil {
		return st, err
	}
	err = json.Unmarshal(b, &st)
	return st, err
}

// saveAutoSettings: كتابة ذرّية (ملف مؤقت + إعادة تسمية) عشان التلف يبقى مستحيل عمليًا.
func saveAutoSettings(st autoSettings) error {
	if err := os.MkdirAll(dataDirPath(), 0o755); err != nil {
		return err
	}
	b, _ := json.Marshal(st)
	tmp := autoSettingsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, autoSettingsPath())
}

func setAutoReportEnabled(on bool) error {
	st, _ := readAutoSettings()
	st.Enabled = on
	return saveAutoSettings(st)
}

// gb: تحويل بايت إلى جيجابايت برقم واحد بعد العلامة.
// disksFromProbe: بيقرا رد الفحص (كائن واحد أو مصفوفة) ويرجّع الأقراص الثابتة.
func disksFromProbe(raw string) []autoDisk {
	type row struct {
		DeviceID  string  `json:"DeviceID"`
		Size      float64 `json:"Size"`
		FreeSpace float64 `json:"FreeSpace"`
	}
	var out []autoDisk
	add := func(r row) {
		if strings.TrimSpace(r.DeviceID) == "" || r.Size <= 0 {
			return
		}
		out = append(out, autoDisk{Letter: r.DeviceID, Total: toGB(int64(r.Size)), Free: toGB(int64(r.FreeSpace))})
	}
	var arr []row
	if json.Unmarshal([]byte(raw), &arr) == nil {
		for _, r := range arr {
			add(r)
		}
		return out
	}
	var one row
	if json.Unmarshal([]byte(raw), &one) == nil {
		add(one)
	}
	return out
}

// blWord: كود حالة الحماية من ويندوز إلى كلمة عربية.
// 0 = غير محمي، 1 = محمي، 2 = غير معروف (حسب Win32_EncryptableVolume).
func blWord(st string) string {
	switch strings.TrimSpace(st) {
	case "0":
		return "غير مفعّل"
	case "1":
		return "مفعّل"
	default:
		return "غير معروف"
	}
}

// bitlockerText: وصف حالة التشفير بالعربي من رد فحص الأمان.
func bitlockerText(raw string) string {
	var o struct {
		BitLocker *[]struct {
			MountPoint string `json:"MountPoint"`
			Status     string `json:"Status"`
		} `json:"bitlocker"`
	}
	if json.Unmarshal([]byte(raw), &o) != nil || o.BitLocker == nil || len(*o.BitLocker) == 0 {
		return "غير معروف"
	}
	parts := make([]string, 0, len(*o.BitLocker))
	for _, b := range *o.BitLocker {
		mp := strings.TrimSpace(b.MountPoint)
		if mp == "" {
			mp = "قرص"
		}
		parts = append(parts, mp+" "+blWord(b.Status))
	}
	return strings.Join(parts, "، ")
}

func secureBootText(raw string) string {
	var o struct {
		SecureBoot *bool `json:"secureBoot"`
	}
	if json.Unmarshal([]byte(raw), &o) != nil || o.SecureBoot == nil {
		return "غير معروف"
	}
	if *o.SecureBoot {
		return "مفعّل"
	}
	return "مغلق"
}

func smb1Text(raw string) string {
	var o struct {
		SMB1 *bool `json:"smb1"`
	}
	if json.Unmarshal([]byte(raw), &o) != nil || o.SMB1 == nil {
		return "غير معروف"
	}
	if *o.SMB1 {
		return "مفعّل"
	}
	return "مغلق"
}

// autoWhyFixed: سبب الفشل اللي بيتبعت في التقرير كلمة عربية من قايمة مقفولة،
// مش نص ويندوز الخام. نص PowerShell ممكن يشيل اسم أداة أو مسار، وشاشة الموافقة
// بتوعد إن مفيش أسماء برامج بتتبعت — فالذيل هنا ثابت ومحدود.
func autoWhyFixed(why string) string {
	switch {
	case strings.Contains(why, "استغرق أكثر من"):
		return "انتهت المهلة"
	case strings.Contains(why, "ويندوز فقط"):
		return "يشتغل على ويندوز فقط"
	case strings.Contains(why, "مش متاح"):
		return "غير متاح على النسخة دي"
	case strings.Contains(why, "لم تُرجع أي بيانات"), strings.Contains(why, "رد فاضي"):
		return "مفيش بيانات راجعة"
	default:
		return "الأمر رجع خطأ"
	}
}

// buildAutoReport: نص التقرير. دالة نقية عشان تتختبر من غير أي اتصال.
func buildAutoReport(f autoFacts) string {
	L := []string{
		"أدوات اللابتوب " + version + " — تقرير تلقائي",
		"الوقت: " + f.At.Format("2006-01-02 15:04"),
		"الأقراص:",
	}
	if len(f.Disks) == 0 {
		L = append(L, "- مش قادر أقرا قايمة الأقراص")
	}
	for _, d := range f.Disks {
		L = append(L, fmt.Sprintf("- %s %.1f جيجابايت، فاضي %.1f", scrubOut(d.Letter), d.Total, d.Free))
	}
	okN := 0
	for _, p := range f.Probes {
		if p.OK {
			okN++
		}
	}
	L = append(L, fmt.Sprintf("الفحوصات: %d — نجح %d، فشل %d", len(f.Probes), okN, len(f.Probes)-okN))
	for _, p := range f.Probes {
		if p.OK {
			L = append(L, "- "+scrubOut(p.Name)+": تمام")
			continue
		}
		L = append(L, "- "+scrubOut(p.Name)+": فشل — "+autoWhyFixed(p.Why))
	}
	L = append(L, "", "مفيش مسارات ولا أسماء ملفات ولا أسماء برامج ولا بيانات شخصية في التقرير.")
	return strings.Join(L, "\n")
}

// autoFactsNow: بيجمع الحقائق من الجهاز. على غير ويندوز بيرجّع «مش قادر أقيس».
func autoFactsNow(now time.Time) autoFacts {
	f := autoFacts{At: now}
	if runtime.GOOS != "windows" {
		f.Probes = append(f.Probes, autoProbe{Name: "الفحوصات", OK: false, Why: "تعمل على ويندوز فقط"})
		return f
	}
	if out, ok, why := runPS2Why("disks", "", 45*time.Second); ok {
		f.Disks = disksFromProbe(out)
		if len(f.Disks) == 0 {
			f.Probes = append(f.Probes, autoProbe{Name: "قايمة الأقراص", OK: false, Why: "رد فاضي"})
		} else {
			f.Probes = append(f.Probes, autoProbe{Name: "قايمة الأقراص", OK: true})
		}
	} else {
		f.Probes = append(f.Probes, autoProbe{Name: "قايمة الأقراص", OK: false, Why: why})
	}
	return f
}

// postAutoReport: بينشر نص التقرير على موضوعه الخاص. مفيش أي بيانات تانية.
func postAutoReport(env []byte, topic string) error {
	req, err := http.NewRequest("POST", ntfyBase+"/"+topic, strings.NewReader(string(env)))
	if err != nil {
		return err
	}
	req.Header.Set("Title", "ltb-report")
	req.Header.Set("Tags", "floppy_disk")
	resp, err := channelHTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy رجع %d", resp.StatusCode)
	}
	return nil
}

// آخر تقرير اتبعت (للعرض في الواجهة بالحرف).
var (
	lastAutoMu   sync.Mutex
	lastAutoText string
	lastAutoAt   time.Time
)

func setLastAuto(text string, at time.Time) {
	lastAutoMu.Lock()
	lastAutoText, lastAutoAt = text, at
	lastAutoMu.Unlock()
}

func getLastAuto() (string, time.Time) {
	lastAutoMu.Lock()
	defer lastAutoMu.Unlock()
	return lastAutoText, lastAutoAt
}

// registerAutoReport: الحالة، مفتاح التشغيل، إعادة الاقتران، وتعليم الكود كمقروء.
func registerAutoReport(mux *http.ServeMux) {
	mux.HandleFunc("/api/autoreport", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var in struct {
				Enabled   *bool `json:"Enabled"`
				CodeShown bool  `json:"CodeShown"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				jerr(w, http.StatusBadRequest, "طلب غير صالح")
				return
			}
			// 1.4.40: POST قبل أي GET (ملف الإعدادات لسه ما اتكتبش) بيقرا
			// الافتراضي — التقرير مقفول — بدل ما يرمي خطأ.
			st, err := readAutoSettingsOrStart()
			if err != nil {
				jerr(w, http.StatusInternalServerError, "مش قادر أقرا إعدادات التقرير")
				return
			}
			if in.Enabled != nil {
				st.Enabled = *in.Enabled
				logEv("auto-report-toggle", map[string]any{"enabled": st.Enabled})
			}
			if in.CodeShown {
				st.CodeShown = true
			}
			if err := saveAutoSettings(st); err != nil {
				jerr(w, http.StatusInternalServerError, "مش قادر أحفظ إعدادات التقرير")
				return
			}
			// 1.4.40: الموافقة بتبدأ الجدولة في نفس اللحظة، والإيقاف بيوقفها.
			if in.Enabled != nil {
				if st.Enabled {
					startAutoReport(false)
				} else {
					stopAutoReport()
				}
			}
			js(w, map[string]any{"ok": true, "enabled": st.Enabled})
			return
		}
		js(w, autoStatusJSON())
	}))
	// إعادة اقتران: سر جديد = موضوع جديد ومفاتيح جديدة، والكود القديم بيبقى لاغي.
	mux.HandleFunc("/api/autoreport/repair", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		if _, err := newAutoSecret(); err != nil {
			jerr(w, http.StatusInternalServerError, "مش قادر أولّد سر اقتران جديد")
			return
		}
		st, _ := readAutoSettings()
		st.CodeShown = false
		st.Serial = 0
		st.LastSerial = 0
		st.LastSent = ""
		if err := saveAutoSettings(st); err != nil {
			jerr(w, http.StatusInternalServerError, "مش قادر أحفظ إعدادات التقرير")
			return
		}
		logEv("auto-report-repair", nil)
		js(w, autoStatusJSON())
	}))
	mux.HandleFunc("/api/autoreport/send", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		text, err := sendAutoReportOnce(time.Now())
		if err != nil {
			js(w, map[string]any{"ok": false, "why": autoSafeErr(err), "text": text})
			return
		}
		st, _ := readAutoSettings()
		js(w, map[string]any{"ok": true, "text": text, "ch": st.LastChannel})
	}))
	// 1.3.39: توكن تليجرام ومعرّف المحادثة. التوكن بيتخزن مشفّر ومش بيرجع أبدًا.
	mux.HandleFunc("/api/autoreport/telegram", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			On    *bool   `json:"On"`
			Chat  *string `json:"Chat"`
			Token *string `json:"Token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			jerr(w, http.StatusBadRequest, "طلب غير صالح")
			return
		}
		st, err := readAutoSettingsOrStart()
		if err != nil {
			jerr(w, http.StatusInternalServerError, "مش قادر أقرا إعدادات التقرير")
			return
		}
		if in.Token != nil && strings.TrimSpace(*in.Token) != "" {
			if err := saveTGToken(*in.Token); err != nil {
				// رسالة التحقق مالهاش علاقة بقيمة التوكن.
				jerr(w, http.StatusBadRequest, err.Error())
				return
			}
			logEv("auto-report-telegram-token", map[string]any{"saved": true})
		}
		if in.Chat != nil {
			c := strings.TrimSpace(*in.Chat)
			if c != "" {
				if err := tgCheckChat(c); err != nil {
					jerr(w, http.StatusBadRequest, err.Error())
					return
				}
			}
			st.TelegramChat = c
		}
		if in.On != nil {
			if *in.On {
				if strings.TrimSpace(st.TelegramChat) == "" {
					jerr(w, http.StatusBadRequest, "لازم معرّف المحادثة الأول")
					return
				}
				if !hasTGToken() {
					jerr(w, http.StatusBadRequest, "لازم توكن البوت الأول")
					return
				}
			}
			st.TelegramOn = *in.On
			logEv("auto-report-telegram-toggle", map[string]any{"on": st.TelegramOn})
		}
		if err := saveAutoSettings(st); err != nil {
			jerr(w, http.StatusInternalServerError, "مش قادر أحفظ إعدادات التقرير")
			return
		}
		js(w, autoStatusJSON())
	}))
	// فحص التوكن نفسه: مفيش رسالة بتتبعت، بس نتأكد إن التوكن صح ونعرف اسم البوت.
	mux.HandleFunc("/api/autoreport/telegram/check", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		tok, err := loadTGToken()
		if err != nil {
			js(w, map[string]any{"ok": false, "why": errWhy(err)})
			return
		}
		if strings.TrimSpace(tok) == "" {
			js(w, map[string]any{"ok": false, "why": "مفيش توكن محفوظ"})
			return
		}
		name, err := tgGetMe(tok)
		if err != nil {
			js(w, map[string]any{"ok": false, "why": autoSafeErr(err)})
			return
		}
		js(w, map[string]any{"ok": true, "bot": name})
	}))
}

// autoSafeErr: رسالة خطأ آمنة للعرض والتسجيل: من غير أي قيمة مشتقة من السر.
func autoSafeErr(err error) string {
	if err == nil {
		return ""
	}
	secret, _ := autoSecret()
	return firstN(scrubDerived(err.Error(), secret), 200)
}

// autoStatusJSON: كل اللي الواجهة محتاجاه. مفيش موضوع ولا مفاتيح ولا سر في الرد.
// الكود بيظهر بس طول ما المستخدم ما شافهوش، وبعد كده بيتشال من الرد خالص.
func autoStatusJSON() map[string]any {
	enabled, hasSecret, broken := autoState()
	if enabled && !broken && !hasSecret {
		// أول فتح للوحة: بنولّد سر الاقتران هنا عشان الكود يظهر للمستخدم مرة واحدة.
		if _, err := autoSecret(); err == nil {
			hasSecret = true
		}
	}
	st, _ := readAutoSettings()
	tgOn, tgChat, tgReady, tgWhy := tgStatus()
	out := map[string]any{
		"ok":        true,
		"enabled":   enabled,
		"paired":    hasSecret,
		"broken":    broken,
		"codeShown": st.CodeShown,
		"serial":    st.Serial,
		"hour":      autoReportHour,
		"nextAt":    nextAutoRun(time.Now()).Format("2006-01-02 15:04"),
		"preview":   buildAutoReport(autoFactsNow(time.Now())),
		// تليجرام: مفيش توكن في الرد، ولا في أي رد تاني.
		"tgOn":        tgOn,
		"tgChat":      tgChat,
		"tgReady":     tgReady,
		"lastChannel": st.LastChannel,
	}
	if tgWhy != "" {
		out["tgWhy"] = tgWhy
	}
	if hasSecret && !st.CodeShown {
		if secret, err := autoSecret(); err == nil {
			out["code"] = autoCodeOf(secret)
		}
	}
	if txt, at := getLastAuto(); !at.IsZero() {
		out["last"] = txt
		out["at"] = at.Format("2006-01-02 15:04")
	}
	return out
}

// sendAutoReportOnce: يجمع الحقائق، يشفّر، يوقّع، ويبعت. الرقم التسلسلي بيتحفظ
// قبل الإرسال، فمفيش رقم بيتكرر أبدًا حتى لو الإرسال فشل.
func sendAutoReportOnce(now time.Time) (string, error) {
	secret, ok, why := autoReadyToSend()
	if !ok {
		return "", fmt.Errorf("%s", why)
	}
	topic, err := autoTopicOf(secret)
	if err != nil {
		return "", fmt.Errorf("مش قادر أجهّز موضوع التقرير")
	}
	st, err := readAutoSettings()
	if err != nil {
		return "", fmt.Errorf("مش قادر أقرا إعدادات التقرير")
	}
	serial := st.Serial + 1
	if serial < 1 {
		serial = 1
	}
	st.Serial = serial
	if err := saveAutoSettings(st); err != nil {
		return "", fmt.Errorf("مش قادر أحفظ رقم التقرير")
	}
	text := buildAutoReport(autoFactsNow(now))
	setLastAuto(text, now)

	// 1.3.39: تليجرام الأول لو مفعّل ومظبوط، وntfy المشفّر خطة بديلة لو فشل.
	if on, chat, ready, _ := tgStatus(); on && ready && chat != "" {
		tok, terr := loadTGToken()
		if terr == nil {
			terr = postTelegramReport(tok, chat, text)
		}
		if terr == nil {
			st.LastSerial = serial
			st.LastSent = now.UTC().Format(time.RFC3339)
			st.LastChannel = "telegram"
			_ = saveAutoSettings(st)
			logEv("auto-report-sent", map[string]any{"serial": serial, "chars": len(text), "ch": "telegram"})
			return text, nil
		}
		// الخطأ ده متنقّى من التوكن في telegram.go قبل ما يوصل هنا.
		logEv("auto-report-telegram-fail", map[string]any{"serial": serial, "why": autoSafeErr(terr)})
	}
	env, err := autoSealReport(secret, serial, now, text)
	if err != nil {
		return text, fmt.Errorf("مش قادر أجهّز التقرير للتشفير")
	}
	if err := postAutoReport(env, topic); err != nil {
		logEv("auto-report-fail", map[string]any{"serial": serial, "why": autoSafeErr(err)})
		return text, err
	}
	st.LastSerial = serial
	st.LastSent = now.UTC().Format(time.RFC3339)
	st.LastChannel = "ntfy"
	_ = saveAutoSettings(st)
	logEv("auto-report-sent", map[string]any{"serial": serial, "chars": len(text), "ch": "ntfy"})
	return text, nil
}

// nextAutoRun: الموعد الجاي الساعة autoReportHour بالتوقيت المحلي للجهاز.
func nextAutoRun(now time.Time) time.Time {
	y, m, d := now.Date()
	at := time.Date(y, m, d, autoReportHour, 0, 0, 0, now.Location())
	if !at.After(now) {
		at = at.AddDate(0, 0, 1)
	}
	return at
}

// autoShouldCatchUp: هل فاتنا موعد؟ مفيش إرسال قبل كده، أو آخر إرسال أقدم من autoCatchUp.
func autoShouldCatchUp(now time.Time) bool {
	st, err := readAutoSettings()
	if err != nil || st.LastSent == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, st.LastSent)
	if err != nil {
		return true
	}
	return now.Sub(t) >= autoCatchUp
}

// 1.4.40: الجدولة بقت حاجة بتتشغّل وتتوقف. الموافقة بتشغّلها في نفس اللحظة
// من غير إعادة تشغيل، والإيقاف بيوقفها فورًا. مفيش goroutine بتتولّد مرتين.
var (
	autoSchedMu   sync.Mutex
	autoSchedStop chan struct{}
	autoSchedDone chan struct{}
	autoSchedGen  int64
)

// autoSchedRunning: هل فيه جدولة شغالة دلوقتي.
func autoSchedRunning() bool {
	autoSchedMu.Lock()
	defer autoSchedMu.Unlock()
	return autoSchedStop != nil
}

// startAutoReport: تقرير واحد في اليوم الساعة ٩. آمن يتنادى أكتر من مرة:
// لو الجدولة شغالة مبيعملش حاجة. catchUp=false معناه مفيش إرسال تعويضي —
// بعد الموافقة مباشرة بنستنى الموعد الجاي، والإرسال الفوري ليه زراره.
func startAutoReport(catchUp bool) {
	if _, ok, _ := autoReadyToSend(); !ok {
		return
	}
	autoSchedMu.Lock()
	if autoSchedStop != nil {
		autoSchedMu.Unlock()
		return
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	autoSchedStop = stop
	autoSchedDone = done
	autoSchedGen++
	gen := autoSchedGen
	autoSchedMu.Unlock()
	go autoSchedLoop(gen, stop, done, catchUp)
}

// stopAutoReport: وقف الجدولة. أي حلقة شغالة بتخرج من غير ما تبعت حاجة.
func stopAutoReport() {
	autoSchedMu.Lock()
	if autoSchedStop != nil {
		close(autoSchedStop)
		autoSchedStop = nil
		autoSchedGen++
	}
	autoSchedMu.Unlock()
}

// autoSchedExited: هل الحلقة خرجت فعلًا (مش بس العلم اتقفل). للاختبارات.
func autoSchedExited(d time.Duration) bool {
	autoSchedMu.Lock()
	done := autoSchedDone
	autoSchedMu.Unlock()
	if done == nil {
		return true
	}
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

func autoSchedAlive(gen int64, stop chan struct{}) bool {
	select {
	case <-stop:
		return false
	default:
	}
	autoSchedMu.Lock()
	defer autoSchedMu.Unlock()
	return autoSchedGen == gen && autoSchedStop == stop
}

// autoSchedSleep: نوم قابل للإلغاء. false = الجدولة اتوقفت، الحلقة تقفل.
func autoSchedSleep(d time.Duration, gen int64, stop chan struct{}) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-stop:
		return false
	case <-t.C:
	}
	return autoSchedAlive(gen, stop)
}

func autoSchedLoop(gen int64, stop, done chan struct{}, catchUp bool) {
	defer close(done)
	if catchUp && autoShouldCatchUp(time.Now()) {
		if !autoSchedSleep(2*time.Minute, gen, stop) {
			return
		}
		if _, ok, _ := autoReadyToSend(); ok {
			_, _ = sendAutoReportOnce(time.Now())
		}
	}
	for {
		d := time.Until(nextAutoRun(time.Now()))
		if d < time.Minute {
			d = time.Minute
		}
		if !autoSchedSleep(d, gen, stop) {
			return
		}
		if !autoSchedAlive(gen, stop) {
			return
		}
		if _, ok, _ := autoReadyToSend(); !ok {
			continue
		}
		_, _ = sendAutoReportOnce(time.Now())
	}
}
