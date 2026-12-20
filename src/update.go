package main

// التحديث الذاتي — النسخة المبسّطة بعد مراجعة 1.3.0 التانية.
//
// مفتاح التانيفست/التحديث (updatePubKey) مثبّت في الكود. مفتاح القناة العام مش
// في الكود: بييجي من المانيفست الموقّع بـupdatePubKey، والخاص عند أنيس في الخزنة.
// مفيش مفاتيح احتياطية ومفيش قوائم إلغاء.
// الحالة الوحيدة على القرص هي رقم أعلى إصدار اتقبل (update-floor.txt) لمنع الرجوع.
// التدوير = نسخة جديدة موقّعة بالمفتاح الحالي وفيها المفتاح الجديد مثبّت في الكود.
// منع الرجوع = مقارنة بثابت version بتاع البناء الشغّال + رقم أعلى إصدار اتقبل على القرص.
//
// اللي بيفضل من التصميم السابق: شكل واحد base64 لـJSON صارم، سقف صلاحية ٣٠ يوم بين
// issued وexpires، plan.json موقّع للمساعد، تحقق قبل وبعد الـrename، مفيش redirect،
// TLS 1.2 على الأقل، ومفيش أي تنفيذ قبل التحقق.

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	maxManifestAge   = 30 * 24 * time.Hour
	manifestLimit    = 64 << 10
	updateResultName = "result.json"
)

// المفتاح العام الوحيد. الخاص مش في المشروع ومش في النسخة اللي بتتسلّم.
var updatePubKey = "lffwgTz7in659a6WolW0/9UFwUrhddU1H7mGWti0T0s="

// س١: مفتاحان منفصلان. updatePubKey للتانيفست والتحديث الذاتي، ومفتاح القناة
// (ed25519 + X25519 للنتايج) بييجي من المانيفست الموقّع — يعني بيحمل نفس درجة
// الثقة من غير ما يبقى أي مفتاح خاص في الكود ولا على الجهاز.
// 1.3.8: مفتاح الأوامر الثابت اتشال خالص؛ التحقق بيستخدم المفتاح اللي في المانيفست.

// spawnFn: نقطة تشغيل البرنامج — بتتبدل في الاختبارات.
var spawnFn = spawnDetached

// spawnHelper (1.4.64): تشغيل المساعد — نقطة قابلة للتبديل في الاختبارات.
var spawnHelper = spawnDetached

// مهل المساعد — متغيّرات عشان الاختبارات تقدر تقصّرها.
var (
	stageReleaseWait = 60 * time.Second
	stageMarkerWait  = 30 * time.Second
	stageKillWait    = 15 * time.Second
	startupPingWait  = 20 * time.Second
)

// updating: تحديث شغال دلوقتي — ممنوع أي جلسة تحكم جديدة.
var updating atomic.Bool

var reVersion = regexp.MustCompile(`^\d+(\.\d+){1,3}$`)

// errNotNewer: المانيفست صحيح وموقّع، بس إصداره مش أحدث من الشغّال.
var errNotNewer = errors.New("المانيفست ليس أحدث من النسخة التي تعمل")

// Manifest هو اللي بيتقرا من الشبكة.
type Manifest struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Issued  string `json:"issued"`
	Expires string `json:"expires"`
	Notes   string `json:"notes,omitempty"`
	// 1.3.8: مفتاحان عامان للقناة. اختياريان، ولو موجودين بيدخلوا في التوقيع (v4).
	ChanPub string `json:"chan_pub,omitempty"`
	ResPub  string `json:"res_pub,omitempty"`
	Sig     string `json:"sig"`
}

// canonical: كل حقل بطول قبله، فمفيش أي قيمة تقدر تلخبط حدود الحقول.
func (m *Manifest) canonical() string {
	var b strings.Builder
	w := func(k, v string) {
		b.WriteString(k)
		b.WriteString(":")
		b.WriteString(strconv.Itoa(len(v)))
		b.WriteString(":")
		b.WriteString(v)
		b.WriteString("\n")
	}
	// v3 للمانيفست القديم بلا حقول القناة (يفضل يتحقق زي ما هو)،
	// وv4 لما يكون فيه مفتاح قناة — فالتوقيع بيغطي الحقلين الجديدين.
	if m.ChanPub != "" || m.ResPub != "" {
		b.WriteString("ltb-update-v4\n")
		w("version", m.Version)
		w("url", m.URL)
		w("sha256", strings.ToLower(m.SHA256))
		w("size", strconv.FormatInt(m.Size, 10))
		w("issued", m.Issued)
		w("expires", m.Expires)
		w("notes", m.Notes)
		w("chan_pub", m.ChanPub)
		w("res_pub", m.ResPub)
		return b.String()
	}
	b.WriteString("ltb-update-v3\n")
	w("version", m.Version)
	w("url", m.URL)
	w("sha256", strings.ToLower(m.SHA256))
	w("size", strconv.FormatInt(m.Size, 10))
	w("issued", m.Issued)
	w("expires", m.Expires)
	w("notes", m.Notes)
	return b.String()
}

func parseVersion(v string) ([]int, bool) {
	if !reVersion.MatchString(v) {
		return nil, false
	}
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

func compareVersion(a, b string) (int, error) {
	av, ok := parseVersion(a)
	if !ok {
		return 0, fmt.Errorf("رقم إصدار غير صالح: %q", a)
	}
	bv, ok := parseVersion(b)
	if !ok {
		return 0, fmt.Errorf("رقم إصدار غير صالح: %q", b)
	}
	n := len(av)
	if len(bv) > n {
		n = len(bv)
	}
	for i := 0; i < n; i++ {
		x, y := 0, 0
		if i < len(av) {
			x = av[i]
		}
		if i < len(bv) {
			y = bv[i]
		}
		if x != y {
			if x < y {
				return -1, nil
			}
			return 1, nil
		}
	}
	return 0, nil
}

// parseManifest: بيقبل شكلين: base64 لـJSON (الشكل الأساسي)، أو JSON خام.
// الاتنين بنفس التحقق الصارم بعد الفك. الشكل الخام اتضاف في 1.3.3 بعد ما
// نُشر مانيفست JSON خام مرة ورفضه البرنامج.
func parseManifest(raw []byte) (*Manifest, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return nil, errors.New("المانيفست فارغ")
	}
	body := s
	if decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(s), "")); err == nil {
		body = string(decoded)
	} else if !strings.HasPrefix(s, "{") {
		return nil, errors.New("المانيفست ليس base64 صالحًا ولا JSON")
	}
	if len(body) > manifestLimit {
		return nil, errors.New("المانيفست أكبر من الحد")
	}
	decoded := []byte(body)
	dec := json.NewDecoder(strings.NewReader(string(decoded)))
	dec.DisallowUnknownFields()
	var m Manifest
	if err := dec.Decode(&m); err != nil {
		// النص الخام بيتسجل بس، والمستخدم بيشوف سبب عربي.
		logEv("manifest-parse-fail", map[string]any{"err": err.Error()})
		return nil, fmt.Errorf("%w: شكل المانيفست مش مطابق", errManifestUnavailable)
	}
	if dec.More() {
		return nil, errors.New("المانيفست يحتوي بيانات زائدة بعد الكائن")
	}
	return &m, nil
}

