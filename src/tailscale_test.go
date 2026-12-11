package main

// اختبارات وضع التحكم من برة. كل الشكل هنا مبني على أسماء الحقول الحقيقية
// من مصدر Tailscale (ipn/ipnstate/ipnstate.go وclient/tailscale/apitype/apitype.go).

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const sampleStatus = `{
  "Version": "1.90.1-t123",
  "TUN": true,
  "BackendState": "Running",
  "HaveNodeKey": true,
  "TailscaleIPs": ["100.101.102.103"],
  "Self": {
    "ID": "nLAPTOP123CNTRL",
    "NodeID": 4242,
    "PublicKey": "nodekey:aaaa",
    "HostName": "devuser-laptop",
    "DNSName": "devuser-laptop.tail1234.ts.net.",
    "OS": "windows",
    "UserID": 111,
    "TailscaleIPs": ["100.101.102.103"],
    "Online": true,
    "ExitNode": false,
    "ExitNodeOption": false
  },
  "Peer": {
    "nodekey:bbbb": {
      "ID": "nPHONE456CNTRL",
      "NodeID": 5151,
      "PublicKey": "nodekey:bbbb",
      "HostName": "devuser-phone",
      "DNSName": "devuser-phone.tail1234.ts.net.",
      "OS": "iOS",
      "UserID": 111,
      "TailscaleIPs": ["100.101.102.104"],
      "Online": true,
      "LastSeen": "0001-01-01T00:00:00Z",
      "ExitNode": false,
      "ExitNodeOption": false
    },
    "nodekey:cccc": {
      "ID": "nOTHER789CNTRL",
      "NodeID": 6161,
      "PublicKey": "nodekey:cccc",
      "HostName": "someone-else",
      "OS": "android",
      "UserID": 222,
      "TailscaleIPs": ["100.101.102.105"],
      "Online": false,
      "LastSeen": "2026-12-08T12:00:00Z"
    }
  },
  "User": {"111": {"ID": 111, "LoginName": "devuser@example.com"}},
  "Health": []
}`

const sampleWhois = `{"Node":{"ID":5151,"StableID":"nPHONE456CNTRL","Name":"devuser-phone.tail1234.ts.net.","User":111,"Hostinfo":{"Hostname":"devuser-phone","OS":"iOS"}},"UserProfile":{"ID":111,"LoginName":"devuser@example.com"},"CapMap":null}`

func TestParseStatusRealShape(t *testing.T) {
	s, err := parseTSStatus([]byte(sampleStatus))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if s.Backend != tsRunning {
		t.Fatalf("backend %q", s.Backend)
	}
	if got := tsIPOf(s); got != "100.101.102.103" {
		t.Fatalf("self ip %q", got)
	}
	if s.Self.StableID != "nLAPTOP123CNTRL" || s.Self.UserID != 111 || s.Self.OS != "windows" {
		t.Fatalf("self %+v", s.Self)
	}
	if len(s.Peers) != 2 {
		t.Fatalf("peers %d", len(s.Peers))
	}
	p, ok := peerByIP(s, "100.101.102.104")
	if !ok {
		t.Fatal("phone not found by ip")
	}
	if p.StableID != "nPHONE456CNTRL" || p.Name != "devuser-phone" || p.OS != "iOS" || !p.Online || p.UserID != 111 {
		t.Fatalf("phone %+v", p)
	}
	if _, ok := peerByIP(s, "::ffff:100.101.102.104"); !ok {
		t.Fatal("v4-mapped lookup failed")
	}
	other, ok := peerByIP(s, "100.101.102.105")
	if !ok || other.UserID != 222 || other.Online {
		t.Fatalf("other %+v", other)
	}
	if other.LastSeen.IsZero() {
		t.Fatal("LastSeen not parsed")
	}
}

