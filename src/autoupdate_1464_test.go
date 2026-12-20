package main

// 1.4.64 (رفض الجودة): الاختبارات دي بتقفل الأربعة اللي الـQA كسرهم.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// ١) مفيش علامة نجاح قبل ما النسخة الجديدة تخدم فعلًا.
func TestNoStartupMarkerBeforeServing(t *testing.T) {
	{
		oldDir := dataDirPath()
		setDataDir(t.TempDir())
		t.Cleanup(func() { setDataDir(oldDir) })
	}
	if err := os.MkdirAll(updateDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	// نفس شرط العلامة القديمة: خطة مانيفستها بنسخة البرنامج الشغال نفسه.
	pl := updatePlan{Manifest: []byte(`{"version":"` + version + `"}`), NewExe: filepath.Join(updateDir(), "n.exe"), CurExe: "/tmp/app.exe"}
	if err := os.WriteFile(planPath(), mustJSON(pl), 0o600); err != nil {
		t.Fatal(err)
	}
	writeEarlyStartupMarker()
	if _, err := os.Stat(markerPath(updateDir(), version)); err == nil {
		t.Fatal("اتكتبت علامة نجاح قبل أي خدمة — دي اللي بتخلي المساعد يقول «تم» وهو مش تم")
	}
}

// ٢) الخطة اللي جوه مجلد التحديث (وهي دايماً هناك) لازم تتطبّق مش تتمسح.
func TestStagedPlanInsideUpdateDirIsApplied(t *testing.T) {
	{
		oldDir := dataDirPath()
		setDataDir(t.TempDir())
		t.Cleanup(func() { setDataDir(oldDir) })
	}
	if err := os.MkdirAll(updateDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	neu := filepath.Join(updateDir(), "LaptopToolbox-9.9.9.exe")
	if err := os.WriteFile(neu, []byte("new-binary"), 0o700); err != nil {
		t.Fatal(err)
	}
	sha, err := fileSHA256(neu)
	if err != nil {
		t.Fatal(err)
	}
	pub, priv := testKey(t)
	oldPub := updatePubKey
	updatePubKey = pub
	t.Cleanup(func() { updatePubKey = oldPub })
	now := time.Now().UTC()
	m := Manifest{Version: "9.9.9", URL: "https://raw.githubusercontent.com/x/y/main/a.exe",
		SHA256: sha, Size: 10, Issued: now.Format(time.RFC3339), Expires: now.Add(time.Hour).Format(time.RFC3339)}
	signWith(t, &m, priv)

	cur := filepath.Join(t.TempDir(), "app.exe")
	os.WriteFile(cur, []byte("old"), 0o700)
	if _, err := writePlan(&m, neu, cur); err != nil {
		t.Fatal(err)
	}
	helper := stageHelperPath()
	os.MkdirAll(filepath.Dir(helper), 0o755)
	os.WriteFile(helper, []byte("helper"), 0o700)
	oldHelperOK := stagedHelperOKFn
	stagedHelperOKFn = func(staged, curExe string) error { return nil }
	t.Cleanup(func() { stagedHelperOKFn = oldHelperOK })
	called := false
	oldSpawn := spawnHelper
	spawnHelper = func(p string, args ...string) (int, error) { called = true; return 1, nil }
	t.Cleanup(func() { spawnHelper = oldSpawn })

	if !autoUpdateStagedOnStart(time.Now()) {
		t.Fatal("الخطة اللي جوه مجلد التحديث اترفضت — دي الحالة الحقيقية")
	}
	if !called {
		t.Fatal("المساعد ماتشغّلش")
	}
	if _, err := os.Stat(planPath()); err != nil {
		t.Fatal("الخطة اتمسحت بدل ما تتطبّق")
	}
}

// ٣) الفحص الشامل لازم يوقف التحديث زي التنظيف بالظبط.
func TestAutoUpdateWaitsForScan(t *testing.T) {
	old := lastPing.Load()
	lastPing.Store(time.Now().Add(-time.Hour).UnixNano())
	t.Cleanup(func() { lastPing.Store(old) })
	scanMu.Lock()
	scanRunning["t"] = true
	scanMu.Unlock()
	t.Cleanup(func() { scanMu.Lock(); delete(scanRunning, "t"); scanMu.Unlock() })
	if why := autoUpdateBusyWhy(time.Now()); why == "" {
		t.Fatal("الفحص شغال والتحديث مش مستني")
	}
}

// ٤) قفل التحديث بيتفك بعد النجاح.
func TestUpdateLockReleasedAfterSuccess(t *testing.T) {
	updating.Store(false)
	old := selfUpdateLockedFn
	selfUpdateLockedFn = func(now time.Time) (string, error) { return "9.9.9", nil }
	t.Cleanup(func() { selfUpdateLockedFn = old })
	if v, err := selfUpdate(time.Now()); err != nil || v != "9.9.9" {
		t.Fatalf("التحديث فشل: %v %v", v, err)
	}
	if updating.Load() {
		t.Fatal("قفل التحديث فضل مرفوع بعد النجاح")
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func testKey(t *testing.T) (string, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(pub), priv
}

func signWith(t *testing.T, m *Manifest, priv ed25519.PrivateKey) {
	t.Helper()
	m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(m.canonical())))
}

// 1.4.65 (رفض الجودة): الخطة اللي جابت النسخة الشغالة ممنوع تتمسح.
func TestStagedPlanForCurrentVersionIsKept(t *testing.T) {
	{
		oldDir := dataDirPath()
		setDataDir(t.TempDir())
		t.Cleanup(func() { setDataDir(oldDir) })
	}
	if err := os.MkdirAll(updateDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	neu := filepath.Join(updateDir(), "LaptopToolbox-"+version+".exe")
	if err := os.WriteFile(neu, []byte("me"), 0o700); err != nil {
		t.Fatal(err)
	}
	sha, err := fileSHA256(neu)
	if err != nil {
		t.Fatal(err)
	}
	pub, priv := testKey(t)
	oldPub := updatePubKey
	updatePubKey = pub
	t.Cleanup(func() { updatePubKey = oldPub })
	now := time.Now().UTC()
	m := Manifest{Version: version, URL: "https://raw.githubusercontent.com/x/y/main/a.exe",
		SHA256: sha, Size: 2, Issued: now.Add(-time.Hour).Format(time.RFC3339),
		Expires: now.Add(time.Hour).Format(time.RFC3339)}
	signWith(t, &m, priv)
	cur := filepath.Join(t.TempDir(), "app.exe")
	os.WriteFile(cur, []byte("old"), 0o700)
	if _, err := writePlan(&m, neu, cur); err != nil {
		t.Fatal(err)
	}
	if autoUpdateStagedOnStart(time.Now()) {
		t.Fatal("المفروض مايبدأش تطبيق تاني — إحنا أصلًا على النسخة دي")
	}
	if _, err := os.Stat(planPath()); err != nil {
		t.Fatal("الخطة اتمسحت — وهي اللي writeStartupMarker بتكتب منها العلامة")
	}
}