func verifySignature(m *Manifest) error {
	pub, err := base64.StdEncoding.DecodeString(updatePubKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("المفتاح العام في البرنامج تالف")
	}
	sig, err := base64.StdEncoding.DecodeString(m.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("التوقيع تالف")
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), []byte(m.canonical()), sig) {
		return errors.New("التوقيع غير مطابق، المانيفست عُدِّل أو ليس من عندنا")
	}
	return nil
}

// verifyManifest هو الحكم الوحيد: مفيش تنزيل ولا تنفيذ قبل ما يعدّي.
// current = ثابت الإصدار بتاع البناء الشغّال (مفيش حالة محفوظة).
func verifyManifest(m *Manifest, now time.Time, current string) error {
	if m == nil {
		return errors.New("المانيفست فارغ")
	}
	if err := verifySignature(m); err != nil {
		return err
	}
	issued, err := time.Parse(time.RFC3339, strings.TrimSpace(m.Issued))
	if err != nil {
		return errors.New("تاريخ إصدار المانيفست غير صالح")
	}
	exp, err := time.Parse(time.RFC3339, strings.TrimSpace(m.Expires))
	if err != nil {
		return errors.New("تاريخ انتهاء المانيفست غير صالح")
	}
	if !now.Before(exp) {
		return fmt.Errorf("المانيفست انتهت صلاحيته (%s)", m.Expires)
	}
	if exp.Sub(issued) > maxManifestAge {
		return fmt.Errorf("مدة صلاحية المانيفست %d يوم، والحد ٣٠", int(exp.Sub(issued).Hours()/24))
	}
	if issued.After(now.Add(time.Hour)) {
		return errors.New("تاريخ إصدار المانيفست في المستقبل")
	}
	cmp, err := compareVersion(m.Version, current)
	if err != nil {
		return err
	}
	if cmp <= 0 {
		return fmt.Errorf("%w: الإصدار %s والذي يعمل عندك %s", errNotNewer, m.Version, current)
	}
	if len(m.SHA256) != 64 {
		return errors.New("بصمة الملف غير صالحة")
	}
	if _, err := hex.DecodeString(m.SHA256); err != nil {
		return errors.New("بصمة الملف غير صالحة")
	}
	if m.Size <= 0 || m.Size > 200<<20 {
		return fmt.Errorf("حجم الملف غير مقبول (%d بايت)", m.Size)
	}
	if !updateURLAllowed(m.URL) {
		return errors.New("رابط التحديث لازم يكون https")
	}
	if err := manifestHostAllowed(m.URL); err != nil {
		return err
	}
	// anti-rollback: رقم إصدار تصاعدي محفوظ على الجهاز. مانيفست قديم موقّع
	// بمفتاح مسرّب بيترفض، ومفيش طريقة تمسح الرقم ده من المانيفست نفسه.
	if floor := updateFloor(); floor != "" {
		if cmp, err := compareVersion(m.Version, floor); err == nil && cmp < 0 {
			return fmt.Errorf("الإصدار %s أقدم من آخر إصدار رآه الجهاز (%s)، ولا رجوع إلى الخلف", m.Version, floor)
		}
	}
	return nil
}

// س٥: قائمة مضيفين ثابتة في الكود. أي عنوان تحديث من مضيف برّاها بيترفض،
// حتى لو المستخدم ظبطه أو أمر موقّع غيّره.
var manifestHosts = []string{
	"github.com",
	"raw.githubusercontent.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
}

func hostAllowed(host string, list []string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if i := strings.LastIndex(h, ":"); i > 0 {
		h = h[:i]
	}
	for _, a := range list {
		if h == a {
			return true
		}
	}
	return false
}

func manifestHostAllowed(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return errors.New("عنوان المانيفست غير صالح")
	}
	if u.Scheme != "https" {
		return errors.New("عنوان المانيفست يجب أن يكون https")
	}
	if !hostAllowed(u.Hostname(), manifestHosts) {
		return fmt.Errorf("مضيف المانيفست %q ليس في القائمة المسموحة", u.Hostname())
	}
	return nil
}

// anti-rollback: أعلى إصدار مانيفست اتقبل على الجهاز، محفوظ في ملف 0600.
func updateFloorPath() string { return filepath.Join(dataDirPath(), "update-floor.txt") }

func updateFloor() string {
	if dataDirPath() == "" {
		return ""
	}
	b, err := os.ReadFile(updateFloorPath())
	if err != nil {
		return ""
	}
	v := strings.TrimSpace(string(b))
	if !reVersion.MatchString(v) {
		return ""
	}
	return v
}

func setUpdateFloor(v string) {
	if dataDirPath() == "" || !reVersion.MatchString(v) {
		return
	}
	if cur := updateFloor(); cur != "" {
		if cmp, err := compareVersion(v, cur); err == nil && cmp <= 0 {
			return
		}
	}
	_ = os.WriteFile(updateFloorPath(), []byte(v+"\n"), 0o600)
}

// updateClient: TLS 1.2 على الأقل، والتحويل مسموح بس لمضيف داخل القائمة الثابتة
// وبحد أقصى ٥ تحويلات (شوف CheckRedirect تحت)، وأي مضيف تاني بيترفض.
var updateClient = &http.Client{
	Timeout: 45 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		Proxy:           http.ProxyFromEnvironment,
	},
	// التحويل مسموح بس لمضيف في القائمة الثابتة، وبحد أقصى ٥ تحويلات.
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("تحويلات كثيرة في مسار التحديث")
		}
		if req.URL.Scheme != "https" {
			return errors.New("التحويل إلى مسار غير https مرفوض")
		}
		if !hostAllowed(req.URL.Hostname(), manifestHosts) {
			return errors.New("التحويل إلى مضيف غير مسموح: " + req.URL.Hostname())
		}
		return nil
	},
}

func updateHTTP() *http.Client { return updateClient }

// errManifestUnavailable: المانيفست نفسه مش متاح (شبكة أو حالة أو صيغة).
// منفصل عن «البرنامج مش شغال»: دي مشكلة في خادم التحديث، والبرنامج شغال وسليم.
var errManifestUnavailable = errors.New("مانيفست التحديث مش متاح")

