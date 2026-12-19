package main

// التحكم من الموبايل: جلسة واحدة، كود لمرة واحدة، مدة محددة، وقفل تلقائي.
// القناة مشفّرة (TLS بشهادة داخلية)، والبورت على الشبكة مش بيتفتح غير عند التفعيل،
// والكوكي مربوط بعنوان الجهاز، وقفل المحاولات لكل جهاز على حدة.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/skip2/go-qrcode"
	"time"
)

type rSession struct {
	Token     string
	ClientIP  string
	StableID  string // معرّف الجهاز على Tailscale (وضع الخارجي بس)
	DevName   string
	Started   time.Time
	Expires   time.Time
	Inputs    int
	LastInput time.Time
}

type ipState struct {
	Fails int
	Until time.Time
	Level int
}

var (
	rCode     string
	rCodeUsed bool
	rEnabled  bool
	rSess     *rSession
	rMu       sync.Mutex
	rMin      = 20
	rPort     = 0
	rLn       net.Listener
	rSrv      *http.Server
	authState = map[string]*ipState{}
	certFP    string
	rBindIP   string
	rStopWhy  string
	// ipPick: العنوان اللي بنستمع عليه حسب الوضع. المحلي = عنوان الشبكة،
	// والخارجي = عنوان Tailscale (100.x). الاختبارات بتستبدلها.
	ipPick = func() string {
		if currentMode() == modeTailnet {
			if snap, err := tsCached(3 * time.Second); err == nil {
				return tsIPOf(snap)
			}
			return ""
		}
		return lanIP()
	}
	// عدّاد المحاولات الفاشلة الكلي في دورة التفعيل الحالية: لما يوصل للسقف بنغيّر الكود،
	// مش بنقفل التحكم على صاحبه (القفل العام معناه إن أي حد على الشبكة يقدر يقفل التحكم على غيره).
	gFails int
	gLast  time.Time
)

// كل قد إيه بنعيد فحص نوع الشبكة (كل ٥ دقايق بدل كل دقيقة، وبس لو فيه جلسة شغالة)
// فحص نوع الشبكة الكامل (powershell) كل ١٠ دقايق، وكل ما عناوين الواجهات تتغير،
// وطول ما التحكم مفعّل — مش بس لما فيه جلسة. فحص العناوين نفسه رخيص (مفيش عملية بتتشغّل).
const (
	netRecheckEvery = 10 * time.Minute
	netWatchEvery   = 60 * time.Second
	codeRotateAfter = 20
)

// idleLimit: الجلسة تموت بعد ٥ دقايق من غير أي أمر حقيقي.
// النبضة (t:'p') مش أمر ومش بتعتمد الجلسة — ده كان شرط في وضع التحكم من برة،
// وسايبه شغال في الوضعين عشان السلوك يبقى واحد. متغيّر عشان الاختبارات تقصّره.
var idleLimit = 5 * time.Minute

// shortFPFrom: أول ٤ بايت من بصمة الشهادة = ٨ حروف، للمقارنة البصرية على شاشة اللاب والموبايل
func shortFPFrom(fp string) string {
	fp = strings.ReplaceAll(fp, ":", "")
	if len(fp) < 8 {
		return ""
	}
	return fp[:4] + "-" + fp[4:8]
}

// shortFP بيقفل عشان certFP بيتكتب من goroutine تانية (tlsCert وقت تجديد الشهادة).
func shortFP() string {
	rMu.Lock()
	fp := certFP
	rMu.Unlock()
	return shortFPFrom(fp)
}

// ipKey: مفتاح القفل لكل جهاز. المستمع في rStart بيستمع على عنوان IPv4 بس،
// فأي عميل بيوصلنا عنوانه IPv4 (أو v4-mapped). مفيش فرع IPv6 هنا عن قصد:
// كود /64 كان مش هيتنفذ أصلًا، والفرع اللي مش بيتنفذ أسوأ من مفيش فرع.
// لو الاستماع اتوسّع لـIPv6 مستقبلًا، لازم يرجع التجميع على /64 معاه.
func ipKey(ipStr string) string {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return ipStr
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}

// qrURLFor: نفس العنوان اللي بيتعرض في اللوحة واللي بيتحول لـQR.
// الرقم القصير بيروح في الـhash (#c=) عشان صفحة الموبايل تعرضه وتقارنه باللي على شاشة اللاب.
func qrURLFor(ip string, port int) string { return qrURLWith(ip, port, shortFP()) }

