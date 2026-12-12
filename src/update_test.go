package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var (
	testPriv    ed25519.PrivateKey // مفتاح التانيفست/التحديث
	testCmdPriv ed25519.PrivateKey // مفتاح أوامر القناة
)

// useTestKey: مفتاح اختبار واحد بدل المفتاح المثبّت.
func useCmdKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	if testCmdPriv == nil {
		t.Fatal("مفتاح الأوامر مش متظبط (TestMain)")
	}
	return testCmdPriv
}

func useTestKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	if testPriv == nil {
		t.Fatal("مفتاح الاختبار مش متظبط (TestMain)")
	}
	return testPriv
}

func withDataDir(t *testing.T) string {
	t.Helper()
	old := dataDirPath()
	setDataDir(t.TempDir())
	t.Cleanup(func() { setDataDir(old) })
	return dataDirPath()
}

func signM(m *Manifest, priv ed25519.PrivateKey) {
	m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(m.canonical())))
}

func newManifest(t *testing.T, ver string) (*Manifest, ed25519.PrivateKey) {
	t.Helper()
	priv := useTestKey(t)
	now := time.Now().UTC()
	m := &Manifest{
		Version: ver,
		URL:     "https://github.com/laptoptoolbox-dev/laptoptoolbox/releases/download/v" + ver + "/LaptopToolbox.exe",
		SHA256:  strings.Repeat("a", 64),
		Size:    1000,
		Issued:  now.Add(-time.Hour).Format(time.RFC3339),
		Expires: now.Add(48 * time.Hour).Format(time.RFC3339),
		Notes:   "تجربة",
	}
	signM(m, priv)
	return m, priv
}

func TestManifestAcceptsGoodSignature(t *testing.T) {
	withDataDir(t)
	m, _ := newManifest(t, "1.4.0")
	if err := verifyManifest(m, time.Now(), "1.3.0"); err != nil {
		t.Fatalf("مانيفست سليم اترفض: %v", err)
	}
}

func TestManifestRejectsTamperEverywhere(t *testing.T) {
	withDataDir(t)
	for _, mutate := range []func(*Manifest){
		func(m *Manifest) { m.URL = "https://evil.test/x.zip" },
		func(m *Manifest) { m.Notes = "اضغط موافق وابعت الكود" },
		func(m *Manifest) { m.Expires = time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339) },
		func(m *Manifest) { m.Version = "1.4.1" },
	} {
		m, _ := newManifest(t, "1.4.0")
		mutate(m)
		if err := verifyManifest(m, time.Now(), "1.3.0"); err == nil {
			t.Fatalf("مانيفست متعدّل عدّى: %+v", m)
		}
	}
}

func TestManifestRejectsLongWindowAndFutureIssue(t *testing.T) {
	withDataDir(t)
	m, priv := newManifest(t, "1.4.0")
	m.Issued = time.Now().Add(-40 * 24 * time.Hour).UTC().Format(time.RFC3339)
	m.Expires = time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	signM(m, priv)
	if err := verifyManifest(m, time.Now(), "1.3.0"); err == nil || !strings.Contains(err.Error(), "٣٠") {
		t.Fatalf("مدة أطول من ٣٠ يوم لازم تترفض: %v", err)
	}
	m2, priv2 := newManifest(t, "1.4.1")
	m2.Issued = time.Now().Add(5 * time.Hour).UTC().Format(time.RFC3339)
	signM(m2, priv2)
	if err := verifyManifest(m2, time.Now(), "1.3.0"); err == nil {
		t.Fatal("إصدار في المستقبل عدّى")
	}
}

// N5: المقارنة بالنسخة الشغالة نفسها، والأقدم أو المساوي مرفوض.
func TestManifestRejectsNotNewer(t *testing.T) {
	withDataDir(t)
	for _, v := range []string{"1.2.9", "1.3.0"} {
		m, _ := newManifest(t, v)
		err := verifyManifest(m, time.Now(), "1.3.0")
		if err == nil {
			t.Fatalf("إصدار %s لازم يترفض", v)
		}
		if !errors.Is(err, errNotNewer) {
			t.Fatalf("لازم errNotNewer لـ%s: %v", v, err)
		}
	}
}

