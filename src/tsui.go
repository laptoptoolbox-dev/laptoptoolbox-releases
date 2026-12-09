package main

// ===== لوحة التحكم من برة: حالة الأجهزة، الاعتماد، والمراقبة =====
// الموافقة على أي جهاز بتحصل بإيد المستخدم من اللوحة المحلية على اللاب.
// مفيش اعتماد تلقائي لأي جهاز، ولا اعتماد لجهاز على حساب Tailscale تاني.

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type approvedDev struct {
	StableID string `json:"stableId"`
	Name     string `json:"name"`
	OS       string `json:"os"`
	AddedAt  string `json:"addedAt"`
}

type pendingDev struct {
	StableID string
	Name     string
	OS       string
	At       time.Time
}

type devAlert struct {
	Name string
	OS   string
	Code string
	At   time.Time
}

const (
	maxApproved = 10
	maxAlerts   = 10
)

var (
	devMu   sync.Mutex
	pending = map[string]pendingDev{}
	alerts  []devAlert

	tsCacheMu  sync.Mutex
	tsCache    tsSnap
	tsCacheErr error
	tsCacheAt  time.Time

	// rMode: الوضع الحالي للمستمع. المحلي هو الافتراضي دايمًا.
	rMode = modeLAN

	selfRefuseLast atomic.Int64
)

func itoa(n int) string { return fmt.Sprintf("%d", n) }

func currentMode() string {
	rMu.Lock()
	m := rMode
	rMu.Unlock()
	if m != modeTailnet {
		return modeLAN
	}
	return modeTailnet
}

func setMode(m string) {
	if m != modeTailnet {
		m = modeLAN
	}
	rMu.Lock()
	rMode = m
	rMu.Unlock()
	appCfg.RemoteMode = m
	saveConfig()
}

// ===== قائمة الأجهزة المعتمدة =====

// approvedByID: بيانات الجهاز المعتمد (الاسم والنظام وقت الاعتماد).
func approvedByID(stableID string) (approvedDev, bool) {
	devMu.Lock()
	defer devMu.Unlock()
	for _, d := range appCfg.Approved {
		if d.StableID == stableID {
			return d, true
		}
	}
	return approvedDev{}, false
}

func isApprovedDevice(stableID string) bool {
	if strings.TrimSpace(stableID) == "" {
		return false
	}
	devMu.Lock()
	defer devMu.Unlock()
	for _, d := range appCfg.Approved {
		if d.StableID == stableID {
			return true
		}
	}
	return false
}

func approvedList() []approvedDev {
	devMu.Lock()
	defer devMu.Unlock()
	out := make([]approvedDev, len(appCfg.Approved))
	copy(out, appCfg.Approved)
	return out
}

func approveDevice(stableID string) (bool, string) {
	stableID = strings.TrimSpace(stableID)
	if stableID == "" {
		return false, "لا يوجد جهاز محدد."
	}
	snap, err := tsStatusNow()
	if err != nil {
		return false, "لم أستطع قراءة حالة Tailscale الآن، فلن أعتمد جهازًا وأنا غير متأكد."
	}
	var found tsPeer
	ok := false
	for _, p := range snap.Peers {
		if p.StableID == stableID {
			found, ok = p, true
			break
		}
	}
	if !ok {
		return false, "الجهاز غير موجود على الشبكة الآن."
	}
	if found.UserID != snap.Self.UserID {
		return false, "هذا الجهاز على حساب Tailscale آخر، ولا يمكن اعتماده من هنا."
	}
	devMu.Lock()
	defer devMu.Unlock()
	for _, d := range appCfg.Approved {
		if d.StableID == stableID {
			return true, ""
		}
	}
	if len(appCfg.Approved) >= maxApproved {
		return false, "بلغ عدد الأجهزة المعتمدة الحد. انسَ جهازًا قديمًا أولًا."
	}
	appCfg.Approved = append(appCfg.Approved, approvedDev{
		StableID: stableID,
		Name:     found.Name,
		OS:       found.OS,
		AddedAt:  time.Now().Format(time.RFC3339),
	})
	delete(pending, stableID)
	saveConfig()
	resetWhoamiCache()
	logEv("remote-device-approved", map[string]any{"name": found.Name, "os": found.OS, "stable": stableID})
	return true, ""
}

