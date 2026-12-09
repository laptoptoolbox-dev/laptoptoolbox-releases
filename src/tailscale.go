package main

// ===== التحكم من برة عبر Tailscale =====
// كل حاجة هنا بتقرا من الـCLI المحلي بتاع Tailscale بمسار كامل (مش من PATH)،
// من غير شل، ومن غير أي مدخل من المستخدم كـargument.
// بنتحقق من شكل الـJSON قبل ما نعتمد عليه، ولو الشكل مش معروف بنرفض (مش بنفترض).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	modeLAN     = "lan"
	modeTailnet = "tailnet"

	tsTimeout = 4 * time.Second

	// الحالات اللي بترجع من Tailscale في BackendState
	tsRunning = "Running"
)

// buildTestMode بتتحدد وقت البناء (-ldflags -X main.buildTestMode=1) في بناء الاختبار بس.
// في النسخة اللي بتتبعت: "0"، يعني مفيش أي طريقة من برة تخلّي البرنامج
// ياخد مسار tailscale من متغير بيئة أو يسمح باتصال من نفس اللاب.
var buildTestMode = "0"

func testBuild() bool { return buildTestMode == "1" }

// مسارات التسطيب الرسمية. مسار كامل، ومفيش PATH.
var tsCandidates = []string{
	`C:\Program Files\Tailscale\tailscale.exe`,
	`C:\Program Files (x86)\Tailscale\tailscale.exe`,
	"/usr/bin/tailscale",
	"/usr/local/bin/tailscale",
	"/opt/homebrew/bin/tailscale",
}