func qrURLWith(ip string, port int, sf string) string {
	if ip == "" || port == 0 {
		return ""
	}
	if sf != "" {
		return fmt.Sprintf("https://%s:%d/r#c=%s", ip, port, sf)
	}
	return fmt.Sprintf("https://%s:%d/r", ip, port)
}

func rQRURL() string {
	rMu.Lock()
	ip, port := rBindIP, rPort
	rMu.Unlock()
	return qrURLFor(ip, port)
}

func rNewCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return "00000000"
	}
	return fmt.Sprintf("%08d", n.Int64())
}

func rRandToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func lanIP() string {
	ifs, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
				return ipn.IP.String()
			}
		}
	}
	return ""
}

func localIPs() []net.IP {
	out := []net.IP{net.ParseIP("127.0.0.1")}
	ifs, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				out = append(out, ipn.IP)
			}
		}
	}
	return out
}

// isLoopback: الطلبات اللي جاية من نفس الجهاز بس
func isLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ===== شهادة داخلية للقناة المشفّرة =====
// certNeedsRenew: الشهادة تتجدد لو قربت تخلص، أو بقت CA، أو عنوان الشبكة اتغير.
// كاش whoami: ثانيتين بس، وطلب واحد في نفس الوقت.
type whoamiEntry struct {
	at   time.Time
	body map[string]any
}

var (
	whoamiCacheMu sync.Mutex
	whoamiCache   = map[string]whoamiEntry{}
	whoamiLocks   = map[string]*sync.Mutex{} // قفل لكل عنوان، مش واحد للكل
)

func certNeedsRenew(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return true
	}
	crt, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		return true
	}
	if crt.IsCA {
		return true
	}
	if time.Now().After(crt.NotAfter.AddDate(0, 0, -30)) {
		return true // أقل من ٣٠ يوم
	}
	if ip := net.ParseIP(ipPick()); ip != nil {
		found := false
		for _, x := range crt.IPAddresses {
			if x.Equal(ip) {
				found = true
			}
		}
		if !found {
			return true
		}
	}
	rMu.Lock()
	tailnetMode := rMode == modeTailnet
	rMu.Unlock()
	if tailnetMode {
		if snap, err := tsStatusNow(); err == nil {
			for _, str := range snap.Self.IPs {
				ip := net.ParseIP(str)
				if ip == nil {
					continue
				}
				has := false
				for _, x := range crt.IPAddresses {
					if x.Equal(ip) {
						has = true
					}
				}
				if !has {
					return true
				}
			}
		}
	}
	host, _ := os.Hostname()
	found := false
	for _, d := range crt.DNSNames {
		if strings.EqualFold(d, host) {
			found = true
		}
	}
	return !found
}

func tlsCert() (tls.Certificate, error) {
	dir := filepath.Join(dataDirPath(), "tls")
	os.MkdirAll(dir, 0o700)
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")
	need := false
	if _, err := os.Stat(certPath); err != nil {
		need = true
	}
	if !need {
		need = certNeedsRenew(certPath)
	}
	if need {
		if err := makeCert(certPath, keyPath); err != nil {
			return tls.Certificate{}, err
		}
	}
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		// الملفات اتلفت أو مش متوافقة: نولّد من جديد مرة واحدة
		if e2 := makeCert(certPath, keyPath); e2 != nil {
			return tls.Certificate{}, err
		}
		if cert, err = tls.LoadX509KeyPair(certPath, keyPath); err != nil {
			return tls.Certificate{}, err
		}
	}
	if len(cert.Certificate) > 0 {
		sum := sha256.Sum256(cert.Certificate[0])
		parts := []string{}
		for i := 0; i < len(sum); i++ {
			parts = append(parts, strings.ToUpper(hex.EncodeToString(sum[i:i+1])))
		}
		// القفل: rState بيقرا البصمة والرقم القصير في نفس الرد، فلازم يتقروا من قيمة واحدة
		rMu.Lock()
		certFP = strings.Join(parts, ":")
		rMu.Unlock()
	}
	return cert, nil
}