// forgetDevices: بتمسح جهاز واحد أو كلهم. لو الجهاز اللي عليه الجلسة الحالية اتنسى،
// الجلسة تتقفل فورًا والكود يتغيّر.
func forgetDevices(stableID string, all bool) int {
	devMu.Lock()
	keep := appCfg.Approved[:0]
	removed := 0
	for _, d := range appCfg.Approved {
		if all || d.StableID == stableID {
			removed++
			logEv("remote-device-forgotten", map[string]any{"name": d.Name, "stable": d.StableID})
			continue
		}
		keep = append(keep, d)
	}
	appCfg.Approved = keep
	if all {
		pending = map[string]pendingDev{}
		alerts = nil
	} else {
		delete(pending, stableID)
	}
	saveConfig()
	devMu.Unlock()
	resetWhoamiCache()
	if removed > 0 {
		rMu.Lock()
		s := rSess
		hit := s != nil && (all || s.StableID == stableID || s.StableID == "")
		rMu.Unlock()
		if hit {
			rEnd("device-forgotten")
		} else if all {
			rEnd("re-pair")
		}
	}
	return removed
}

// ===== تسجيل المحاولات المرفوضة (بدون أي عنوان في السجل) =====

func noteRefused(v devVerdict) {
	devMu.Lock()
	defer devMu.Unlock()
	if v.Code == vNotApproved && v.Peer.StableID != "" {
		pending[v.Peer.StableID] = pendingDev{StableID: v.Peer.StableID, Name: v.Peer.Name, OS: v.Peer.OS, At: time.Now()}
	}
	alerts = append(alerts, devAlert{Name: v.Peer.Name, OS: v.Peer.OS, Code: v.Code, At: time.Now()})
	if len(alerts) > maxAlerts {
		alerts = alerts[len(alerts)-maxAlerts:]
	}
}