func TestParseStatusShapeErrors(t *testing.T) {
	cases := map[string]string{
		"مفيش BackendState": `{"Self":{"TailscaleIPs":["100.1.2.3"]}}`,
		"Running بلا Self":  `{"BackendState":"Running"}`,
		"Running بلا عنوان": `{"BackendState":"Running","Self":{"ID":"n1"}}`,
		"مش JSON":           `not json`,
	}
	for name, body := range cases {
		if _, err := parseTSStatus([]byte(body)); err == nil {
			t.Fatalf("%s: مرّ من غير خطأ", name)
		}
	}
	if _, err := parseTSStatus([]byte(`{"BackendState":"Stopped"}`)); err != nil {
		t.Fatalf("stopped: %v", err)
	}
}

func TestTsIPOfRejectsNonTailnet(t *testing.T) {
	var s tsSnap
	s.Self.IPs = []string{"192.168.1.7", "fe80::1"}
	if got := tsIPOf(s); got != "" {
		t.Fatalf("accepted non-tailnet address %q", got)
	}
	s.Self.IPs = []string{"192.168.1.7", "100.64.0.9"}
	if got := tsIPOf(s); got != "100.64.0.9" {
		t.Fatalf("got %q", got)
	}
}

func TestVerdictFromSnap(t *testing.T) {
	s, err := parseTSStatus([]byte(sampleStatus))
	if err != nil {
		t.Fatal(err)
	}
	appCfg.Approved = []approvedDev{{StableID: "nPHONE456CNTRL", Name: "devuser-phone"}}
	defer func() { appCfg.Approved = nil }()

	if v := verdictFromSnap(s, nil, "100.101.102.104"); v.Code != vOK || v.Peer.StableID != "nPHONE456CNTRL" {
		t.Fatalf("approved device: %+v", v)
	}
	if v := verdictFromSnap(s, nil, "100.101.102.105"); v.Code != vOtherAccount {
		t.Fatalf("other account: %+v", v)
	}
	if v := verdictFromSnap(s, nil, "100.101.102.200"); v.Code != vNotOnTailnet {
		t.Fatalf("unknown device: %+v", v)
	}
	if v := verdictFromSnap(s, errNoTS, "100.101.102.104"); v.Code != vTSDown || v.Why == "" {
		t.Fatalf("ts down: %+v", v)
	}
	stopped := s
	stopped.Backend = "NeedsLogin"
	if v := verdictFromSnap(stopped, nil, "100.101.102.104"); v.Code != vTSDown || v.Why == "" {
		t.Fatalf("needs login: %+v", v)
	}
	appCfg.Approved = nil
	if v := verdictFromSnap(s, nil, "100.101.102.104"); v.Code != vNotApproved {
		t.Fatalf("no approval list: %+v", v)
	}
}

func TestTsWarnings(t *testing.T) {
	var s tsSnap
	if w := tsWarnings(s); len(w) != 0 {
		t.Fatalf("clean netmap produced warnings: %v", w)
	}
	s.Self.Offers = true
	if w := tsWarnings(s); len(w) == 0 || !strings.Contains(strings.Join(w, " "), "exit node") {
		t.Fatalf("exit node warning missing: %v", w)
	}
	s = tsSnap{}
	s.Self.Routes = []string{"192.168.1.0/24"}
	if w := tsWarnings(s); len(w) == 0 || !strings.Contains(strings.Join(w, " "), "192.168.1.0/24") {
		t.Fatalf("subnet routes warning missing: %v", w)
	}
	s = tsSnap{}
	s.Using = true
	if w := tsWarnings(s); len(w) == 0 {
		t.Fatal("exit node in use not reported")
	}
}

func TestLogIPHidesTailnet(t *testing.T) {
	if got := logIP("100.101.102.103"); got != "" {
		t.Fatalf("tailnet address leaked into log: %q", got)
	}
	if got := logIP("192.168.1.5"); got != "192.168.1.5" {
		t.Fatalf("lan address lost: %q", got)
	}
	if got := logIP(""); got != "" {
		t.Fatalf("empty: %q", got)
	}
}