// certIPs: عناوين الجهاز + 127.0.0.1 من غير تكرار
func certIPs() []net.IP {
	out := []net.IP{net.ParseIP("127.0.0.1")}
	if ip := net.ParseIP(ipPick()); ip != nil && ip.To4() != nil {
		out = append(out, ip)
	}
	rMu.Lock()
	tailnetMode := rMode == modeTailnet
	rMu.Unlock()
	if tailnetMode {
		if snap, err := tsStatusNow(); err == nil {
			for _, s := range snap.Self.IPs {
				if ip := net.ParseIP(s); ip != nil {
					out = append(out, ip)
				}
			}
		}
	}
	for _, ip := range localIPs() {
		dup := false
		for _, x := range out {
			if x.Equal(ip) {
				dup = true
			}
		}
		if !dup {
			out = append(out, ip)
		}
	}
	return out
}

func makeCert(certPath, keyPath string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	host, _ := os.Hostname()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: "LaptopToolbox", Organization: []string{"LaptopToolbox"}},
		NotBefore:             time.Now().Add(-24 * time.Hour),
		NotAfter:              time.Now().AddDate(0, 0, 397), // أقصى صلاحية تقبلها المتصفحات لشهادة داخلية
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
		IPAddresses:           certIPs(),
		DNSNames:              []string{host, "localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	cf, err := os.OpenFile(certPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	pem.Encode(cf, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	cf.Close()
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	kf, err := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	pem.Encode(kf, &pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})
	kf.Close()
	return nil
}

func rState() map[string]any {
	rMu.Lock()
	defer rMu.Unlock()
	// البصمة والرقم القصير والرابط لازم يكونوا من نفس القيمة (مش نص قديم ونص جديد)
	fp := certFP
	sf := shortFPFrom(fp)
	mode := rMode
	out := map[string]any{
		"mode":     mode,
		"enabled":  rEnabled,
		"code":     rCode,
		"used":     rCodeUsed,
		"lan":      lanIP(),
		"port":     rPort,
		"minutes":  rMin,
		"idle":     int(idleLimit.Minutes()),
		"active":   false,
		"certfp":   fp,
		"shortfp":  sf,
		"keepscrn": appCfg.KeepScreenOn,
		// 1.4.48: مفتاح «خليك شغال» وحالة الخروج التلقائي.
		"keepalive": appCfg.KeepRunning,
		"idleexit":  idleExitState(),
		"bindip":   rBindIP,
		"why":      rStopWhy,
		"quiet":    time.Since(time.Unix(0, lastPing.Load())) > 30*time.Second,
		"url":      qrURLWith(rBindIP, rPort, sf),
	}
	if rSess != nil {
		out["active"] = time.Now().Before(rSess.Expires)
		out["client"] = rSess.ClientIP
		out["devname"] = rSess.DevName
		left := int(time.Until(rSess.Expires).Seconds())
		if left < 0 {
			left = 0
		}
		out["left"] = left
		out["inputs"] = rSess.Inputs
	}
	out["ts"] = tsPanelInfo()
	return out
}

func rEnd(reason string) {
	rMu.Lock()
	s := rSess
	rSess = nil
	if s != nil {
		li := ""
		if !s.LastInput.IsZero() {
			li = s.LastInput.Format(time.RFC3339)
		}
		logEv("remote-session-end", map[string]any{"ip": logIP(s.ClientIP), "seconds": int(time.Since(s.Started).Seconds()), "inputs": s.Inputs, "lastInput": li, "reason": reason})
	}
	rCode = rNewCode()
	rCodeUsed = false
	rMu.Unlock()
	keepAwake(false)
}

// الكوكي لازم ييجي من نفس الجهاز اللي دخل بالكود
func rAuthed(r *http.Request) bool {
	c, err := r.Cookie("lr")
	if err != nil {
		return false
	}
	ip := remoteIP(r)
	rMu.Lock()
	defer rMu.Unlock()
	return rSess != nil && c.Value == rSess.Token && ipKey(ip) == ipKey(rSess.ClientIP) && time.Now().Before(rSess.Expires)
}