func pendingList() []pendingDev {
	devMu.Lock()
	defer devMu.Unlock()
	out := make([]pendingDev, 0, len(pending))
	for _, p := range pending {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

func alertList() []devAlert {
	devMu.Lock()
	defer devMu.Unlock()
	out := make([]devAlert, len(alerts))
	copy(out, alerts)
	return out
}

// ===== عرض الحالة في اللوحة =====

func tsWhen(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	if time.Since(t) < 24*time.Hour {
		return t.Local().Format("15:04")
	}
	return t.Local().Format("02/01 15:04")
}

// tsPanelInfo: كل اللي اللوحة محتاجاه عن Tailscale. مفيش أي عنوان في السجل،
// العنوان بيتعرض في الواجهة بس.
func tsPanelInfo() map[string]any {
	out := map[string]any{"bin": tsBin() != ""}
	snap, err := tsCached(2 * time.Second)
	if !out["bin"].(bool) {
		out["state"] = "not-installed"
		return out
	}
	if err != nil {
		out["state"] = "error"
		out["why"] = "لا أستطيع قراءة حالة Tailscale: " + err.Error()
		return out
	}
	out["backend"] = snap.Backend
	out["version"] = snap.Version
	out["selfip"] = tsIPOf(snap)
	out["selfname"] = snap.Self.Name
	if snap.Backend != tsRunning {
		out["state"] = "not-running"
		out["why"] = tsStateWhy(snap.Backend)
	} else if tsIPOf(snap) == "" {
		out["state"] = "no-address"
		out["why"] = "Tailscale شغالة بس مفيش عنوان 100.x للاب. جرّب تعيد تشغيل Tailscale."
	} else {
		out["state"] = "ready"
	}
	out["warn"] = tsWarnings(snap)
	devs := []map[string]any{}
	for _, p := range snap.Peers {
		devs = append(devs, map[string]any{
			"stable":   p.StableID,
			"name":     p.Name,
			"os":       osLabel(p.OS),
			"online":   p.Online,
			"seen":     tsWhen(p.LastSeen),
			"mine":     p.UserID == snap.Self.UserID,
			"approved": isApprovedDevice(p.StableID),
			"shared":   p.Sharee,
		})
	}
	sort.Slice(devs, func(i, j int) bool {
		if devs[i]["approved"] != devs[j]["approved"] {
			return devs[i]["approved"].(bool)
		}
		return devs[i]["online"].(bool)
	})
	out["devices"] = devs
	pend := []map[string]any{}
	for _, p := range pendingList() {
		pend = append(pend, map[string]any{"stable": p.StableID, "name": p.Name, "os": osLabel(p.OS), "at": tsWhen(p.At)})
	}
	out["pending"] = pend
	al := []map[string]any{}
	for _, a := range alertList() {
		al = append(al, map[string]any{"name": a.Name, "os": osLabel(a.OS), "code": a.Code, "at": tsWhen(a.At)})
	}
	out["alerts"] = al
	ap := []map[string]any{}
	for _, d := range approvedList() {
		ap = append(ap, map[string]any{"stable": d.StableID, "name": d.Name, "os": osLabel(d.OS), "added": d.AddedAt})
	}
	out["approved"] = ap
	return out
}

// ===== منع الاتصال من نفس اللاب =====

// selfConn: الاتصال جاي من اللاب نفسه (لوب باك أو أي عنوان من عناوينه، بما فيها عنوان Tailscale).
// أي برنامج على اللاب يقدر يوصل لعنوانه، فده مش تحكم عن بُعد.
func selfConn(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return true // مصدر مش معروف = مرفوض
	}
	if ip.IsLoopback() {
		return true
	}
	for _, l := range localIPs() {
		if l.Equal(ip) {
			return true
		}
	}
	return false
}

// selfAllowed: الاستثناء ده موجود في بناء الاختبار بس (buildTestMode)،
// ومحتاج كمان متغير بيئة صريح. النسخة اللي بتتبعت مابتعرفوش خالص.
func selfAllowed() bool {
	return testBuild() && os.Getenv("LTB_TEST_ALLOW_SELF") == "1"
}

func noSelfConn(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if selfConn(r) && !selfAllowed() {
			now := time.Now().Unix()
			if last := selfRefuseLast.Load(); now-last >= 10 {
				selfRefuseLast.Store(now)
				logEv("remote-self-conn-refused", map[string]any{"path": r.URL.Path})
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, "التحكم من جهاز آخر فقط. فالبرنامج يرفض أي اتصال آتٍ من الحاسوب نفسه.\n")
			return
		}
		h.ServeHTTP(w, r)
	})
}

// bindAddr: في بناء الاختبار بس بنستمع على عنوان محلي بدل عنوان Tailscale
// (جهاز الاختبار مالوش عنوان 100.x). العنوان المعروض والـQR بيفضلوا عنوان Tailscale،
// والنسخة اللي بتتبعت مابتعرفش المتغير ده خالص.
func bindAddr(ip string) string {
	if testBuild() {
		if v := strings.TrimSpace(os.Getenv("LTB_BIND_IP")); v != "" {
			return v
		}
	}
	return ip
}

// logIP: عنوان Tailscale الداخلي ممنوع يدخل أي سجل. بيتعرض في الواجهة بس.
func logIP(ip string) string {
	if ip == "" {
		return ""
	}
	if p := net.ParseIP(strings.TrimSpace(ip)); p != nil && isTailnetV4(p.To4()) {
		return ""
	}
	return ip
}

// ===== المراقبة: tailscaled وقع أو الجهاز خرج =====