func TestParseManifestAcceptsBothForms(t *testing.T) {
	withDataDir(t)
	m, _ := newManifest(t, "1.4.0")
	raw, _ := json.Marshal(m)
	// الشكل الأساسي: base64
	if _, err := parseManifest([]byte(base64.StdEncoding.EncodeToString(raw))); err != nil {
		t.Fatalf("base64: %v", err)
	}
	// 1.3.3: JSON خام مقبول بنفس الصرامة
	got, err := parseManifest(raw)
	if err != nil {
		t.Fatalf("JSON خام لازم يتقبل: %v", err)
	}
	if got.Version != m.Version || got.SHA256 != m.SHA256 || got.Sig != m.Sig {
		t.Fatalf("قراءة JSON خام غلط: %+v", got)
	}
	// ومازال يقبل JSON خام مع مسافات وأسطر جديدة
	padded := append(append([]byte("\n\n"), raw...), []byte("\n")...)
	if _, err := parseManifest(padded); err != nil {
		t.Fatalf("JSON خام بمسافات: %v", err)
	}
	if _, err := parseManifest([]byte("version,url\n1.4.0,x\n")); err == nil {
		t.Fatal("CSV لازم يترفض")
	}
	extra := strings.Replace(string(raw), `"version"`, `"extra":1,"version"`, 1)
	if _, err := parseManifest([]byte(base64.StdEncoding.EncodeToString([]byte(extra)))); err == nil {
		t.Fatal("حقل زيادة لازم يترفض (base64)")
	}
	if _, err := parseManifest([]byte(extra)); err == nil {
		t.Fatal("حقل زيادة لازم يترفض (JSON خام)")
	}
	if _, err := parseManifest([]byte("not base64 at all !!")); err == nil {
		t.Fatal("نص عشوائي لازم يترفض")
	}
}

func TestNoRedirectsAndHTTPSOnly(t *testing.T) {
	withDataDir(t)
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	}))
	defer target.Close()
	redir := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redir.Close()
	old := updateClient
	updateClient = redir.Client()
	t.Cleanup(func() { updateClient = old })
	if _, err := fetchManifest(redir.URL); err == nil {
		t.Fatal("التحويل لازم يترفض")
	}
	if _, err := fetchManifest("http://example.test/m"); err == nil {
		t.Fatal("http لازم يترفض")
	}
}

func TestDownloadVerifiesHash(t *testing.T) {
	withDataDir(t)
	dir := t.TempDir()
	payload := []byte("exe-bytes")
	h := sha256.Sum256(payload)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	}))
	defer srv.Close()
	old := updateClient
	updateClient = srv.Client()
	t.Cleanup(func() { updateClient = old })
	m := &Manifest{URL: srv.URL, SHA256: hex.EncodeToString(h[:]), Size: int64(len(payload))}
	dst := filepath.Join(dir, "out.exe")
	if err := downloadUpdate(m, dst); err != nil {
		t.Fatalf("تنزيل سليم فشل: %v", err)
	}
	m.SHA256 = strings.Repeat("b", 64)
	if err := downloadUpdate(m, dst); err == nil {
		t.Fatal("ملف ببصمة غلط اتقبل")
	}
	if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
		t.Fatal("ملف ناقص اتساب")
	}
}