// netVerdict: قرار التفعيل حسب نوع الشبكة اللي ويندوز شايفها.
// لو الفحص فشل أو مفيش شبكة، بنرفض — الشك مش سبب للسماح.
func netVerdict(cats []string, err error) (bool, string) {
	if err != nil {
		return false, "لم أستطع التأكد من نوع الشبكة (فحص ويندوز لا يعمل)، فالتحكم مغلق للأمان. حاول مرة أخرى بعد قليل."
	}
	if len(cats) == 0 {
		return false, "لا توجد شبكة متصلة يعرفها ويندوز، فالتحكم مغلق الآن. وصّل الواي فاي وحاول مرة أخرى."
	}
	for _, c := range cats {
		if strings.EqualFold(strings.TrimSpace(c), "Public") {
			return false, "الشبكة المتصل بها مصنّفة «عامة» في ويندوز، والتحكم ممنوع عليها. حوّلها إلى «خاصة» من الإعدادات ← الشبكة ← الخصائص، أو استخدم شبكة المنزل."
		}
	}
	return true, ""
}

// ===== بورت الشبكة المحلية: بيتفتح بس عند التفعيل =====
func rStart() error {
	resetWhoamiCache()
	rMu.Lock()
	if rLn != nil {
		rMu.Unlock()
		return nil
	}
	rMu.Unlock()
	cert, err := tlsCert()
	if err != nil {
		return fmt.Errorf("لم أستطع تجهيز شهادة التشفير: %v", err)
	}
	// بورت عشوائي من ويندوز نفسه كل مرة، ومش بيتحفظ ولا بيتعاد استخدامه.
	// بنستمع على عنوان واحد بس: عنوان الشبكة المحلية، أو عنوان Tailscale في الوضع الخارجي.
	mode := currentMode()
	var ip string
	if mode == modeTailnet {
		// مفيش استماع من غير Tailscale شغالة ومتصلة. القرار على قراءة جديدة، مش كاش.
		snap, serr := tsStatusNow()
		if serr != nil {
			return fmt.Errorf("التحكم من الخارج يحتاج Tailscale تعمل على الحاسوب: %v", serr)
		}
		if snap.Backend != tsRunning {
			return fmt.Errorf("%s", tsStateWhy(snap.Backend))
		}
		ip = tsIPOf(snap)
		if ip == "" {
			return fmt.Errorf("Tailscale تعمل لكن لا يوجد عنوان 100.x للحاسوب. جرّب إعادة تشغيل Tailscale.")
		}
	} else {
		ip = ipPick()
		if ip == "" {
			return fmt.Errorf("لا يوجد عنوان شبكة محلية. وصّل الواي فاي أو الكابل وحاول مرة أخرى.")
		}
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(bindAddr(ip), "0"))
	if err != nil {
		return fmt.Errorf("لم أستطع فتح منفذ على العنوان %s: %v", ip, err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{
		Handler:           recoverer(secHeaders(noSelfConn(remoteMux()))),
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
	}
	rMu.Lock()
	rLn, rSrv, rPort, rBindIP = tls.NewListener(ln, srv.TLSConfig), srv, port, ip
	rEnabled = true
	rStopWhy = ""
	rCode = rNewCode()
	rCodeUsed = false
	authState = map[string]*ipState{}
	rMu.Unlock()
	devMu.Lock()
	pending = map[string]pendingDev{}
	alerts = nil
	devMu.Unlock()
	go srv.Serve(rLn)
	logEv("remote-listen", map[string]any{"port": port, "tls": true, "mode": mode})
	return nil
}

// bumpIPFail: رفض الجهاز بيتحسب محاولة برضه، فجهاز غير معتمد ما يقدرش يسبر بلا حد.
func bumpIPFail(ip string, now time.Time) {
	key := ipKey(ip)
	rMu.Lock()
	defer rMu.Unlock()
	s := authState[key]
	if s == nil {
		s = &ipState{}
		authState[key] = s
	}
	s.Fails++
	if s.Fails >= 5 {
		s.Level++
		back := time.Duration(1<<uint(min(s.Level, 4))) * time.Minute
		if back > 16*time.Minute {
			back = 16 * time.Minute
		}
		s.Until = now.Add(back)
		s.Fails = 0
		logEv("remote-auth-locked", map[string]any{"ip": logIP(ip), "minutes": int(back.Minutes())})
	}
}

func resetWhoamiCache() {
	whoamiCacheMu.Lock()
	whoamiCache = map[string]whoamiEntry{}
	whoamiCacheMu.Unlock()
}

func rStop(reason string) {
	rMu.Lock()
	srv, ln := rSrv, rLn
	rSrv, rLn = nil, nil
	rEnabled = false
	s := rSess
	rSess = nil
	if s != nil {
		li := ""
		if !s.LastInput.IsZero() {
			li = s.LastInput.Format(time.RFC3339)
		}
		logEv("remote-session-end", map[string]any{"ip": logIP(s.ClientIP), "seconds": int(time.Since(s.Started).Seconds()), "inputs": s.Inputs, "lastInput": li, "reason": reason})
	}
	rCode = rNewCode()
	rCodeUsed = false
	rPort = 0
	rMu.Unlock()
	if srv != nil {
		srv.Close()
	} else if ln != nil {
		ln.Close()
	}
	keepAwake(false)
	logEv("remote-stop", map[string]any{"reason": reason})
}

// ===== واجهات اللوحة (من نفس الجهاز بس) =====
func registerRemotePanel(mux *http.ServeMux) {
	mux.HandleFunc("/api/r/state", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, rState())
	}))
	mux.HandleFunc("/api/r/keepscreen", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 128)).Decode(&in)
		appCfg.KeepScreenOn = in.On
		saveConfig()
		logEv("remote-keepscreen", map[string]any{"on": in.On})
		js(w, rState())
	}))
	mux.HandleFunc("/api/r/keepalive", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 128)).Decode(&in)
		appCfg.KeepRunning = in.On
		saveConfig()
		touchActivity()
		logEv("keepalive-set", map[string]any{"on": in.On})
		js(w, rState())
	}))
	mux.HandleFunc("/api/r/enable", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&in)
		if in.On {
			// منع التفعيل على شبكة عامة، ولو الفحص نفسه فشل بنرفض (مش بنسمح بالشك)
			rMu.Lock()
			modeNow := rMode
			rMu.Unlock()
			if runtime.GOOS == "windows" && modeNow != modeTailnet {
				cats, cerr := netCategory()
				if allow, why := netVerdict(cats, cerr); !allow {
					logEv("remote-refused-network", map[string]any{"why": why})
					js(w, map[string]any{"ok": false, "reason": why, "state": rState()})
					return
				}
			}
			if err := rStart(); err != nil {
				logEv("remote-listen-failed", map[string]any{"err": err.Error()})
				js(w, map[string]any{"ok": false, "reason": errWhy(err), "state": rState()})
				return
			}
		} else {
			rStop("disabled")
		}
		logEv("remote-enable", map[string]any{"on": in.On})
		js(w, map[string]any{"ok": true, "state": rState()})
	}))
	mux.HandleFunc("/api/r/qr", guard(func(w http.ResponseWriter, r *http.Request) {
		rMu.Lock()
		ip, port, on := rBindIP, rPort, rEnabled
		rMu.Unlock()
		if !on || port == 0 || ip == "" {
			jerr(w, http.StatusConflict, "التحكم غير مفعّل")
			return
		}
		png, err := qrcode.Encode(qrURLFor(ip, port), qrcode.Medium, 320)
		if err != nil {
			jerr(w, http.StatusInternalServerError, "تعذّر تجهيز رمز الـQR")
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(png)
	}))
	mux.HandleFunc("/api/r/lock", guard(func(w http.ResponseWriter, r *http.Request) {
		rEnd("panel-lock")
		logEv("remote-lock", nil)
		js(w, rState())
	}))
	// مراقب الشبكة: كل دقيقة بنقارن عناوين الواجهات (رخيص، مفيش عملية)، ولو اتغيرت
	// بنفحص نوع الشبكة فورًا، وكمان فحص كامل كل ١٠ دقايق كضمان. وده شغال طول ما التحكم
	// مفعّل، مش بس لما فيه جلسة: البرنامج ممكن يتنقل لشبكة عامة والجلسة تكون اتقفلت،
	// والبورت يفضل مفتوح.
	go func() {
		lastSig := addrSignature()
		lastFull := time.Now()
		for {
			time.Sleep(netWatchEvery)
			rebindIfIPChanged()
			rMu.Lock()
			on := rEnabled
			rMu.Unlock()
			sig := addrSignature()
			if !on {
				lastSig, lastFull = sig, time.Now()
				continue
			}
			if sig == lastSig && time.Since(lastFull) < netRecheckEvery {
				continue
			}
			lastSig, lastFull = sig, time.Now()
			rMu.Lock()
			modeNow := rMode
			rMu.Unlock()
			if runtime.GOOS != "windows" || modeNow == modeTailnet {
				continue // في وضع tailnet نوع الشبكة مالوش معنى
			}
			cats, err := netCategory()
			if allow, why := netVerdict(cats, err); !allow {
				logEv("remote-auto-off", map[string]any{"why": why})
				rEnd("network-changed")
				rStop("network-changed")
				rMu.Lock()
				rStopWhy = why
				rMu.Unlock()
			}
		}
	}()

	registerTailnetPanel(mux)
	go tsWatch()

	// قفل تلقائي لما الوقت يخلص
	go func() {
		for {
			time.Sleep(2 * time.Second)
			rMu.Lock()
			exp, idle := false, false
			if rSess != nil {
				now := time.Now()
				exp = now.After(rSess.Expires)
				last := rSess.LastInput
				if last.IsZero() {
					last = rSess.Started
				}
				idle = !exp && now.Sub(last) > idleLimit
			}
			rMu.Unlock()
			if exp {
				rEnd("expired")
			} else if idle {
				rEnd("idle")
				rMu.Lock()
				rStopWhy = "أُغلقت الجلسة بعد " + itoa(int(idleLimit.Minutes())) + " دقائق دون أي أمر. وتغيّر الكود."
				rMu.Unlock()
			}
		}
	}()
}

