package main

// اختبار مسار المستخدم على الـHTTP: نفس الـhandlers اللي الموبايل بيكلمها،
// من غير كود اختبار جوه المسار — الفرق الوحيد إن Tailscale مزوّد وهمي،
// وإن الاتصال جاي من نفس الجهاز (مسموح في بناء الاختبار بس).

import (
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

var tlsInsecure = tls.Config{InsecureSkipVerify: true}

func netParse(s string) net.IP { return net.ParseIP(s) }

const loopbackPeerStatus = `{
  "Version": "1.90.1-t123",
  "BackendState": "Running",
  "TailscaleIPs": ["100.101.102.103"],
  "Self": {"ID":"nLAPTOP123CNTRL","NodeID":4242,"HostName":"devuser-laptop","OS":"windows","UserID":111,"TailscaleIPs":["100.101.102.103"],"Online":true},
  "Peer": {
    "nodekey:bbbb": {"ID":"nPHONE456CNTRL","NodeID":5151,"HostName":"devuser-phone","OS":"iOS","UserID":111,"TailscaleIPs":["127.0.0.1"],"Online":true},
    "nodekey:cccc": {"ID":"nOTHER789CNTRL","NodeID":6161,"HostName":"someone-else","OS":"android","UserID":222,"TailscaleIPs":["127.0.0.2"],"Online":true}
  },
  "User": {"111": {"ID": 111, "LoginName": "devuser@example.com"}},
  "Health": []
}`

const loopbackPeerWhois = `{"Node":{"ID":5151,"StableID":"nPHONE456CNTRL","Name":"devuser-phone","User":111,"Hostinfo":{"Hostname":"devuser-phone","OS":"iOS"}},"UserProfile":{"ID":111,"LoginName":"devuser@example.com"}}`

func setupTailnet(t *testing.T, script string) {
	t.Helper()
	setDataDir(t.TempDir())
	os.Setenv("LTB_TEST_ALLOW_SELF", "1")
	os.Setenv("LTB_BIND_IP", "127.0.0.1")
	withFakeTS(t, script)
	rMu.Lock()
	rMode = modeTailnet
	rMu.Unlock()
	appCfg.Approved = nil
	token = "testtoken"
	t.Cleanup(func() {
		os.Unsetenv("LTB_TEST_ALLOW_SELF")
		os.Unsetenv("LTB_BIND_IP")
		rStop("test")
		rMu.Lock()
		rMode = modeLAN
		rMu.Unlock()
		appCfg.Approved = nil
	})
}

func client(t *testing.T) *http.Client {
	return &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tlsInsecure,
	}}
}

func doJSON(t *testing.T, c *http.Client, url string, body string, cookie string) map[string]any {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest("POST", url, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "lc", Value: cookie})
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var m map[string]any
	json.Unmarshal(b, &m)
	if m == nil {
		m = map[string]any{"_status": float64(res.StatusCode), "_raw": string(b)}
	}
	m["_status"] = float64(res.StatusCode)
	return m
}