func stageFixture(t *testing.T) (curExe, newExe string, m *Manifest) {
	t.Helper()
	dir := withDataDir(t)
	if err := os.MkdirAll(updateDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	curExe = filepath.Join(dir, "LaptopToolbox.exe")
	newExe = filepath.Join(updateDir(), "LaptopToolbox-1.4.0.exe")
	// 1.4.11: المسار الحالي لازم يكون الملف الشغال. في الاختبار بنقول إن
	// الملف الشغال هو الملف اللي بنجهزه هنا.
	oldExe := exePathOf
	exePathOf = func() (string, error) { return curExe, nil }
	t.Cleanup(func() { exePathOf = oldExe })
	if err := os.WriteFile(curExe, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	payload := []byte("new-exe-bytes")
	if err := os.WriteFile(newExe, payload, 0o700); err != nil {
		t.Fatal(err)
	}
	m, priv := newManifest(t, "1.4.0")
	sum := sha256.Sum256(payload)
	m.SHA256 = hex.EncodeToString(sum[:])
	m.Size = int64(len(payload))
	signM(m, priv)
	oldSpawn := spawnFn
	spawnFn = func(string, ...string) (int, error) { return 0, nil }
	t.Cleanup(func() { spawnFn = oldSpawn })
	return curExe, newExe, m
}

func TestStageRejectsWrongHash(t *testing.T) {
	skipStageIfElevated(t)
	cur, newExe, m := stageFixture(t)
	m.SHA256 = strings.Repeat("c", 64)
	signM(m, useTestKey(t))
	if _, err := writePlan(m, newExe, cur); err != nil {
		t.Fatal(err)
	}
	if err := runUpdateStage(time.Now(), "1.3.0"); err == nil || !strings.Contains(err.Error(), "بصمة") {
		t.Fatalf("لازم يرفض البصمة الغلط: %v", err)
	}
	b, _ := os.ReadFile(cur)
	if !strings.Contains(string(b), "#!/bin/sh") {
		t.Fatal("الملف الحالي اتغيّر رغم رفض البصمة")
	}
	// N6: سبب الفشل مكتوب في ملف، مش فشل صامت
	if res, ok := readResult(); !ok || res.OK || res.Why == "" {
		t.Fatalf("مفيش سبب مكتوب لفشل المساعد: %+v", res)
	}
}

func TestStageRejectsPathOutsideUpdateDir(t *testing.T) {
	cur, newExe, m := stageFixture(t)
	outside := filepath.Join(filepath.Dir(newExe), "..", "evil.exe")
	if err := os.WriteFile(outside, []byte("evil"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := writePlan(m, outside, cur); err != nil {
		t.Fatal(err)
	}
	if err := runUpdateStage(time.Now(), "1.3.0"); err == nil {
		t.Fatal("مسار بره مجلد التحديث لازم يترفض")
	}
}

func TestStageRejectsOldManifest(t *testing.T) {
	cur, newExe, m := stageFixture(t)
	m.Version = "1.3.0" // نفس نسخة المساعد
	signM(m, useTestKey(t))
	if _, err := writePlan(m, newExe, cur); err != nil {
		t.Fatal(err)
	}
	if err := runUpdateStage(time.Now(), "1.3.0"); err == nil {
		t.Fatal("مانيفست مش أحدث من المساعد لازم يترفض")
	}
}

func TestStageRollsBackWhenNewDoesNotStart(t *testing.T) {
	old := stageMarkerWait
	stageMarkerWait = 700 * time.Millisecond
	t.Cleanup(func() { stageMarkerWait = old })
	cur, newExe, m := stageFixture(t)
	if _, err := writePlan(m, newExe, cur); err != nil {
		t.Fatal(err)
	}
	if err := runUpdateStage(time.Now(), "1.3.0"); err == nil {
		t.Fatal("لازم يرجّع خطأ لما الجديدة ما تقومش")
	}
	b, _ := os.ReadFile(cur)
	if !strings.Contains(string(b), "#!/bin/sh") {
		t.Fatalf("الرجوع فشل، الملف دلوقتي: %q", string(b))
	}
	if res, ok := readResult(); !ok || res.OK {
		t.Fatalf("نتيجة الرجوع مش مكتوبة: %+v", res)
	}
}

func TestStageKeepsNewWhenMarkerWritten(t *testing.T) {
	skipStageIfElevated(t)
	cur, newExe, m := stageFixture(t)
	if _, err := writePlan(m, newExe, cur); err != nil {
		t.Fatal(err)
	}
	marker := markerPath(updateDir(), m.Version)
	go func() {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			if b, err := os.ReadFile(cur); err == nil && string(b) == "new-exe-bytes" {
				for i := 0; i < 100; i++ {
					_ = os.WriteFile(marker, []byte("ok"), 0o600)
					time.Sleep(20 * time.Millisecond)
				}
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if err := runUpdateStage(time.Now(), "1.3.0"); err != nil {
		t.Fatalf("تحديث سليم فشل: %v", err)
	}
	b, _ := os.ReadFile(cur)
	if string(b) != "new-exe-bytes" {
		t.Fatalf("الجديدة مش في مكانها: %q", string(b))
	}
}

// N4: العلامة بتتكتب بس لو الرد 2xx (204 مقبولة)، ومفيش علامة لو مفيش رد.
func TestWriteStartupMarkerNeeds2xx(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   bool
	}{
		{"204", http.StatusNoContent, true},
		{"200", http.StatusOK, true},
		{"403", http.StatusForbidden, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withDataDir(t)
			m, _ := newManifest(t, version)
			if _, err := writePlan(m, filepath.Join(updateDir(), "x.exe"), filepath.Join(dataDirPath(), "LaptopToolbox.exe")); err != nil {
				t.Fatal(err)
			}
			oldTok := token
			token = "tok"
			t.Cleanup(func() { token = oldTok })
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			port := 0
			if i := strings.LastIndex(srv.URL, ":"); i > 0 {
				for _, c := range srv.URL[i+1:] {
					port = port*10 + int(c-'0')
				}
			}
			oldWait := startupPingWait
			startupPingWait = 800 * time.Millisecond
			t.Cleanup(func() { startupPingWait = oldWait })
			writeStartupMarker(port)
			marker := markerPath(updateDir(), version)
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				_, err := os.Stat(marker)
				if tc.want && err == nil {
					return
				}
				if !tc.want && err == nil {
					t.Fatalf("علامة اتكتبت مع رد %d", tc.status)
				}
				time.Sleep(50 * time.Millisecond)
			}
			if tc.want {
				t.Fatalf("مفيش علامة مع رد %d", tc.status)
			}
		})
	}
}

func TestWriteStartupMarkerNoServer(t *testing.T) {
	withDataDir(t)
	m, _ := newManifest(t, version)
	if _, err := writePlan(m, filepath.Join(updateDir(), "x.exe"), filepath.Join(dataDirPath(), "LaptopToolbox.exe")); err != nil {
		t.Fatal(err)
	}
	oldWait := startupPingWait
	startupPingWait = 600 * time.Millisecond
	t.Cleanup(func() { startupPingWait = oldWait })
	writeStartupMarker(1) // بورت مقفول
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(markerPath(updateDir(), version)); err == nil {
		t.Fatal("علامة اتكتبت من غير أي رد من السيرفر")
	}
}

func TestCompareVersion(t *testing.T) {
	cases := [][3]any{{"1.3.0", "1.2.2", 1}, {"1.2.2", "1.3.0", -1}, {"1.3", "1.3.0", 0}, {"1.10.0", "1.9.9", 1}}
	for _, c := range cases {
		got, err := compareVersion(c[0].(string), c[1].(string))
		if err != nil || got != c[2].(int) {
			t.Fatalf("%v vs %v: %d %v", c[0], c[1], got, err)
		}
	}
	for _, bad := range []string{"1.3.1-..\\..\\x", "1.3.x", "v1.3", "1.3.0.0.0"} {
		if _, ok := parseVersion(bad); ok {
			t.Fatalf("رقم إصدار غريب اتقبل: %q", bad)
		}
	}
}

// skipStageIfElevated: لو العملية شغالة كمسؤول، البرنامج بيرفض التحديث الذاتي
// بالتصميم (وده اللي بيقول للمستخدم يقفل البرنامج ويفتحه عادي)، فاختبارات
// المرحلة محتاجة تشغيل غير مسؤول. على GitHub Actions الويندوز بيشتغل admin.
func skipStageIfElevated(t *testing.T) {
	t.Helper()
	if isElevated() {
		t.Skip("شغال كمسؤول: التحديث الذاتي مرفوض في الوضع ده بالتصميم — الاختبار محتاج تشغيل عادي")
	}
}

// 1.3.3: التحويل مسموح لمضيف في القائمة الثابتة بس.
func TestRedirectPolicy(t *testing.T) {
	c := updateHTTP()
	if c.CheckRedirect == nil {
		t.Fatal("مفيش سياسة تحويل")
	}
	okReq := &http.Request{URL: mustURL(t, "https://objects.githubusercontent.com/x")}
	if err := c.CheckRedirect(okReq, nil); err != nil {
		t.Fatalf("تحويل لمضيف مسموح اترفض: %v", err)
	}
	badReq := &http.Request{URL: mustURL(t, "https://evil.example/x")}
	if err := c.CheckRedirect(badReq, nil); err == nil {
		t.Fatal("تحويل لمضيف غير مسموح لازم يترفض")
	}
	plain := &http.Request{URL: mustURL(t, "http://raw.githubusercontent.com/x")}
	if err := c.CheckRedirect(plain, nil); err == nil {
		t.Fatal("تحويل غير https لازم يترفض")
	}
	many := make([]*http.Request, 5)
	if err := c.CheckRedirect(okReq, many); err == nil {
		t.Fatal("أكتر من ٥ تحويلات لازم يترفض")
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