// ===== واجهات الموبايل (على الشبكة المحلية، وبس لما التحكم مفعّل) =====
func remoteMux() *http.ServeMux {
	m := http.NewServeMux()
	serve := func(w http.ResponseWriter, name, ctype string) {
		b, err := uiFS.ReadFile(name)
		if err != nil {
			http.Error(w, "no", 500)
			return
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	}
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/r":
			serve(w, "ui/remote.html", "text/html; charset=utf-8")
		case "/remote.css":
			serve(w, "ui/remote.css", "text/css; charset=utf-8")
		case "/remote.js":
			serve(w, "ui/remote.js", "application/javascript; charset=utf-8")
		default:
			http.NotFound(w, r)
		}
	})
	// whoami: الصفحة بتسأل قبل ما تعرض فورم الكود: الجهاز ده معتمد؟
	// مفيش أي بيانات هنا غير قرار الاعتماد للجهاز اللي بيسأل.
	m.HandleFunc("/api/r/whoami", func(w http.ResponseWriter, r *http.Request) {
		ip := remoteIP(r)
		rMu.Lock()
		on, mode := rEnabled, rMode
		rMu.Unlock()
		if !on {
			js(w, map[string]any{"ok": false, "on": false, "why": "التحكم مغلق على الحاسوب."})
			return
		}
		if mode != modeTailnet {
			js(w, map[string]any{"ok": true, "on": true, "approved": true, "mode": modeLAN})
			return
		}
		// كاش ثانيتين + طلب واحد في نفس الوقت: كل طلب كان بيشغّل عمليتين Tailscale.
		whoamiCacheMu.Lock()
		e, hit := whoamiCache[ip]
		whoamiCacheMu.Unlock()
		if hit && time.Since(e.at) < 2*time.Second {
			js(w, e.body)
			return
		}
		whoamiCacheMu.Lock()
		lk := whoamiLocks[ip]
		if lk == nil {
			lk = &sync.Mutex{}
			whoamiLocks[ip] = lk
		}
		whoamiCacheMu.Unlock()
		lk.Lock()
		defer lk.Unlock()
		whoamiCacheMu.Lock()
		e, hit = whoamiCache[ip]
		whoamiCacheMu.Unlock()
		if hit && time.Since(e.at) < 2*time.Second {
			js(w, e.body)
			return
		}
		v := checkDevice(ip, isApprovedDevice)
		var body map[string]any
		switch v.Code {
		case vOK:
			body = map[string]any{"ok": true, "on": true, "mode": modeTailnet, "approved": true}
		case vNotApproved:
			noteRefused(v)
			// T4: الصفحة العامة ما بتقولش اسم الجهاز ولا سبب الرفض بالتفصيل.
			body = map[string]any{"ok": true, "on": true, "mode": modeTailnet, "approved": false, "needApproval": true}
		default:
			noteRefused(v)
			body = map[string]any{"ok": true, "on": true, "mode": modeTailnet, "approved": false,
				"why": "هذا الجهاز غير مسموح له بالدخول. فاعتماد الأجهزة يتم من الحاسوب نفسه."}
		}
		whoamiCacheMu.Lock()
		whoamiCache[ip] = whoamiEntry{at: time.Now(), body: body}
		whoamiCacheMu.Unlock()
		js(w, body)
	})
	m.HandleFunc("/api/r/auth", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "no", http.StatusMethodNotAllowed)
			return
		}
		ip := remoteIP(r)
		key := ipKey(ip)
		now := time.Now()
		rMu.Lock()
		enabled := rEnabled
		st := authState[key]
		locked := st != nil && now.Before(st.Until)
		rMu.Unlock()
		if !enabled {
			js(w, map[string]any{"ok": false, "why": "التحكم مغلق على الحاسوب. افتح البرنامج واضغط «فعّل التحكم»."})
			return
		}
		if updating.Load() {
			js(w, map[string]any{"ok": false, "why": "البرنامج يتحدّث الآن. انتظر دقيقة وحاول مرة أخرى."})
			return
		}
		// هوية الجهاز بتتحقق مع كل جلسة جديدة: قراءة جديدة من Tailscale،
		// مطابقة العنوان بجهاز على الشبكة، نفس الحساب، والجهاز معتمد بالمعرّف الثابت.
		// الوضع المحلي مالوش علاقة بـTailscale، وبيتحقق بالكود والكوكي زي الأول.
		if locked {
			left := int(time.Until(st.Until).Minutes()) + 1
			js(w, map[string]any{"ok": false, "why": fmt.Sprintf("محاولات كثيرة من هذا الجهاز. انتظر %d دقيقة وحاول مرة أخرى.", left)})
			return
		}
		var devStable, devName string
		rMu.Lock()
		modeNow := rMode
		rMu.Unlock()
		if modeNow == modeTailnet {
			v := checkDevice(ip, isApprovedDevice)
			if v.Code != vOK {
				noteRefused(v)
				bumpIPFail(ip, now)
				logEv("remote-device-refused", map[string]any{"code": v.Code, "name": v.Peer.Name})
				js(w, map[string]any{"ok": false, "why": v.Why, "needApproval": v.Code == vNotApproved})
				return
			}
			if d, ok := approvedByID(v.Peer.StableID); ok && d.OS != "" && v.Peer.OS != "" && !strings.EqualFold(d.OS, v.Peer.OS) {
				logEv("remote-device-os-changed", map[string]any{"from": d.OS, "to": v.Peer.OS})
				js(w, map[string]any{"ok": false, "why": "تغيّر نظام الجهاز منذ اعتماده. يلزم اعتماده من جديد من الحاسوب.", "needApproval": true})
				return
			}
			devStable, devName = v.Peer.StableID, v.Peer.Name
		}
		// جلسة شغالة = مفيش دخول تاني، ومن غير ما نحرق أي كود
		rMu.Lock()
		busy := rSess != nil && now.Before(rSess.Expires)
		rMu.Unlock()
		if busy {
			js(w, map[string]any{"ok": false, "why": "هناك جلسة جارية بالفعل. أغلقها من الحاسوب أو انتظر حتى تنتهي."})
			return
		}
		var in struct{ Code string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&in)
		rMu.Lock()
		codeIn := strings.TrimSpace(in.Code)
		codeOK := !rCodeUsed && codeIn == rCode
		// مش بنحرق الكود غير لما الجلسة تتعمل فعلًا
		if codeOK && !busy {
			rCodeUsed = true
		}
		ok := codeOK
		rotated := false
		if !codeOK {
			s := authState[key]
			if s == nil {
				s = &ipState{}
				authState[key] = s
			}
			s.Fails++
			if s.Fails >= 5 {
				s.Level++
				back := time.Duration(1<<uint(min(s.Level, 4))) * time.Minute // 2،4،8،16 دقيقة
				if back > 16*time.Minute {
					back = 16 * time.Minute
				}
				s.Until = now.Add(back)
				s.Fails = 0
				logEv("remote-auth-locked", map[string]any{"ip": logIP(ip), "minutes": int(back.Minutes())})
			}
			// سقف المحاولات الكلي: بنغيّر الكود بدل ما نقفل التحكم.
			// كده اللي بيحاول يخمّن بيخسر كل تقدّمه، وصاحب الجهاز مش بيتقفل برّه.
			if now.Sub(gLast) > 10*time.Minute {
				gFails = 0
			}
			gLast = now
			gFails++
			if gFails >= codeRotateAfter {
				rCode = rNewCode()
				rCodeUsed = false
				gFails = 0
				rotated = true
				rStopWhy = "كانت هناك محاولات كثيرة على كود التحكم، فتغيّر الكود. والكود الجديد هو الظاهر في اللوحة."
				logEv("remote-code-rotated", nil)
			}
			// تنضيف السجلات القديمة بس — الأقفال الشغالة مبتتمسحش أبدًا
			if len(authState) > 1000 {
				for k, v := range authState {
					if v.Fails == 0 && now.After(v.Until) {
						delete(authState, k)
					}
				}
			}
		} else {
			delete(authState, key)
		}
		rMu.Unlock()
		if !ok {
			logEv("remote-auth-fail", map[string]any{"ip": logIP(ip)})
			if rotated {
				// المحاولة اللي ودّت للتدوير ليها رسالة مختلفة، وإلا المستخدم مش هيفهم
				// إن الكود اللي على الشاشة بقى كود تاني.
				js(w, map[string]any{"ok": false, "rotated": true, "why": "كثرت المحاولات، فتغيّر الكود للأمان. والكود الجديد هو الظاهر على شاشة الحاسوب الآن."})
				return
			}
			js(w, map[string]any{"ok": false, "why": "الكود خطأ أو استُخدم من قبل."})
			return
		}
		s := &rSession{Token: rRandToken(), ClientIP: ip, StableID: devStable, DevName: devName, Started: now, Expires: now.Add(time.Duration(rMin) * time.Minute)}
		rMu.Lock()
		rSess = s
		rStopWhy = "" // أي إشعار قديم (زي «الكود اتغيّر») يختفي مع بداية الجلسة
		rMu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "lr", Value: s.Token, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
		host, _ := os.Hostname()
		logEv("remote-session-start", map[string]any{"ip": logIP(ip), "minutes": rMin, "dev": devName})
		keepAwake(true)
		sz := screenSize()
		js(w, map[string]any{"ok": true, "left": rMin * 60, "w": sz.W, "h": sz.H, "host": host})
	})
	m.HandleFunc("/frame", func(w http.ResponseWriter, r *http.Request) { // احتياطي: صورة واحدة
		if !rAuthed(r) {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		jpg, err := captureJPEG(1280, 60)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(jpg)
	})
	m.HandleFunc("/ws", wsHandler)
	return m
}