func doGET(t *testing.T, c *http.Client, url string) (int, string) {
	t.Helper()
	res, err := c.Get(url)
	if err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// TestTailnetFlow: جهاز مش معتمد مبيوصلش للكود، وبعد الاعتماد بيدخل،
// وبعد «انسى» الجلسة بتقفل والكود بيتغير.
func TestTailnetFlow(t *testing.T) {
	setupTailnet(t, fakeTS(t, loopbackPeerStatus, loopbackPeerWhois, 0))
	if err := rStart(); err != nil {
		t.Fatalf("start: %v", err)
	}
	rMu.Lock()
	bind, port, code := rBindIP, rPort, rCode
	rMu.Unlock()
	if bind != "100.101.102.103" {
		t.Fatalf("bind ip %s", bind)
	}
	if !isTailnetV4(netParse(bind)) {
		t.Fatalf("not a tailnet address: %s", bind)
	}
	base := "https://127.0.0.1:" + itoa(port)
	c := client(t)

	// ١) الصفحة بتسأل: مش معتمد
	_, body := doGET(t, c, base+"/api/r/whoami")
	var w map[string]any
	json.Unmarshal([]byte(body), &w)
	if w["approved"] == true {
		t.Fatal("unapproved device reported as approved")
	}
	if w["needApproval"] != true {
		t.Fatalf("needApproval not set: %v", w)
	}

	// ٢) محاولة دخول بالكود الصح من جهاز مش معتمد: لازم تترفض والكود ميتحرقش
	r := doJSON(t, c, base+"/api/r/auth", `{"code":"`+code+`"}`, "")
	if r["ok"] == true {
		t.Fatal("unapproved device opened a session")
	}
	rMu.Lock()
	used := rCodeUsed
	rMu.Unlock()
	if used {
		t.Fatal("code was burned by a rejected device")
	}

	// ٣) الاعتماد من اللوحة المحلية (بالتوكن)
	pmux := http.NewServeMux()
	registerTailnetPanel(pmux)
	panel := httptest.NewServer(pmux)
	defer panel.Close()
	ap := doJSON(t, c, panel.URL+"/api/r/approve", `{"Stable":"nPHONE456CNTRL"}`, "testtoken")
	if ap["ok"] != true {
		t.Fatalf("approve failed: %v", ap)
	}
	if !isApprovedDevice("nPHONE456CNTRL") {
		t.Fatal("device not approved")
	}
	// جهاز على حساب تاني ممنوع حتى من اللوحة
	if ap2 := doJSON(t, c, panel.URL+"/api/r/approve", `{"Stable":"nOTHER789CNTRL"}`, "testtoken"); ap2["ok"] == true {
		t.Fatal("panel approved a device from another account")
	}

	// ٤) بعد الاعتماد: الدخول بالكود بيفتح جلسة
	r = doJSON(t, c, base+"/api/r/auth", `{"code":"`+code+`"}`, "")
	if r["ok"] != true {
		t.Fatalf("approved device refused: %v", r)
	}
	rMu.Lock()
	sess := rSess
	rMu.Unlock()
	if sess == nil || sess.StableID != "nPHONE456CNTRL" {
		t.Fatalf("session device: %+v", sess)
	}

	// ٥) الكود مش بيتقبل تاني
	r = doJSON(t, c, base+"/api/r/auth", `{"code":"`+code+`"}`, "")
	if r["ok"] == true {
		t.Fatal("code reused")
	}

	// ٦) «انسى» من اللوحة: الجلسة تقفل والكود يتغير
	fg := doJSON(t, c, panel.URL+"/api/r/forget", `{"Stable":"nPHONE456CNTRL"}`, "testtoken")
	if fg["ok"] != true {
		t.Fatalf("forget failed: %v", fg)
	}
	rMu.Lock()
	sess, newCode := rSess, rCode
	rMu.Unlock()
	if sess != nil {
		t.Fatal("session survived forget")
	}
	if newCode == code {
		t.Fatal("code not rotated after forget")
	}
	if isApprovedDevice("nPHONE456CNTRL") {
		t.Fatal("device still approved after forget")
	}
}

// TestTailnetUnknownDevice: جهاز مش على الشبكة خالص → مفيش وصول ولا كود.
func TestTailnetUnknownDevice(t *testing.T) {
	// شبكة فيها جهاز واحد بس (الموبايل مش موجود) → العميل 127.0.0.1 مش معروف
	only := strings.Replace(loopbackPeerStatus, `"TailscaleIPs":["127.0.0.1"]`, `"TailscaleIPs":["100.101.102.199"]`, 1)
	setupTailnet(t, fakeTS(t, only, loopbackPeerWhois, 0))
	if err := rStart(); err != nil {
		t.Fatalf("start: %v", err)
	}
	rMu.Lock()
	port, code := rPort, rCode
	rMu.Unlock()
	c := client(t)
	base := "https://127.0.0.1:" + itoa(port)
	_, body := doGET(t, c, base+"/api/r/whoami")
	var w map[string]any
	json.Unmarshal([]byte(body), &w)
	if w["approved"] == true || w["needApproval"] == true {
		t.Fatalf("unknown device not refused: %v", w)
	}
	r := doJSON(t, c, base+"/api/r/auth", `{"code":"`+code+`"}`, "")
	if r["ok"] == true {
		t.Fatal("unknown device opened a session")
	}
}

// TestTailnetNotRunning: tailscaled واقف → مفيش استماع أصلًا.
func TestTailnetNotRunning(t *testing.T) {
	setupTailnet(t, fakeTS(t, `{"BackendState":"NeedsLogin"}`, "", 0))
	if err := rStart(); err == nil {
		t.Fatal("listener opened without a running tailscaled")
	}
	rMu.Lock()
	on := rEnabled
	rMu.Unlock()
	if on {
		t.Fatal("enabled flag set even though the listener failed")
	}
}

// TestTailnetWatchStops: tailscaled وقع في نص الجلسة → الجلسة والمستمع يتقفلوا.
func TestTailnetWatchStops(t *testing.T) {
	setupTailnet(t, fakeTS(t, loopbackPeerStatus, loopbackPeerWhois, 0))
	if err := rStart(); err != nil {
		t.Fatalf("start: %v", err)
	}
	appCfg.Approved = []approvedDev{{StableID: "nPHONE456CNTRL", Name: "devuser-phone"}}
	rMu.Lock()
	rSess = &rSession{Token: "t", ClientIP: "127.0.0.1", StableID: "nPHONE456CNTRL", Started: time.Now(), Expires: time.Now().Add(10 * time.Minute)}
	rMu.Unlock()
	go tsWatch()
	// tailscaled بيقع
	withFakeTS(t, fakeTS(t, "", "", 1))
	deadline := time.Now().Add(9 * time.Second)
	for time.Now().Before(deadline) {
		rMu.Lock()
		on, sess := rEnabled, rSess
		rMu.Unlock()
		if !on && sess == nil {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	rMu.Lock()
	on, sess := rEnabled, rSess
	rMu.Unlock()
	t.Fatalf("watchdog did not stop: enabled=%v session=%v", on, sess)
}

// TestSelfConnRefusedOnWire: على السلك، اتصال من نفس اللاب بيترفض قبل أي حاجة.
func TestSelfConnRefusedOnWire(t *testing.T) {
	old := buildTestMode
	buildTestMode = "0" // النسخة العادية: مفيش استثناء
	defer func() { buildTestMode = old }()
	os.Unsetenv("LTB_TEST_ALLOW_SELF")
	h := noSelfConn(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		io.WriteString(w, "should-not-happen")
	}))
	req := httptest.NewRequest("GET", "/r", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("self connection got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "should-not-happen") {
		t.Fatal("request reached the handler")
	}
	// اتصال من بره بيمر
	req2 := httptest.NewRequest("GET", "/r", nil)
	req2.RemoteAddr = "100.101.102.104:12345"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("remote connection got %d", rec2.Code)
	}
}