func fakeTS(t *testing.T, statusBody, whoisBody string, statusExit int) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("السكربت الوهمي بيتكتب sh — على ويندوز مفيش sh، فالمسار ده مش بيتختبر هنا")
	}
	dir := t.TempDir()
	sp := filepath.Join(dir, "status.json")
	wp := filepath.Join(dir, "whois.json")
	os.WriteFile(sp, []byte(statusBody), 0o600)
	os.WriteFile(wp, []byte(whoisBody), 0o600)
	script := filepath.Join(dir, "tailscale")
	body := "#!/bin/sh\n"
	body += "if [ \"$1\" = status ] && [ \"$2\" = --json ]; then\n"
	if statusExit != 0 {
		body += "  echo 'tailscaled is not running' >&2\n  exit " + itoa(statusExit) + "\nfi\n"
	} else {
		body += "  cat '" + sp + "'\n  exit 0\nfi\n"
	}
	body += "if [ \"$1\" = whois ] && [ \"$2\" = --json ] && [ -n \"$3\" ]; then\n  cat '" + wp + "'\n  exit 0\nfi\n"
	body += "echo bad-args >&2\nexit 9\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return script
}

func withFakeTS(t *testing.T, script string) {
	t.Helper()
	oldMode := buildTestMode
	buildTestMode = "1"
	oldBin, hadBin := os.LookupEnv("LTB_TS_BIN")
	os.Setenv("LTB_TS_BIN", script)
	t.Cleanup(func() {
		buildTestMode = oldMode
		if hadBin {
			os.Setenv("LTB_TS_BIN", oldBin)
		} else {
			os.Unsetenv("LTB_TS_BIN")
		}
	})
}

func TestFakeBinaryStatus(t *testing.T) {
	withFakeTS(t, fakeTS(t, sampleStatus, sampleWhois, 0))
	s, err := tsStatusNow()
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if s.Self.Name != "devuser-laptop" || tsIPOf(s) != "100.101.102.103" {
		t.Fatalf("snap %+v", s)
	}
	w, err := tsWhois("100.101.102.104")
	if err != nil {
		t.Fatalf("whois: %v", err)
	}
	if w.StableID != "nPHONE456CNTRL" || w.OS != "iOS" || w.UserID != 111 {
		t.Fatalf("whois %+v", w)
	}
	if _, err := tsWhois("مش عنوان"); err == nil {
		t.Fatal("non-IP accepted as whois argument")
	}
}

func TestFakeBinaryDown(t *testing.T) {
	withFakeTS(t, fakeTS(t, "", "", 1))
	if _, err := tsStatusNow(); err == nil {
		t.Fatal("tailscaled down reported as ok")
	}
}

func TestCheckDeviceWithFakeBinary(t *testing.T) {
	withFakeTS(t, fakeTS(t, sampleStatus, sampleWhois, 0))
	yes := func(string) bool { return true }
	no := func(string) bool { return false }
	if v := checkDevice("100.101.102.104", yes); v.Code != vOK {
		t.Fatalf("approved: %+v", v)
	}
	if v := checkDevice("100.101.102.104", no); v.Code != vNotApproved {
		t.Fatalf("unapproved: %+v", v)
	}
	if v := checkDevice("100.101.102.105", yes); v.Code != vOtherAccount {
		t.Fatalf("other account: %+v", v)
	}
	if v := checkDevice("100.101.102.250", yes); v.Code != vNotOnTailnet {
		t.Fatalf("unknown: %+v", v)
	}
	withFakeTS(t, fakeTS(t, sampleStatus, `{"Node":{"StableID":"nDIFFERENT"},"UserProfile":{"ID":111}}`, 0))
	if v := checkDevice("100.101.102.104", yes); v.Code != vShapeMismatch {
		t.Fatalf("whois mismatch not refused: %+v", v)
	}
}

func TestNoTailscaleInstalled(t *testing.T) {
	if tsBin() != "" {
		t.Skip("Tailscale مسطّب على جهاز الاختبار")
	}
	if _, err := tsStatusNow(); err == nil {
		t.Fatal("status worked without a binary")
	}
}

func TestSelfConn(t *testing.T) {
	mk := func(addr string) bool {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = addr
		return selfConn(r)
	}
	if !mk("127.0.0.1:5000") {
		t.Fatal("loopback accepted")
	}
	if !mk("[::1]:5000") {
		t.Fatal("ipv6 loopback accepted")
	}
	if !mk("127.0.0.2:5000") {
		t.Fatal("127.0.0.2 accepted")
	}
	if mk("10.11.12.13:5000") {
		t.Fatal("remote address refused")
	}
	if !mk("مش-عنوان:1") {
		t.Fatal("unknown source accepted")
	}
	for _, ip := range localIPs() {
		if !mk(ip.String() + ":5555") {
			t.Fatalf("own address %s accepted", ip)
		}
	}
}