// فحص أصل الطلب على الـWebSocket: لازم يكون نفس الصفحة
func originOK(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return false // المتصفح بيبعت Origin دايمًا؛ من غيره الطلب مش من صفحتنا
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// rebindIfIPChanged: لو عنوان الشبكة اتغير، بنقفل المستمع القديم ونفتح على العنوان الجديد.
func rebindIfIPChanged() {
	rMu.Lock()
	on, cur := rEnabled, rBindIP
	rMu.Unlock()
	if !on {
		return
	}
	if currentMode() == modeTailnet {
		return // مراقب Tailscale هو اللي بيتعامل مع تغيّر العنوان في الوضع ده
	}
	now := ipPick()
	if now == "" || now == cur {
		return
	}
	logEv("remote-ip-changed", map[string]any{"from": cur, "to": now})
	rStop("ip-changed")
	if err := rStart(); err != nil {
		logEv("remote-rebind-failed", map[string]any{"err": err.Error()})
		return
	}
	rMu.Lock()
	rStopWhy = "تغيّر عنوان الشبكة. وأُعيد التحكم على العنوان الجديد (" + now + ")، امسح الـQR الجديد من الهاتف."
	rMu.Unlock()
}

// addrSignature: بصمة رخيصة لحالة الشبكة (عناوين IPv4 غير المحلية + حالة الواجهات).
// بتتغير لما الجهاز ينتقل لشبكة تانية، من غير ما نشغّل powershell.
func addrSignature() string {
	ifs, err := net.Interfaces()
	if err != nil {
		return "err"
	}
	var parts []string
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
				parts = append(parts, i.Name+"/"+ipn.IP.String())
			}
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