// tsBin: مسار الباينري، أو "" لو Tailscale مش مسطّب.
func tsBin() string {
	if testBuild() {
		if p := os.Getenv("LTB_TS_BIN"); p != "" {
			return p
		}
	}
	for _, p := range tsCandidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

var (
	errNoTS  = errors.New("Tailscale غير مثبتة على الحاسوب")
	errBadIP = errors.New("العنوان ليس عنوان IP صحيحًا")
	errShape = errors.New("شكل بيانات Tailscale مختلف عن المتوقع")
)

// tsPeer: جهاز واحد على الشبكة، زي ما Tailscale بتوصفه.
// StableID هو المعرّف الثابت للجهاز (بيبقاله نفس القيمة لو المفتاح اتجدد).
type tsPeer struct {
	StableID string
	NodeID   int64
	Name     string // HostName
	DNSName  string
	OS       string
	UserID   int64
	IPs      []string
	Online   bool
	LastSeen time.Time
	ExitNode bool // الجهاز ده هو الـexit node المختار حاليًا
	Offers   bool // الجهاز ده معروض إنه يبقى exit node
	Routes   []string
	Sharee   bool
}

type tsSnap struct {
	Backend string
	Version string
	Self    tsPeer
	Peers   []tsPeer
	Using   bool // اللاب نفسه شغال على exit node
	Health  []string
	At      time.Time
}

// ---- الشكل الخام اللي بنقراه من status --json ----
// أسماء الحقول دي متأكدين منها من مصدر Tailscale نفسه (ipn/ipnstate/ipnstate.go):
// Status{Version,BackendState,TailscaleIPs,Self,ExitNodeStatus,Health,Peer},
// PeerStatus{ID (ده المعرّف الثابت), NodeID, HostName, DNSName, OS, UserID,
// TailscaleIPs, Online, LastSeen, ExitNode, ExitNodeOption, PrimaryRoutes, ShareeNode}.

type tsPeerJSON struct {
	ID             string   `json:"ID"`
	NodeID         int64    `json:"NodeID"`
	HostName       string   `json:"HostName"`
	DNSName        string   `json:"DNSName"`
	OS             string   `json:"OS"`
	UserID         int64    `json:"UserID"`
	TailscaleIPs   []string `json:"TailscaleIPs"`
	Online         bool     `json:"Online"`
	LastSeen       string   `json:"LastSeen"`
	ExitNode       bool     `json:"ExitNode"`
	ExitNodeOption bool     `json:"ExitNodeOption"`
	PrimaryRoutes  []string `json:"PrimaryRoutes"`
	ShareeNode     bool     `json:"ShareeNode"`
}

type tsStatusJSON struct {
	Version        string                `json:"Version"`
	BackendState   *string               `json:"BackendState"`
	TailscaleIPs   []string              `json:"TailscaleIPs"`
	Self           *tsPeerJSON           `json:"Self"`
	Peer           map[string]tsPeerJSON `json:"Peer"`
	ExitNodeStatus *struct {
		ID string `json:"ID"`
	} `json:"ExitNodeStatus"`
	Health []string `json:"Health"`
}

func toPeer(j tsPeerJSON) tsPeer {
	p := tsPeer{
		StableID: strings.TrimSpace(j.ID),
		NodeID:   j.NodeID,
		Name:     strings.TrimSpace(j.HostName),
		DNSName:  strings.TrimSuffix(strings.TrimSpace(j.DNSName), "."),
		OS:       strings.TrimSpace(j.OS),
		UserID:   j.UserID,
		IPs:      j.TailscaleIPs,
		Online:   j.Online,
		ExitNode: j.ExitNode,
		Offers:   j.ExitNodeOption,
		Routes:   j.PrimaryRoutes,
		Sharee:   j.ShareeNode,
	}
	if p.Name == "" {
		p.Name = p.DNSName
	}
	if t, err := time.Parse(time.RFC3339, j.LastSeen); err == nil {
		p.LastSeen = t
	}
	return p
}

// parseTSStatus: بيفك الـJSON وبيتأكد إن الشكل هو اللي بنعتمد عليه.
// أي حقل أساسي ناقص = خطأ، مش قيمة صفرية.
func parseTSStatus(b []byte) (tsSnap, error) {
	var raw tsStatusJSON
	if err := json.Unmarshal(b, &raw); err != nil {
		return tsSnap{}, fmt.Errorf("%w: %v", errShape, err)
	}
	if raw.BackendState == nil {
		return tsSnap{}, fmt.Errorf("%w: لا يوجد BackendState", errShape)
	}
	s := tsSnap{Backend: *raw.BackendState, Version: raw.Version, Health: raw.Health, At: time.Now()}
	if raw.Self != nil {
		s.Self = toPeer(*raw.Self)
		// Self.TailscaleIPs في status على المستوى الأعلى كمان؛ بناخد اللي موجود
		if len(s.Self.IPs) == 0 {
			s.Self.IPs = raw.TailscaleIPs
		}
	}
	// T2: معرّف حساب صفر معناه حقل ناقص — ما ينفعش يعدّي على إنه «نفس الحساب».
	if raw.Self != nil && s.Self.UserID <= 0 {
		return tsSnap{}, fmt.Errorf("%w: معرّف حساب الحاسوب غير موجود في status", errShape)
	}
	if s.Backend == tsRunning && (raw.Self == nil || len(s.Self.IPs) == 0) {
		return tsSnap{}, fmt.Errorf("%w: الحالة Running لكن لا يوجد عنوان للجهاز", errShape)
	}
	for _, p := range raw.Peer {
		s.Peers = append(s.Peers, toPeer(p))
	}
	s.Using = raw.ExitNodeStatus != nil && raw.ExitNodeStatus.ID != ""
	return s, nil
}

// runTS: بينفّذ الباينري بأرجومنتس ثابتة من الكود، من غير شل ومن غير stdin.
func runTS(args ...string) ([]byte, error) {
	bin := tsBin()
	if bin == "" {
		return nil, errNoTS
	}
	ctx, cancel := context.WithTimeout(context.Background(), tsTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = nil
	hideWindow(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("tailscale: %v", msg)
	}
	return out.Bytes(), nil
}

// tsStatusNow: قراءة جديدة من Tailscale.
func tsStatusNow() (tsSnap, error) {
	b, err := runTS("status", "--json")
	if err != nil {
		return tsSnap{}, err
	}
	return parseTSStatus(b)
}

// tsCached: نفس القراءة بس متخزنة لحد maxAge (اللوحة بتسأل كل ٣ ثواني).
func tsCached(maxAge time.Duration) (tsSnap, error) {
	tsCacheMu.Lock()
	defer tsCacheMu.Unlock()
	if !tsCacheAt.IsZero() && time.Since(tsCacheAt) < maxAge && tsCacheErr == nil {
		return tsCache, nil
	}
	s, err := tsStatusNow()
	tsCache, tsCacheErr, tsCacheAt = s, err, time.Now()
	return s, err
}

// ---- whois: تحسين اختياري فوق status ----
// لو اشتغل، بنقارن المعرّف الثابت اللي جاي منه باللي في status.
// لو اشتغل وطلع مختلف = رفض. لو مشتغلش = مكمّلين على status.

type tsWhoisJSON struct {
	Node *struct {
		ID       int64  `json:"ID"`
		StableID string `json:"StableID"`
		Name     string `json:"Name"`
		User     int64  `json:"User"`
		Hostinfo *struct {
			Hostname string `json:"Hostname"`
			OS       string `json:"OS"`
		} `json:"Hostinfo"`
	} `json:"Node"`
	UserProfile *struct {
		ID        int64  `json:"ID"`
		LoginName string `json:"LoginName"`
	} `json:"UserProfile"`
}

func tsWhois(ip string) (tsPeer, error) {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return tsPeer{}, errBadIP
	}
	b, err := runTS("whois", "--json", parsed.String())
	if err != nil {
		return tsPeer{}, err
	}
	var w tsWhoisJSON
	if err := json.Unmarshal(b, &w); err != nil || w.Node == nil {
		return tsPeer{}, fmt.Errorf("%w: whois", errShape)
	}
	p := tsPeer{StableID: strings.TrimSpace(w.Node.StableID), NodeID: w.Node.ID, Name: strings.TrimSuffix(strings.TrimSpace(w.Node.Name), "."), UserID: w.Node.User}
	if w.Node.Hostinfo != nil {
		p.OS = w.Node.Hostinfo.OS
		if p.Name == "" {
			p.Name = w.Node.Hostinfo.Hostname
		}
	}
	if p.StableID == "" {
		return tsPeer{}, fmt.Errorf("%w: whois لا يوجد StableID", errShape)
	}
	return p, nil
}

// ---- قرارات ----

type devVerdict struct {
	Code string // ok / ts-down / not-on-tailnet / other-account / not-approved
	Peer tsPeer
	Why  string
}

const (
	vOK            = "ok"
	vTSDown        = "ts-down"
	vNotOnTailnet  = "not-on-tailnet"
	vOtherAccount  = "other-account"
	vNotApproved   = "not-approved"
	vShapeMismatch = "shape-mismatch"
)

// tsIPOf: عنوان Tailscale للجهاز (100.x) من قراءة status.
func tsIPOf(s tsSnap) string {
	for _, a := range s.Self.IPs {
		ip := net.ParseIP(strings.TrimSpace(a))
		if ip == nil || ip.To4() == nil {
			continue
		}
		if isTailnetV4(ip.To4()) {
			return ip.To4().String()
		}
	}
	return ""
}

// isTailnetV4: Tailscale بتدّي عناوين من 100.64.0.0/10.
func isTailnetV4(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	return v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127
}

// sameIP: مقارنة عناوين مع مراعاة v4-mapped.
func sameIP(a, b string) bool {
	x, y := net.ParseIP(strings.TrimSpace(a)), net.ParseIP(strings.TrimSpace(b))
	if x == nil || y == nil {
		return false
	}
	return x.Equal(y)
}

// peerByIP: الجهاز صاحب العنوان ده من القراءة الحالية.
func peerByIP(s tsSnap, ip string) (tsPeer, bool) {
	for _, p := range s.Peers {
		for _, a := range p.IPs {
			if sameIP(a, ip) {
				return p, true
			}
		}
	}
	return tsPeer{}, false
}

// checkDevice: هل الجهاز اللي بيتصل ده جهاز معتمد على الشبكة بتاعت صاحب اللاب؟
// القراءة لازم تكون جديدة (مش كاش) لأن ده قرار دخول.
func checkDevice(ip string, approved func(stableID string) bool) devVerdict {
	snap, err := tsStatusNow()
	if err != nil {
		return devVerdict{Code: vTSDown, Why: "لم أستطع قراءة حالة Tailscale على الحاسوب. والتحكم مغلق حتى تعود للعمل."}
	}
	if snap.Backend != tsRunning {
		return devVerdict{Code: vTSDown, Why: tsStateWhy(snap.Backend)}
	}
	if snap.Self.UserID <= 0 {
		return devVerdict{Code: vShapeMismatch, Why: "بيانات Tailscale ناقصة (معرّف حساب الحاسوب غير موجود). رُفض للأمان."}
	}
	p, ok := peerByIP(snap, ip)
	if !ok {
		return devVerdict{Code: vNotOnTailnet, Why: "الجهاز الذي يحاول الدخول ليس على شبكة Tailscale الخاصة بك. والتحكم مغلق."}
	}
	if p.UserID <= 0 {
		return devVerdict{Code: vShapeMismatch, Peer: p, Why: "بيانات الجهاز ناقصة (معرّف الحساب غير موجود). رُفض للأمان."}
	}
	if p.UserID != snap.Self.UserID {
		return devVerdict{Code: vOtherAccount, Peer: p, Why: "هذا الجهاز على حساب Tailscale آخر، لا حسابك. رُفض."}
	}
	// تحسين: لو whois اشتغل وطلع معرّف مختلف، بنرفض (الشك مش سبب للسماح)
	if w, err := tsWhois(ip); err == nil && w.StableID != "" && p.StableID != "" && w.StableID != p.StableID {
		return devVerdict{Code: vShapeMismatch, Peer: p, Why: "بيانات الجهاز من Tailscale غير متطابقة (whois وstatus). رُفض للأمان."}
	}
	if !approved(p.StableID) {
		return devVerdict{Code: vNotApproved, Peer: p, Why: "هذا الجهاز غير معتمد على الحاسوب بعد. افتح البرنامج على الحاسوب واضغط «اعتمد» بجانب اسمه."}
	}
	return devVerdict{Code: vOK, Peer: p}
}

func tsStateWhy(state string) string {
	switch state {
	case "NeedsLogin":
		return "Tailscale مثبتة لكنها غير مسجّلة الدخول. سجّل الدخول من أيقونة Tailscale في شريط المهام."
	case "NeedsMachineAuth":
		return "جهاز الحاسوب بانتظار موافقة من لوحة تحكم Tailscale."
	case "Stopped", "NoState":
		return "خدمة Tailscale متوقفة. افتح Tailscale واجعلها متصلة."
	default:
		return "Tailscale غير متصلة الآن (" + state + ")، والتحكم من الخارج مغلق."
	}
}

// tsWarnings: تحذيرات بتتعرض للمستخدم عن وضع الشبكة.
// اللاب اللي بيعلن routes أو يبقى exit node معناها إنه بيمرّر ترافيك أجهزة تانية.
func tsWarnings(s tsSnap) []string {
	var w []string
	if s.Self.Offers {
		w = append(w, "هذا الحاسوب معروض كـexit node على Tailscale: فقد تمرّ أجهزة أخرى على الشبكة بإنترنتها عبره. أوقفه من Tailscale إلا إذا أردته.")
	}
	if len(s.Self.Routes) > 0 {
		w = append(w, "هذا الحاسوب يعلن subnet routes ("+strings.Join(s.Self.Routes, ", ")+")، أي أنه يوصّل شبكتك بأجهزة أخرى على الـtailnet. راجعها من Tailscale.")
	}
	if s.Using {
		w = append(w, "الحاسوب نفسه يعمل على exit node. والتحكم من الخارج يعمل عاديًا، لكن اعلم أن حركة مروره خارجة من الجهاز الآخر.")
	}
	for _, h := range s.Health {
		if strings.TrimSpace(h) != "" {
			w = append(w, "Tailscale: "+h)
			break
		}
	}
	return w
}

// osLabel: اسم النظام بالعربي للعرض.
func osLabel(os string) string {
	switch strings.ToLower(strings.TrimSpace(os)) {
	case "ios":
		return "آيفون"
	case "android":
		return "أندرويد"
	case "windows":
		return "ويندوز"
	case "macos":
		return "ماك"
	case "linux":
		return "لينكس"
	case "":
		return "نظام غير معروف"
	}
	return os
}