func TestSelfAllowedOnlyInTestBuild(t *testing.T) {
	if selfAllowed() {
		t.Fatal("self connections allowed in a normal build")
	}
	old := buildTestMode
	buildTestMode = "1"
	defer func() { buildTestMode = old }()
	os.Setenv("LTB_TEST_ALLOW_SELF", "1")
	defer os.Unsetenv("LTB_TEST_ALLOW_SELF")
	if !selfAllowed() {
		t.Fatal("test build did not honour the explicit env flag")
	}
	os.Unsetenv("LTB_TEST_ALLOW_SELF")
	if selfAllowed() {
		t.Fatal("test build allowed self connections without the env flag")
	}
}

func TestApproveRequiresRealDevice(t *testing.T) {
	withFakeTS(t, fakeTS(t, sampleStatus, sampleWhois, 0))
	appCfg.Approved = nil
	defer func() { appCfg.Approved = nil }()
	if ok, why := approveDevice(""); ok || why == "" {
		t.Fatal("empty id approved")
	}
	if ok, why := approveDevice("nDOESNOTEXIST"); ok || why == "" {
		t.Fatal("unknown device approved")
	}
	if ok, _ := approveDevice("nOTHER789CNTRL"); ok {
		t.Fatal("device from another account approved")
	}
	if ok, _ := approveDevice("nLAPTOP123CNTRL"); ok {
		t.Fatal("the laptop itself was approved")
	}
	if ok, why := approveDevice("nPHONE456CNTRL"); !ok {
		t.Fatalf("phone not approved: %s", why)
	}
	if !isApprovedDevice("nPHONE456CNTRL") {
		t.Fatal("approval not stored")
	}
	if n := forgetDevices("nPHONE456CNTRL", false); n != 1 {
		t.Fatalf("forget removed %d", n)
	}
	if isApprovedDevice("nPHONE456CNTRL") {
		t.Fatal("forgotten device still approved")
	}
}

func TestApprovedListCap(t *testing.T) {
	appCfg.Approved = nil
	defer func() { appCfg.Approved = nil }()
	for i := 0; i < maxApproved; i++ {
		appCfg.Approved = append(appCfg.Approved, approvedDev{StableID: "n" + itoa(i), Name: "d"})
	}
	withFakeTS(t, fakeTS(t, sampleStatus, sampleWhois, 0))
	if ok, why := approveDevice("nPHONE456CNTRL"); ok || !strings.Contains(why, "الحد") {
		t.Fatalf("cap not enforced: %v %s", ok, why)
	}
}

func TestForgetAllEndsSession(t *testing.T) {
	appCfg.Approved = []approvedDev{{StableID: "nPHONE456CNTRL", Name: "devuser-phone"}}
	defer func() { appCfg.Approved = nil }()
	rMu.Lock()
	rSess = &rSession{Token: "t", ClientIP: "100.101.102.104", StableID: "nPHONE456CNTRL", Started: time.Now(), Expires: time.Now().Add(10 * time.Minute)}
	rCode = "12345678"
	rMu.Unlock()
	defer func() { rMu.Lock(); rSess = nil; rMu.Unlock() }()
	forgetDevices("", true)
	rMu.Lock()
	sess := rSess
	rMu.Unlock()
	if sess != nil {
		t.Fatal("session survived forget-all")
	}
	if isApprovedDevice("nPHONE456CNTRL") {
		t.Fatal("device survived forget-all")
	}
}

// T2: معرّف حساب صفر في status = حقل ناقص، مش «نفس الحساب».
func TestParseStatusRejectsZeroUserID(t *testing.T) {
	zeroed := strings.Replace(sampleStatus, `"UserID": 111`, `"UserID": 0`, 1)
	if _, err := parseTSStatus([]byte(zeroed)); err == nil {
		t.Fatal("UserID صفر عدّى")
	}
}