// verdictFromSnap: نفس قرار checkDevice بس على قراءة موجودة (للمراجعة الدورية).
func verdictFromSnap(snap tsSnap, err error, ip string) devVerdict {
	if err != nil {
		return devVerdict{Code: vTSDown, Why: "لم أستطع قراءة حالة Tailscale على الحاسوب."}
	}
	if snap.Backend != tsRunning {
		return devVerdict{Code: vTSDown, Why: tsStateWhy(snap.Backend)}
	}
	p, ok := peerByIP(snap, ip)
	if !ok {
		return devVerdict{Code: vNotOnTailnet, Why: "الجهاز الذي عليه الجلسة ليس على الشبكة."}
	}
	if p.UserID != snap.Self.UserID {
		return devVerdict{Code: vOtherAccount, Peer: p, Why: "أصبح الجهاز على حساب آخر."}
	}
	if !isApprovedDevice(p.StableID) {
		return devVerdict{Code: vNotApproved, Peer: p, Why: "نُسيَ الجهاز من قائمة الأجهزة المعتمدة."}
	}
	return devVerdict{Code: vOK, Peer: p}
}

// tsWatch: كل ٣ ثواني طول ما التحكم من برة مفعّل.
// tailscaled وقع أو العنوان راح → المستمع والجلسة يتقفلوا فورًا.
// الجهاز بتاع الجلسة خرج أو اتنسي أو اتغيّر → الجلسة تتقفل.
func tsWatch() {
	for {
		time.Sleep(3 * time.Second)
		rMu.Lock()
		on, mode, sess, bind := rEnabled, rMode, rSess, rBindIP
		rMu.Unlock()
		if !on || mode != modeTailnet {
			continue
		}
		snap, err := tsStatusNow()
		if err != nil || snap.Backend != tsRunning || tsIPOf(snap) == "" {
			why := "توقفت خدمة Tailscale أو أنها غير متصلة، فأُغلق التحكم من الخارج."
			if err == nil && snap.Backend != tsRunning {
				why = tsStateWhy(snap.Backend)
			}
			logEv("remote-tailnet-down", map[string]any{"why": why})
			rEnd("tailnet-down")
			rStop("tailnet-down")
			rMu.Lock()
			rStopWhy = why
			rMu.Unlock()
			continue
		}
		ip := tsIPOf(snap)
		if bind != "" && !sameIP(bind, ip) {
			logEv("remote-tailnet-ip-changed", nil)
			rEnd("tailnet-ip-changed")
			rStop("tailnet-ip-changed")
			rMu.Lock()
			rStopWhy = "تغيّر عنوان Tailscale الخاص بالحاسوب. فعّل التحكم من الخارج مرة أخرى وامسح الـQR الجديد."
			rMu.Unlock()
			continue
		}
		if sess != nil && time.Now().Before(sess.Expires) {
			v := verdictFromSnap(snap, nil, sess.ClientIP)
			if v.Code != vOK || (sess.StableID != "" && v.Peer.StableID != sess.StableID) {
				logEv("remote-session-device-gone", map[string]any{"why": v.Why})
				rEnd("device-left")
				rMu.Lock()
				rStopWhy = "الجهاز الذي عليه الجلسة خرج من الشبكة أو تغيّر، فأُغلقت الجلسة."
				rMu.Unlock()
			}
		}
	}
}

// ===== واجهات اللوحة للوضع الخارجي =====

func registerTailnetPanel(mux *http.ServeMux) {
	mux.HandleFunc("/api/r/mode", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Mode string `json:"Mode"`
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&in)
		m := modeLAN
		if in.Mode == modeTailnet {
			m = modeTailnet
		}
		if m != currentMode() {
			// تغيير الوضع بيقفل أي حاجة شغالة، ولازم المستخدم يفعّل تاني بنفسه
			rEnd("mode-changed")
			rStop("mode-changed")
			setMode(m)
			rMu.Lock()
			rStopWhy = ""
			rMu.Unlock()
			logEv("remote-mode", map[string]any{"mode": m})
		}
		js(w, rState())
	}))
	mux.HandleFunc("/api/r/approve", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Stable string `json:"Stable"`
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&in)
		ok, why := approveDevice(in.Stable)
		js(w, map[string]any{"ok": ok, "reason": why, "state": rState()})
	}))
	mux.HandleFunc("/api/r/forget", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Stable string `json:"Stable"`
			All    bool   `json:"All"`
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&in)
		n := forgetDevices(in.Stable, in.All)
		logEv("remote-forget", map[string]any{"count": n, "all": in.All})
		js(w, map[string]any{"ok": true, "removed": n, "state": rState()})
	}))
}
