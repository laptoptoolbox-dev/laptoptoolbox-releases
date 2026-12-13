package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNetVerdict(t *testing.T) {
	cases := []struct {
		name string
		cats []string
		err  error
		want bool
	}{
		{"private", []string{"Private"}, nil, true},
		{"domain", []string{"DomainAuthenticated"}, nil, true},
		{"private+domain", []string{"Private", "DomainAuthenticated"}, nil, true},
		{"public", []string{"Public"}, nil, false},
		{"private+public", []string{"Private", "Public"}, nil, false},
		{"public with spaces", []string{" public "}, nil, false},
		{"no profile", nil, nil, false},
		{"check failed", nil, errors.New("powershell"), false},
		{"check failed with cats", []string{"Private"}, errors.New("x"), false},
	}
	for _, c := range cases {
		got, why := netVerdict(c.cats, c.err)
		if got != c.want {
			t.Fatalf("%s: got %v want %v (%s)", c.name, got, c.want, why)
		}
		if !got && why == "" {
			t.Fatalf("%s: refused without a reason", c.name)
		}
	}
}

func TestIPKey(t *testing.T) {
	if ipKey("192.168.1.5") != "192.168.1.5" {
		t.Fatalf("v4 key: %s", ipKey("192.168.1.5"))
	}
	// v4-mapped لازم يتوحّد لنفس المفتاح
	if ipKey("::ffff:192.168.1.5") != "192.168.1.5" {
		t.Fatalf("v4-mapped key: %s", ipKey("::ffff:192.168.1.5"))
	}
	if ipKey("10.0.0.1") == ipKey("10.0.0.2") {
		t.Fatal("different devices share a key")
	}
	if ipKey("مش عنوان") != "مش عنوان" {
		t.Fatalf("garbage key: %s", ipKey("مش عنوان"))
	}
}

// الاختبار ده بيمشي على الـHTTP handler نفسه: محاولات كتير من أجهزة مختلفة
// لازم تغيّر الكود، ومش لازم تقفل التحكم على جهاز جديد (مفيش قفل عام).
func TestCodeRotatesNotGlobalLock(t *testing.T) {
	setDataDir(t.TempDir())
	rMu.Lock()
	rEnabled = true
	rCode = "12345678"
	rCodeUsed = false
	rSess = nil
	authState = map[string]*ipState{}
	gFails = 0
	gLast = time.Time{}
	rStopWhy = ""
	rMu.Unlock()
	defer func() {
		rMu.Lock()
		rEnabled = false
		rCode = ""
		authState = map[string]*ipState{}
		rMu.Unlock()
	}()
	h := remoteMux()
	// بنضرب نفس الـhandler اللي بيخدم الموبايل، بس بمخاطب مختلف كل مرة (RemoteAddr)
	post := func(remote, code string) map[string]any {
		body := strings.NewReader(`{"code":"` + code + `"}`)
		req, _ := http.NewRequest("POST", "https://10.9.0.1/api/r/auth", body)
		req.RemoteAddr = remote + ":5555"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out map[string]any
		json.NewDecoder(rec.Body).Decode(&out)
		return out
	}
	// ٤ أجهزة × ٥ محاولات غلط = ٢٠ = سقف تدوير الكود
	for i := 0; i < 4; i++ {
		for j := 0; j < 5; j++ {
			post(fmt.Sprintf("10.9.0.%d", 10+i), "00000000")
		}
	}
	rMu.Lock()
	rotated := rCode
	rMu.Unlock()
	if rotated == "12345678" {
		t.Fatal("الكود ماتغيّرش بعد ٢٠ محاولة فاشلة")
	}
	// جهاز جديد (لسه مامتحانش) بالكود الجديد لازم يدخل — مفيش قفل عام
	got := post("10.9.0.99", rotated)
	if got["ok"] != true {
		t.Fatalf("جهاز جديد بالكود الجديد اترفض (قفل عام؟): %v", got)
	}
}

func TestOriginOK(t *testing.T) {
	mk := func(origin, host string) bool {
		r, _ := http.NewRequest("GET", "https://"+host+"/ws", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		return originOK(r)
	}
	if mk("", "10.0.0.5:8443") {
		t.Fatal("empty Origin accepted")
	}
	if !mk("https://10.0.0.5:8443", "10.0.0.5:8443") {
		t.Fatal("same origin rejected")
	}
	if mk("https://evil.example", "10.0.0.5:8443") {
		t.Fatal("foreign origin accepted")
	}
	if mk("نص مش رابط", "10.0.0.5:8443") {
		t.Fatal("garbage origin accepted")
	}
}

func TestQRURLHasShortFP(t *testing.T) {
	oldFP, oldIP, oldPort := certFP, rBindIP, rPort
	defer func() { certFP, rBindIP, rPort = oldFP, oldIP, oldPort }()
	certFP = "AA:BB:CC:DD:11:22:33:44:55:66:77:88:99:00:AA:BB"
	rBindIP, rPort = "192.168.1.20", 41234
	want := "https://192.168.1.20:41234/r#c=AABB-CCDD"
	if got := rQRURL(); got != want {
		t.Fatalf("qr url = %s, want %s", got, want)
	}
	rPort = 0
	if got := rQRURL(); got != "" {
		t.Fatalf("no port should give empty url, got %s", got)
	}
}

func TestFrameTooBig(t *testing.T) {
	if frameTooBig(500) || frameTooBig(maxFrame) {
		t.Fatal("small frame rejected")
	}
	if !frameTooBig(maxFrame+1) || !frameTooBig(-1) {
		t.Fatal("big/negative frame accepted")
	}
	if maxFrame > 128<<10 {
		t.Fatalf("frame cap too generous: %d", maxFrame)
	}
}

func TestRebindOnIPChange(t *testing.T) {
	setDataDir(t.TempDir())
	old := ipPick
	defer func() { ipPick = old; rStop("test") }()
	ipPick = func() string { return "127.0.0.1" }
	if err := rStart(); err != nil {
		t.Fatalf("start: %v", err)
	}
	port1 := rPort
	rMu.Lock()
	bind1 := rBindIP
	rMu.Unlock()
	if bind1 != "127.0.0.1" {
		t.Fatalf("bind ip = %s", bind1)
	}
	ipPick = func() string { return "127.0.0.2" }
	rebindIfIPChanged()
	rMu.Lock()
	bind2, port2, on := rBindIP, rPort, rEnabled
	rMu.Unlock()
	if bind2 != "127.0.0.2" || port2 == port1 || !on {
		t.Fatalf("after ip change: bind=%s port=%d enabled=%v", bind2, port2, on)
	}
	// نفس العنوان تاني: مفيش إعادة ربط
	rebindIfIPChanged()
	rMu.Lock()
	port3 := rPort
	rMu.Unlock()
	if port3 != port2 {
		t.Fatalf("rebound without ip change: %d -> %d", port2, port3)
	}
}

func TestShortFPFromOneValue(t *testing.T) {
	if got := shortFPFrom("AA:BB:CC:DD:11:22:33:44"); got != "AABB-CCDD" {
		t.Fatalf("shortfp = %s", got)
	}
	if got := shortFPFrom(""); got != "" {
		t.Fatalf("empty fp gave %q", got)
	}
	// الرابط والرقم لازم يطلعوا من نفس القيمة
	if got := qrURLWith("10.0.0.2", 5000, shortFPFrom("AA:BB:CC:DD:EE:FF:00:11")); got != "https://10.0.0.2:5000/r#c=AABB-CCDD" {
		t.Fatalf("url = %s", got)
	}
}