// netErrArabic: سبب عربي قصير لأي فشل شبكة، من غير أي نص إنجليزي خام للمستخدم.
// النص الأصلي بيتسجل في السجل المحلي بس.
func netErrArabic(err error) string {
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "timeout") || strings.Contains(s, "deadline") || strings.Contains(s, "timed out"):
		return "الخادم ما ردّش في الوقت المحدد (الشبكة بطيئة أو مقطوعة)"
	case strings.Contains(s, "no such host") || strings.Contains(s, "dns") || strings.Contains(s, "name resolution"):
		return "اسم الخادم مش معروف (مشكلة في الشبكة أو في العنوان)"
	case strings.Contains(s, "connection refused") || strings.Contains(s, "connection reset") || strings.Contains(s, "eof"):
		return "الخادم رفض الاتصال"
	case strings.Contains(s, "certificate") || strings.Contains(s, "x509") || strings.Contains(s, "tls"):
		return "الاتصال الآمن مرفوض (شهادة الخادم)"
	default:
		return "تعذّر الاتصال بخادم التحديث"
	}
}

// updateURLAllowed: https دايمًا. استثناء واحد للاختبار الآلي: http على
// loopback لو LTB_UPDATE_ALLOW_HTTP=1 — التوقيع هو الحاجز الحقيقي، والاستثناء
// ده مايوسّعش أي حاجة على الشبكة.
func updateURLAllowed(u string) bool {
	if strings.HasPrefix(u, "https://") {
		return true
	}
	if os.Getenv("LTB_UPDATE_ALLOW_HTTP") != "1" || !strings.HasPrefix(u, "http://") {
		return false
	}
	rest := strings.TrimPrefix(u, "http://")
	host := rest
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		host = rest[:i]
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

func fetchManifest(url string) (*Manifest, error) {
	if !updateURLAllowed(url) {
		return nil, fmt.Errorf("%w: عنوان المانيفست لازم يكون https", errManifestUnavailable)
	}
	resp, err := updateHTTP().Get(url)
	if err != nil {
		logEv("manifest-fetch-fail", map[string]any{"err": err.Error()})
		return nil, fmt.Errorf("%w: %s", errManifestUnavailable, netErrArabic(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%w: الخادم رد بحالة %d", errManifestUnavailable, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, manifestLimit+1))
	if err != nil {
		logEv("manifest-read-fail", map[string]any{"err": err.Error()})
		return nil, fmt.Errorf("%w: انقطع تحميل المانيفست", errManifestUnavailable)
	}
	if len(raw) > manifestLimit {
		return nil, errors.New("المانيفست أكبر من الحد")
	}
	return parseManifest(raw)
}

// downloadUpdate بينزّل الملف ويتحقق من الحجم والبصمة، وميسيبش ملف ناقص وراه.
func downloadUpdate(m *Manifest, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	resp, err := updateHTTP().Get(m.URL)
	if err != nil {
		return fmt.Errorf("لا أستطيع تنزيل التحديث: %s", netErrArabic(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("أرجع تنزيل التحديث %d", resp.StatusCode)
	}
	tmp := dst + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, m.Size+1))
	closeErr := f.Close()
	if copyErr != nil {
		os.Remove(tmp)
		return fmt.Errorf("انقطع التنزيل — جرّب تاني، ولو اتكرر فالشبكة مش مستقرة")
	}
	if closeErr != nil {
		os.Remove(tmp)
		return closeErr
	}
	if n != m.Size {
		os.Remove(tmp)
		return fmt.Errorf("حجم الملف المنزَّل (%d) ليس كالمانيفست (%d)", n, m.Size)
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, m.SHA256) {
		os.Remove(tmp)
		return errors.New("بصمة الملف المنزَّل غير مطابقة للمانيفست، رُفض")
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// swapExe بيحط الملف الجديد مكان القديم ويرجّع دالة رجوع.
func swapExe(newExe, curExe string) (func() error, error) {
	old := curExe + ".old"
	if err := os.Remove(old); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("لا أستطيع حذف النسخة القديمة المحفوظة: %s", errWhy(err))
	}
	if err := os.Rename(curExe, old); err != nil {
		return nil, fmt.Errorf("لا أستطيع حجز النسخة الحالية: %s", errWhy(err))
	}
	if err := os.Rename(newExe, curExe); err != nil {
		_ = os.Rename(old, curExe)
		return nil, fmt.Errorf("لا أستطيع وضع النسخة الجديدة: %s", errWhy(err))
	}
	rollback := func() error {
		_ = os.Remove(curExe)
		return os.Rename(old, curExe)
	}
	return rollback, nil
}

func markerPath(dir, version string) string {
	return filepath.Join(dir, "started-"+strings.ReplaceAll(version, ".", "_")+".txt")
}

func waitForMarker(path string, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
	return false
}

func waitRename(from, to string, d time.Duration) error {
	deadline := time.Now().Add(d)
	var last error
	for time.Now().Before(deadline) {
		if err := os.Rename(from, to); err == nil {
			return nil
		} else {
			last = err
		}
		time.Sleep(300 * time.Millisecond)
	}
	return last
}

// updatePlan: اللي البرنامج بيسيبه للمساعد. فيه المانيفست الموقّع نفسه،
// فالمساعد بيقدر يتحقق من غير ما يثق في أي مسار أو رقم متمرر في argv.
type updatePlan struct {
	Manifest json.RawMessage `json:"manifest"`
	NewExe   string          `json:"newExe"`
	CurExe   string          `json:"curExe"`
}

func updateDir() string { return filepath.Join(dataDirPath(), "update") }

// stageDir: 1.4.32 — مجلد المساعد بقى في ProgramData (مجلد الإداريين بس).
// ليه: المساعد نسخة من البرنامج بيتشغّل مرفوع. لو اتحضّر في مجلد المستخدم،
// أي عملية غير مرفوعة تقدر تستبدله قبل التشغيل → رفع صلاحيات محلي. ProgramData
// بيتكتب من الإداريين بس، فالباب ده اتقفل. ولو ProgramData مش موجود (غير ويندوز)
// بنرجع لمجلد التحديث العادي.
func stageDir() string {
	pd := os.Getenv("ProgramData")
	if pd == "" {
		return updateDir()
	}
	return filepath.Join(pd, "LaptopToolbox", "stage")
}

// stageHelperPath: مسار المساعد اللي بيتشغّل مرفوع.
func stageHelperPath() string { return filepath.Join(stageDir(), "updater.exe") }
func planPath() string        { return filepath.Join(updateDir(), "plan.json") }
func resultPath() string      { return filepath.Join(updateDir(), updateResultName) }

func writePlan(m *Manifest, newExe, curExe string) (string, error) {
	raw, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	p := updatePlan{Manifest: raw, NewExe: newExe, CurExe: curExe}
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(updateDir(), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(planPath(), b, 0o600); err != nil {
		return "", err
	}
	return planPath(), nil
}

// updateResult: نتيجة المساعد — بتتقرا وتعرض للمستخدم، ممنوع الفشل الصامت.
type updateResult struct {
	OK      bool   `json:"ok"`
	Version string `json:"version,omitempty"`
	Why     string `json:"why,omitempty"`
	State   string `json:"state,omitempty"` // old_running / new_running / none (R4)
	At      string `json:"at"`
}

func writeResult(r updateResult) {
	if err := os.MkdirAll(updateDir(), 0o700); err != nil {
		return
	}
	r.At = time.Now().Format(time.RFC3339)
	if b, err := json.Marshal(r); err == nil {
		_ = os.WriteFile(resultPath(), b, 0o600)
	}
}

func readResult() (updateResult, bool) {
	b, err := os.ReadFile(resultPath())
	if err != nil {
		return updateResult{}, false
	}
	var r updateResult
	if json.Unmarshal(b, &r) != nil {
		return updateResult{}, false
	}
	return r, true
}

func fileSHA256(path string) (string, error) {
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

// checkCurExe: البرنامج مش جوه مجلد التحديث. الاسم مش شرط (1.4.10):
// المتصفح بينزّل الملف باسم «LaptopToolbox (1).exe»، وكان الاسم بيرفض
// التحديث الذاتي من غير سبب حقيقي — الاستبدال بيمشي على مسار الملف نفسه،
// والأمان جاي من توقيع المانيفست والبصمة مش من الاسم.
// exePathOf: نقطة قراءة مسار الملف الشغال — بتتبدل في الاختبارات.
var exePathOf = os.Executable

// checkPlanExe (1.4.11): الفحص اللي بيمشي جوه المساعد. المساعد بيشتغل من
// نسخته هو جوه مجلد التحديث، فمقارنة المسار بـ os.Executable هناك غلط دايمًا
// وكانت بتقفل التحديث الذاتي على كل الأجهزة. الصح هنا: مسار البرنامج اللي
// المساعد اتشغّل بيه (argv) هو نفسه اللي في الخطة، ومش جوه مجلد التحديث.
func checkPlanExe(p string) error {
	if strings.TrimSpace(p) == "" {
		return errors.New("مسار البرنامج الحالي مش معروف")
	}
	if insideDir(p, updateDir()) {
		return errors.New("مسار البرنامج الحالي داخل مجلد التحديث")
	}
	if strings.TrimSpace(stageFallbackExe) != "" && !samePath(p, stageFallbackExe) {
		return errors.New("مسار البرنامج في الخطة مش هو اللي اشتغل بيه المساعد")
	}
	return nil
}

func checkCurExe(p string) error {
	if strings.TrimSpace(p) == "" {
		return errors.New("مسار البرنامج الحالي مش معروف")
	}
	// 1.4.11: المسار الحالي لازم يكون الملف الشغال نفسه. من غير الشرط ده
	// خطة تحديث موقّعة كانت بتستبدل أي ملف عادي متسمّى في الخطة.
	cur, err := exePathOf()
	if err != nil {
		return errors.New("مش قادر أعرف مسار البرنامج الشغال")
	}
	if !samePath(p, cur) {
		return errors.New("مسار البرنامج الحالي مش هو الملف الشغال")
	}
	if insideDir(p, updateDir()) {
		return errors.New("مسار البرنامج الحالي داخل مجلد التحديث")
	}
	return nil
}

// pathWarning (1.3.57): لو البرنامج شغال من مكان مش مكانه، ده بيبان في شريط
// فوق اللوحة بجملة واحدة وإجراء واحد. قبل كده كانت الجملة مدفونة في سطر
// تحت تاب التحديث، وضيّعت على المستخدم عشرين دقيقة وهو بيدوّر ليه التحديث
// مش بيتركّب. الحالة دي بالظبط: نسخة اتحمّلت باسم «Unconfirmed 356503.exe»
// من المتصفح وشغالة من مجلد مؤقت.
func pathWarning() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exe = filepath.Clean(exe)
	dir := filepath.Dir(exe)
	const action = " اقفل البرنامج، ونزّل النسخة من صفحة الإصدارات، وحطها في مجلد ثابت زي C:\\LaptopToolbox، وشغّلها من هناك."
	if tmp := os.TempDir(); tmp != "" {
		t := strings.ToLower(filepath.Clean(tmp))
		d := strings.ToLower(dir)
		if d == t || strings.HasPrefix(d, t+string(filepath.Separator)) {
			return "البرنامج شغال من مجلد مؤقت (مجلد تنزيلات المتصفح)، فالتحديث الذاتي مش هيشتغل منه." + action
		}
	}
	if insideDir(exe, updateDir()) {
		return "البرنامج شغال من مجلد التحديث، فالتحديث الذاتي مش هيشتغل منه. اقفل البرنامج وشغّله من مجلده الأصلي."
	}
	return ""
}

// stageVerdict: كل الشروط اللي لازم تتحقق قبل أي استبدال، من غير أي ثقة في argv.
func stageVerdict(pl updatePlan, now time.Time, current string) (*Manifest, error) {
	var m Manifest
	dec := json.NewDecoder(strings.NewReader(string(pl.Manifest)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("مانيفست المساعد غير صالح — رُفض قبل أي تنفيذ")
	}
	if err := verifyManifest(&m, now, current); err != nil {
		return nil, err
	}
	if !insideDir(pl.NewExe, updateDir()) {
		return nil, fmt.Errorf("مسار النسخة الجديدة خارج مجلد التحديث: %s", pl.NewExe)
	}
	if err := checkPlanExe(pl.CurExe); err != nil {
		return nil, err
	}
	got, err := fileSHA256(pl.NewExe)
	if err != nil {
		return nil, fmt.Errorf("لا أستطيع قراءة الملف الجديد: %s", errWhy(err))
	}
	if !strings.EqualFold(got, m.SHA256) {
		return nil, errors.New("بصمة الملف الجديد غير مطابقة للمانيفست الموقّع، فلا استبدال")
	}
	return &m, nil
}

func insideDir(p, dir string) bool {
	ap, err1 := filepath.Abs(p)
	ad, err2 := filepath.Abs(dir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(ad, ap)
	if err != nil {
		return false
	}
	return rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

// stageBeatWait: قد إيه بنستنى إشارة «المساعد بدأ» قبل ما نقرر إنه ما قامش (R2).
var stageBeatWait = 10 * time.Second

// waitHelperBeat: بنستنى ملف الإشارة اللي المساعد بيكتبه في أول سطر.
func waitHelperBeat(d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(helperBeatPath()); err == nil {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// stageFallbackExe: مسار البرنامج الحقيقي، بييجي من سطر الأوامر كاحتياطي لو الخطة ضاعت.
var stageFallbackExe string

// helperBeatPath: إشارة إن المساعد قام فعلًا (R2).
func helperBeatPath() string { return filepath.Join(updateDir(), "helper-started.txt") }

// runUpdateStage: بيتنفذ في المساعد بعد ما البرنامج يقفل.
// يتحقق بنفسه (توقيع + هاش + مسارات)، يستبدل، يشغّل، ويستنى العلامة، وإلا يرجع.
// كل مخرج هنا بيكتب نتيجة ويشغّل نسخة، ومفيش ادعاء نجاح من غير تحقق.
func runUpdateStage(now time.Time, current string) error {
	// R2: أول حاجة — إشارة «بدأت». البرنامج مستنيها قبل ما يقفل نفسه.
	_ = os.MkdirAll(updateDir(), 0o700)
	_ = os.WriteFile(helperBeatPath(), []byte(time.Now().Format(time.RFC3339)), 0o600)

	// Q3: ممنوع نشغّل مسار مش متحقق منه — نفس فحص مسار البرنامج الحالي.
	spawnIfOK := func(p string) string {
		if p != "" && checkPlanExe(p) == nil {
			return p
		}
		return ""
	}
	fail := func(why, state, spawn string) error {
		writeResult(updateResult{OK: false, Why: why, State: state})
		if spawn != "" {
			_, _ = spawnFn(spawn)
		}
		return errors.New(why)
	}
	// S3/R5: نضّف مجلد التحديث في كل مسارات الخروج.
	defer cleanupUpdateDir()

	// 1.4.32: البرنامج بقى شغال مرفوع دايمًا، فالتحديث لازم يشتغل من نسخة مرفوعة.
	// الحماية اللي كانت بتبرر الرفض (المساعد في مجلد المستخدم، ممكن يُستبدل بين
	// الكتابة والتشغيل) اتحلّت من مكانها: المساعد بقى في ProgramData (كتابة
	// الإداريين بس) وبيتأكد بالبصمة قبل التشغيل — شوف stageHelperPath/copySelfVerified.
	b, err := os.ReadFile(planPath())
	if err != nil {
		return fail("لا توجد خطة تحديث صالحة: "+err.Error(), "old_running", spawnIfOK(stageFallbackExe))
	}
	var pl updatePlan
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&pl); err != nil {
		return fail("خطة التحديث غير صالحة: "+err.Error(), "old_running", spawnIfOK(stageFallbackExe))
	}
	curExe := pl.CurExe
	if curExe == "" {
		curExe = stageFallbackExe
	}
	if curExe == "" {
		return fail("لا أعرف مكان البرنامج الحالي، فلن ألمس أي ملف.", "none", "")
	}
	if cerr := checkPlanExe(curExe); cerr != nil {
		return fail(cerr.Error(), "old_running", spawnIfOK(stageFallbackExe))
	}
	m, err := stageVerdict(pl, now, current)
	if err != nil {
		return fail(err.Error(), "old_running", spawnIfOK(curExe))
	}
	oldSHA, oerr := fileSHA256(curExe)
	if oerr != nil {
		return fail("لا أستطيع قراءة النسخة الحالية قبل الاستبدال: "+oerr.Error(), "old_running", spawnIfOK(curExe))
	}
	old := curExe + ".old"
	// 1.4.65 (رفض الجودة): نسجّل العملية القديمة قبل أي استبدال. على ويندوز
	// تسمية ملف البرنامج الشغال بتنجح، فالنسخة الجديدة كانت بتقوم والقديمة
	// لسه بتخدم، فبتنسحب من غير علامة ويفشل التحديث. الصح: نستنى القديمة
	// تقفل الأول، وبعدها نحط الجديدة.
	oldPid := 0
	if in := readInstance(); in != nil {
		oldPid = in.Pid
	}
	_ = os.Remove(old)
	if err := waitRename(curExe, old, stageReleaseWait); err != nil {
		// 1.4.43: البرنامج القديم لسه ماسك الملف — بنقولها بالعربي وبأمر الإغلاق،
		// مش «لم يُغلق في الوقت المتوقع» وخلاص.
		return fail("البرنامج القديم لسه شغال وماسك ملف البرنامج، فمقدرتش أستبدله. "+manualKillHint(0), "old_running", spawnIfOK(curExe))
	}
	// استنى العملية القديمة تخرج فعلًا قبل ما الجديدة تاخد مكانها.
	if oldPid > 0 && !procGone(oldPid) {
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) && !procGone(oldPid) {
			time.Sleep(250 * time.Millisecond)
		}
		if !procGone(oldPid) {
			_ = os.Rename(old, curExe)
			return fail("النسخة القديمة لسه شغالة (العملية "+itoa(oldPid)+")، فمش هحط الجديدة قبل ما تقفل. "+manualKillHint(0), "old_running", spawnIfOK(curExe))
		}
	}
	if err := waitRename(pl.NewExe, curExe, 30*time.Second); err != nil {
		_ = os.Rename(old, curExe)
		return fail("لا أستطيع وضع النسخة الجديدة: "+err.Error(), "old_running", spawnIfOK(curExe))
	}
	// تحقق أخير: اللي بقى في مكان البرنامج هو بالظبط اللي في المانيفست.
	got, herr := fileSHA256(curExe)
	if herr != nil || !strings.EqualFold(got, m.SHA256) {
		// هنا النسخة الجديدة ما اشتغلتش أصلًا، فمفيش معنى نقول «لسه شغالة» (R4).
		ok, why := rollback(old, curExe, oldSHA, 0)
		if ok {
			return fail("بصمة الملف بعد الاستبدال غير مطابقة، فعُدنا إلى القديمة.", "old_running", spawnIfOK(curExe))
		}
		// اللي في مكان البرنامج مش موثوق: بنمسحه عشان ما يتشغّلش بالغلط.
		// ملف .old بيتسيب مكانه كنسخة قابلة للاسترجاع، والرسالة بتقول مكانه بالظبط.
		_ = os.Remove(curExe)
		msg := "بصمة الملف بعد الاستبدال غير مطابقة، وفشل الرجوع: " + why + ". النسخة التي كانت في مكان البرنامج غير موثوقة وحُذفت."
		if _, e := os.Stat(old); e == nil {
			msg += " النسخة القديمة محفوظة في: " + old + "، أرسل إلى أنيس وهو سيرسله لك."
		} else {
			msg += " أرسل إلى أنيس وهو سيرسل لك نسخة."
		}
		return fail(msg, "none", "")
	}
	marker := markerPath(updateDir(), m.Version)
	_ = os.Remove(marker)
	pid, spawnErr := spawnFn(curExe)
	if spawnErr != nil || !waitForMarker(marker, stageMarkerWait) {
		ok, why := rollback(old, curExe, oldSHA, pid)
		if ok {
			return fail("لم تعمل النسخة الجديدة، فعُدنا إلى القديمة.", "old_running", spawnIfOK(curExe))
		}
		state := "none"
		if procAlive(pid) {
			state = "new_running"
		}
		msg := "فشل الرجوع، لم أستطع إرجاع النسخة القديمة: " + why
		if _, e := os.Stat(old); e == nil {
			msg += ". النسخة القديمة محفوظة في: " + old + "، أرسل إلى أنيس وهو سيرسله لك."
		} else {
			msg += ". أرسل إلى أنيس وهو سيرسل لك نسخة."
		}
		return fail(msg, state, "")
	}
	// أرضية anti-rollback بتتحرك بعد تثبيت مؤكد فقط، مش وقت الفحص.
	setUpdateFloor(m.Version)
	// 1.3.19: النجاح بيتكتب «installed» مش «new_running». «new_running» معناها
	// «نسخة جديدة شغالة ومفيش رجوع»، واللوحة كانت بتقراها كفشل وتقول للمستخدم
	// «أغلق البرنامج وافتحه» وهو أصلًا على أحدث نسخة — بانر متناقض.
	writeResult(updateResult{OK: true, Version: m.Version, State: "installed"})
	return nil
}

// registerUpdateResult: نتيجة آخر تحديث — بتتعرض مرة واحدة، وبعدها الملف بيتمسح.
func registerUpdateResult(mux *http.ServeMux) {
	mux.HandleFunc("/api/update/result", guard(func(w http.ResponseWriter, r *http.Request) {
		if res, ok := readResult(); ok {
			if staleUpdateResult(version, res) {
				// الحالة قديمة: النسخة اللي شغالة هي نفسها اللي النتيجة بتتكلم عنها،
				// يعني مفيش حاجة مستنية المستخدم يقفل ويفتح. بنمسحها ونقول مفيش.
				_ = os.Remove(resultPath())
				logEv("update-result-stale", map[string]any{"state": res.State, "ver": res.Version})
				js(w, map[string]any{"ok": true, "none": true})
				return
			}
			_ = os.Remove(resultPath()) // S2: ما تتعرضش في كل تشغيل
			js(w, map[string]any{"ok": res.OK, "version": res.Version, "why": res.Why, "state": res.State, "at": res.At})
			return
		}
		js(w, map[string]any{"ok": true, "none": true})
	}))
}

// staleUpdateResult: نتيجة تحديث قديمة بقت كذب. لو النتيجة بتقول «نسخة جديدة
// شغالة» والنسخة الشغالة فعلًا هي نفسها، يبقى التحديث اتم ومفيش حاجة معلّقة.
func staleUpdateResult(cur string, r updateResult) bool {
	if r.State != "new_running" {
		return false
	}
	if r.Version == "" || cur == "" {
		return false
	}
	return strings.TrimSpace(r.Version) == strings.TrimSpace(cur)
}

// rollback: بيقفل النسخة الجديدة (لو هي فعلًا)، بعدين يرجّع القديمة بمحاولات
// متكررة، والحكم النهائي هو الهاش على القرص — مش نتيجة kill.
// بيرجّع (نجح، سبب الفشل).
func rollback(oldExe, curExe, oldSHA string, pid int) (bool, string) {
	// R8: نتأكد إن الـPID ده فعلًا النسخة الجديدة قبل أي kill.
	if pid > 0 {
		if p, ok := procImageOf(pid); ok && !samePath(p, curExe) {
			pid = 0
		}
	}
	if pid > 0 {
		killAndWait(pid)
	}
	var lastErr error
	for i := 0; i < 6; i++ {
		if lastErr = swapBack(oldExe, curExe); lastErr == nil {
			break
		}
		time.Sleep(400 * time.Millisecond)
	}
	if lastErr != nil {
		return false, "فشل الاستبدال: " + lastErr.Error()
	}
	got, err := fileSHA256(curExe)
	if err != nil {
		return false, "لا أستطيع قراءة الملف بعد الرجوع: " + err.Error()
	}
	if !strings.EqualFold(got, oldSHA) {
		return false, "بصمة الملف المُرجَع غير مطابقة للقديمة"
	}
	return true, ""
}

// procImageOf: نقطة قراءة مسار العملية — بتتبدل في الاختبارات.
var procImageOf = procImagePath

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// killAndWait: بيوقف عملية بالـPID. «مفيش عملية» أو «خلصت خلاص» = نجاح (R1).
// الحكم النهائي على الرجوع هو الهاش، مش نتيجة الـkill.
func killAndWait(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return true
	}
	_ = p.Kill() // لو رجّع «العملية خلصت» بنكمّل عادي
	done := make(chan struct{})
	go func() { _, _ = p.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(stageKillWait):
	}
	return true
}

// swapBack: نقطة الاستبدال وقت الرجوع — بتتبدل في الاختبارات.
var swapBack = func(oldExe, curExe string) error {
	if err := os.Remove(curExe); err != nil {
		return err
	}
	return os.Rename(oldExe, curExe)
}

// cleanupUpdateBinaries: بيتنادى في بداية كل تشغيل عادي — ملفات المساعد بس.
// ممنوع يلمس plan.json (النسخة الجديدة بتقراه عشان تكتب علامة النجاح) ولا helper-started.txt.
func cleanupUpdateBinaries() {
	_ = os.Remove(filepath.Join(updateDir(), "updater.exe"))
	_ = os.Remove(filepath.Join(updateDir(), "updater.exe.old"))
	_ = os.Remove(stageHelperPath())
	_ = os.Remove(stageHelperPath() + ".old")
}

// cleanupUpdateDir: مفيش ملفات مساعدة تفضل بعد أي نتيجة.
func cleanupUpdateDir() {
	_ = os.Remove(planPath())
	_ = os.Remove(filepath.Join(updateDir(), "updater.exe"))
	_ = os.Remove(filepath.Join(updateDir(), "updater.exe.old"))
	_ = os.Remove(stageHelperPath())
	_ = os.Remove(stageHelperPath() + ".old")
	_ = os.Remove(helperBeatPath())
}

// remoteBusy: ممنوع نحدّث والتحكم من الموبايل شغال.
func remoteBusy() bool {
	rMu.Lock()
	defer rMu.Unlock()
	return rSess != nil
}

func copySelf(cur, dst string) error {
	b, err := os.ReadFile(cur)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o700)
}

// copySelfVerified: بينسخ البرنامج للمساعد وبيتأكد إن النسخة اللي اتحضّرت هي
// بالظبط النسخة اللي شغالة (بصمة SHA-256). لو مختلفين، مفيش تشغيل.
func copySelfVerified(cur, dst string) error {
	want, err := fileSHA256(cur)
	if err != nil {
		return errors.New("مش قادر أقرا النسخة الحالية")
	}
	_ = os.Remove(dst)
	if err := copySelf(cur, dst); err != nil {
		return err
	}
	got, err := fileSHA256(dst)
	if err != nil || !strings.EqualFold(got, want) {
		_ = os.Remove(dst)
		return errors.New("نسخة المساعد مش مطابقة للنسخة الشغالة")
	}
	return nil
}

// stagedHelperOK: التحقق الحقيقي قبل تشغيل المساعد — بصمة الملف المحضّر لازم
// تساوي بصمة النسخة الشغالة بالظبط. copySelfVerified بيتأكد من النسخ وقت
// الكتابة؛ الدالة دي بتعيد الفحص لحظة التشغيل، فلو أي حاجة غيّرت الملف بعد
// التحضير (أو حطت ملف تاني مكانه) مفيش تشغيل خالص.
var stagedHelperOKFn = stagedHelperOK

func stagedHelperOK(staged, cur string) error {
	want, err := fileSHA256(cur)
	if err != nil {
		return errors.New("مش قادر أقرا النسخة الشغالة")
	}
	got, err := fileSHA256(staged)
	if err != nil {
		return errors.New("مش قادر أقرا نسخة المساعد")
	}
	if !strings.EqualFold(got, want) {
		_ = os.Remove(staged)
		return errors.New("نسخة المساعد مش مطابقة للنسخة الشغالة، ومش هتشتغل")
	}
	return nil
}

// registerUpdate: الفحص والتثبيت. مفيش تنزيل من غير تحقق، ومفيش تثبيت من غير طلب صريح.
func registerUpdate(mux *http.ServeMux) {
	mux.HandleFunc("/api/update/check", guard(func(w http.ResponseWriter, r *http.Request) {
		u := updateManifestURL()
		if u == "" {
			js(w, map[string]any{"ok": false, "why": "لا يوجد عنوان تحديث مضبوط. يُضبط التحديث من إعدادات النسخة المنشورة."})
			return
		}
		m, err := fetchManifest(u)
		if err != nil {
			// سببين منفصلين: المانيفست نفسه مش متاح (stage=manifest) أو مشكلة في
			// التحقق منه. الاتنين مش معناهم إن البرنامج مش شغال.
			stage := "manifest"
			if !errors.Is(err, errManifestUnavailable) {
				stage = "verify"
			}
			logEv("update-check-fail", map[string]any{"stage": stage, "why": err.Error()})
			js(w, map[string]any{"ok": false, "stage": stage, "why": err.Error() +
				" — البرنامج شغال، والمشكلة في خادم التحديث. جرّب تاني بعد شوية."})
			return
		}
		if err := verifyManifest(m, time.Now(), version); err != nil {
			if errors.Is(err, errNotNewer) {
				js(w, map[string]any{"ok": false, "upToDate": true, "current": version,
					"why": "أنت على أحدث إصدار (" + version + "). لا يوجد تحديث متاح الآن."})
				return
			}
			js(w, map[string]any{"ok": false, "why": err.Error()})
			return
		}
		js(w, map[string]any{"ok": true, "version": m.Version, "notes": m.Notes, "size": m.Size,
			"sha256": m.SHA256, "url": m.URL, "expires": m.Expires, "issued": m.Issued,
			"host": hostOf(m.URL), "current": version})
	}))
	mux.HandleFunc("/api/update/apply", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		v, err := opsSelfUpdate(time.Now())
		if err != nil {
			js(w, map[string]any{"ok": false, "why": err.Error()})
			return
		}
		js(w, map[string]any{"ok": true, "version": v,
			"why": "نُزِّل التحديث وتُحقّق من توقيعه وبصمته. سيُغلق البرنامج لحظة ويفتح على النسخة الجديدة. وإن لم تعمل الجديدة عاد إلى القديمة تلقائيًا."})
		// نفس مسار الخروج بتاع القناة، عشان الاختبار يقدر يشوفه ويتأكد إنه مرة واحدة.
		exit, delay := opsExit, updateExitDelay
		go func() { time.Sleep(delay); exit() }()
	}))
}

// selfUpdate: مسار التحديث الذاتي مرة واحدة، بيستخدمه زر «تحديث» وأمر القناة.
// بيرجّع رقم النسخة الجديدة. مفيش أي إغلاق للبرنامج جوه الدالة دي — كل مستدعي
// بيبلّغ نتيجته الأول، وبعدين يقفل.
func selfUpdate(now time.Time) (string, error) {
	// 1.3.47: القفل بيتظبط قبل أول بايت تنزيل، مش بعده. زمان ضغطة تانية (أو
	// إعادة محاولة بعد رسالة مهلة) كانت بتبدأ تنزيل تاني على نفس ملف .part.
	if !updating.CompareAndSwap(false, true) {
		return "", errors.New("فيه تحديث شغال بالفعل. استنى لحد ما يخلص؛ ولو البرنامج ما قفلش بعدها، جرّب تاني.")
	}
	v, err := selfUpdateLockedFn(now)
	// 1.4.64 (رفض الجودة): القفل بيتفك في كل الحالات، النجاح مش استثناء.
	// قبل كده كان بيفضل مرفوع بعد النجاح، فزرار التحديث كان بيرفض لحد ما
	// البرنامج يعيد التشغيل.
	updating.Store(false)
	return v, err
}

// selfUpdateLockedFn: نقطة قابلة للتبديل في الاختبارات عشان يتقاس سلوك القفل
// في مسار النجاح كمان، مش الفشل بس.
var selfUpdateLockedFn = selfUpdateLocked

func selfUpdateLocked(now time.Time) (string, error) {
	// 1.4.32: التحديث الذاتي مسموح والبرنامج مرفوع. الأمان بقى في مكان
	// المساعد (ProgramData محمي) وفي التحقق من بصمته قبل التنفيذ، مش في رفض
	// التحديث — الرفض ده كان بيحبس المستخدم على نسخة قديمة.
	if remoteBusy() {
		return "", errors.New("هناك جلسة تحكم من الهاتف جارية. أغلقها أولًا ثم حدّث.")
	}
	u := updateManifestURL()
	if u == "" {
		return "", errors.New("لا يوجد عنوان تحديث مضبوط.")
	}
	cur, err := os.Executable()
	if err != nil {
		return "", errors.New("لا أستطيع معرفة مكان البرنامج: " + err.Error())
	}
	// نفس شرط المساعد بالظبط، بس قبل التنزيل عشان السبب يظهر فورًا.
	if err := checkCurExe(cur); err != nil {
		return "", err
	}
	m, err := fetchManifest(u)
	if err != nil {
		return "", err
	}
	if err := verifyManifest(m, now, version); err != nil {
		return "", err
	}
	newExe := filepath.Join(updateDir(), "LaptopToolbox-"+m.Version+".exe")
	if err := downloadUpdate(m, newExe); err != nil {
		return "", err
	}
	if _, err := writePlan(m, newExe, cur); err != nil {
		return "", errors.New("لا أستطيع تجهيز خطة التحديث: " + err.Error())
	}
	_ = os.Remove(resultPath())
	// من هنا ممنوع أي جلسة تحكم جديدة، والمستمع بيتقفل قبل الاستبدال.
	// (القفل مرفوع من أول الدالة — السطر ده للتأكيد بس.)
	rStop("update")
	if remoteBusy() {
		updating.Store(false)
		cleanupUpdateDir()
		return "", errors.New("بدأت جلسة تحكم في الأثناء. أُلغي التحديث.")
	}
	_ = os.Remove(helperBeatPath())
	helper := stageHelperPath()
	if err := os.MkdirAll(stageDir(), 0o755); err != nil {
		updating.Store(false)
		cleanupUpdateDir()
		return "", errors.New("لا أستطيع تجهيز مجلد المساعد: " + err.Error())
	}
	if err := copySelfVerified(cur, helper); err != nil {
		updating.Store(false)
		cleanupUpdateDir()
		return "", errors.New("لا أستطيع تجهيز المساعد: " + err.Error())
	}
	// 1.4.32: إعادة تحقق قبل التشغيل — مش بس وقت النسخ.
	if err := stagedHelperOK(helper, cur); err != nil {
		updating.Store(false)
		cleanupUpdateDir()
		return "", errors.New("لا أستطيع تشغيل المساعد: " + err.Error())
	}
	if _, err := spawnDetached(helper, "--apply-update", cur); err != nil {
		updating.Store(false)
		cleanupUpdateDir()
		return "", errors.New("لا أستطيع بدء التثبيت: " + err.Error())
	}
	// R2: ممنوع نقفل البرنامج قبل ما نتأكد إن المساعد قام فعلًا.
	if !waitHelperBeat(stageBeatWait) {
		updating.Store(false)
		_ = os.Remove(planPath())
		return "", errors.New("لم يبدأ التحديث: لم يعمل المساعد في الوقت المتوقع. وقد يكون برنامج حماية منع تشغيله. وسيظل البرنامج يعمل كما هو، فحاول مرة أخرى، وإن تكرر فاسمح للبرنامج في مضاد الفيروسات.")
	}
	logEv("update-apply", map[string]any{"version": m.Version, "sha256": m.SHA256})
	return m.Version, nil
}

func hostOf(u string) string {
	s := strings.TrimPrefix(u, "https://")
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	return s
}

// writeStartupMarker: بعد التحديث، النسخة الجديدة بتكتب العلامة اللي المساعد مستنيها —
// بس لو اللوحة ردت رد ناجح (2xx، و204 مقبولة). بتشتغل في الخلفية عشان ما توقفش البرنامج.
func writeStartupMarker(port int) {
	b, err := os.ReadFile(planPath())
	if err != nil {
		return
	}
	var pl updatePlan
	if json.Unmarshal(b, &pl) != nil {
		return
	}
	var m Manifest
	if json.Unmarshal(pl.Manifest, &m) != nil || m.Version != version {
		return
	}
	// بناخد المسار والتوكن دلوقتي، قبل الـgoroutine، عشان مايقراش متغيّرات عامة بعدين
	dir := updateDir()
	mk := markerPath(dir, version)
	plan := planPath()
	tk := token
	wait := startupPingWait
	go func() {
		cl := &http.Client{Timeout: 3 * time.Second}
		ok := false
		deadline := time.Now().Add(wait)
		for time.Now().Before(deadline) {
			req, rerr := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/ping", port), nil)
			if rerr == nil {
				req.AddCookie(&http.Cookie{Name: "lc", Value: tk})
				if resp, derr := cl.Do(req); derr == nil {
					code := resp.StatusCode
					resp.Body.Close()
					if code >= 200 && code < 300 {
						ok = true
						break
					}
				}
			}
			time.Sleep(250 * time.Millisecond)
		}
		if !ok {
			return // مفيش علامة → المساعد هيرجّع النسخة القديمة
		}
		_ = os.MkdirAll(dir, 0o700)
		_ = os.WriteFile(mk, []byte(time.Now().Format(time.RFC3339)), 0o600)
		// الخطة خلصت شغلها بعد ما العلامة اتكتبت — بنمسحها هنا كمان.
		_ = os.Remove(plan)
	}()
}

// ---- ت٢ (مراجعة أنيسة): فحص تحديث في الخلفية كل ٦ ساعات — إشعار بس ----
//
// مفيش تنزيل ومفيش تثبيت من الفحص ده. الطلب الوحيد اللي بيطلع هو GET للمانيفست
// نفسه: مفيش معرّف جهاز، مفيش باراميترز، مفيش هيدرز زيادة.

var (
	updateCheckEvery = 6 * time.Hour
	updateCheckFirst = 2 * time.Minute
)

type updateNotice struct {
	Version string `json:"version"`
	Notes   string `json:"notes,omitempty"`
	At      string `json:"at"`
}

func noticePath() string { return filepath.Join(dataDirPath(), "update-notice.json") }

func readNotice() (updateNotice, bool) {
	b, err := os.ReadFile(noticePath())
	if err != nil {
		return updateNotice{}, false
	}
	var n updateNotice
	if json.Unmarshal(b, &n) != nil || !reVersion.MatchString(n.Version) {
		return updateNotice{}, false
	}
	return n, true
}

func writeNotice(n updateNotice) error {
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return os.WriteFile(noticePath(), b, 0o600)
}

// checkUpdateOnce: بيقرا المانيفست ويتحقق منه ويكتب إشعار لو فيه أحدث. مفيش تنزيل.
func checkUpdateOnce(now time.Time) (updateNotice, error) {
	u := updateManifestURL()
	if u == "" {
		return updateNotice{}, errors.New("لا يوجد عنوان تحديث مضبوط")
	}
	if err := manifestHostAllowed(u); err != nil {
		return updateNotice{}, err
	}
	m, err := fetchManifest(u)
	if err != nil {
		return updateNotice{}, err
	}
	if err := verifyManifest(m, now, version); err != nil {
		return updateNotice{}, err
	}
	n := updateNotice{Version: m.Version, Notes: m.Notes, At: now.UTC().Format(time.RFC3339)}
	prev, hadPrev := readNotice()
	if err := writeNotice(n); err != nil {
		return n, err
	}
	if !hadPrev || prev.Version != n.Version {
		logEv("update-available", map[string]any{"version": n.Version})
	}
	return n, nil
}

// startUpdateChecker: الفحص الدوري. أي فشل بيتسجل وبس — مفيش أي أثر على المستخدم.
func startUpdateChecker() {
	go func() {
		t := time.NewTimer(updateCheckFirst)
		defer t.Stop()
		for {
			<-t.C
			if _, err := checkUpdateOnce(time.Now()); err != nil {
				logEv("update-check", map[string]any{"why": err.Error()})
			}
			t.Reset(updateCheckEvery)
		}
	}()
}

// registerUpdateNotice: الإشعار اللي الواجهة بتقراه — قراءة بس.
func registerUpdateNotice(mux *http.ServeMux) {
	mux.HandleFunc("/api/update/notice", guard(func(w http.ResponseWriter, r *http.Request) {
		pw := pathWarning()
		n, ok := readNotice()
		if !ok {
			js(w, map[string]any{"ok": true, "version": "", "newer": false, "current": version, "pathWarn": pw})
			return
		}
		newer := false
		if cmp, err := compareVersion(n.Version, version); err == nil && cmp > 0 {
			newer = true
		}
		js(w, map[string]any{"ok": true, "version": n.Version, "notes": n.Notes, "at": n.At,
			"newer": newer, "current": version, "pathWarn": pw})
	}))
}
