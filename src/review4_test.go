package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// R1: عملية خلصت خلاص لازم تتعامل كـ«مش شغالة» — الرجوع ينجح.
func TestRollbackSucceedsWhenProcessAlreadyGone(t *testing.T) {
	dir := t.TempDir()
	cur := filepath.Join(dir, "LaptopToolbox.exe")
	old := cur + ".old"
	if err := os.WriteFile(cur, []byte("new"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	oldSHA, _ := fileSHA256(old)
	cmd := exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Skip("مفيش true في البيئة")
	}
	_ = cmd.Wait() // خلصت خلاص
	ok, why := rollback(old, cur, oldSHA, cmd.Process.Pid)
	if !ok {
		t.Fatalf("الرجوع فشل مع عملية ميتة: %s", why)
	}
	got, _ := fileSHA256(cur)
	if !strings.EqualFold(got, oldSHA) {
		t.Fatal("الملف اللي على القرص مش القديمة")
	}
}

// R1: الملف مقفول في أول محاولة وبعدين بيتفك — الرجوع لازم ينجح.
func TestRollbackRetriesLockedSwap(t *testing.T) {
	dir := t.TempDir()
	cur := filepath.Join(dir, "LaptopToolbox.exe")
	old := cur + ".old"
	os.WriteFile(cur, []byte("new"), 0o700)
	os.WriteFile(old, []byte("old"), 0o700)
	oldSHA, _ := fileSHA256(old)
	oldSwap := swapBack
	calls := 0
	swapBack = func(o, c string) error {
		calls++
		if calls <= 2 {
			return errors.New("الملف مستخدم من عملية تانية")
		}
		return oldSwap(o, c)
	}
	t.Cleanup(func() { swapBack = oldSwap })
	ok, why := rollback(old, cur, oldSHA, 0)
	if !ok {
		t.Fatalf("الرجوع فشل رغم إن القفل اتفك: %s (محاولات %d)", why, calls)
	}
	if calls < 3 {
		t.Fatalf("مفيش إعادة محاولة: %d", calls)
	}
}

// R2: إشارة «المساعد بدأ» لازم تيجي، وإلا البرنامج ما يقفلش.
func TestWaitHelperBeat(t *testing.T) {
	withDataDir(t)
	_ = os.MkdirAll(updateDir(), 0o700)
	_ = os.Remove(helperBeatPath())
	if waitHelperBeat(200 * time.Millisecond) {
		t.Fatal("لقي إشارة مش موجودة")
	}
	if err := os.WriteFile(helperBeatPath(), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !waitHelperBeat(time.Second) {
		t.Fatal("ما لقاش الإشارة اللي اتكتبت")
	}
}

// R3: خطة ضايعة → نتيجة مكتوبة + تشغيل البرنامج تاني (مش خروج صامت).
func TestStageNoPlanWritesResultAndRestarts(t *testing.T) {
	withDataDir(t)
	fake := filepath.Join(t.TempDir(), "LaptopToolbox.exe")
	os.WriteFile(fake, []byte("x"), 0o700)
	oldSpawn := spawnFn
	var spawned []string
	spawnFn = func(p string, _ ...string) (int, error) { spawned = append(spawned, p); return 0, nil }
	t.Cleanup(func() { spawnFn = oldSpawn })
	oldFallback := stageFallbackExe
	stageFallbackExe = fake
	t.Cleanup(func() { stageFallbackExe = oldFallback })
	oldExe := exePathOf
	exePathOf = func() (string, error) { return fake, nil }
	t.Cleanup(func() { exePathOf = oldExe })
	_ = os.Remove(planPath())

	if err := runUpdateStage(time.Now(), version); err == nil {
		t.Fatal("لازم يفشل لما مفيش خطة")
	}
	r, ok := readResult()
	if !ok || r.OK || r.Why == "" {
		t.Fatalf("مفيش نتيجة مكتوبة: %+v", r)
	}
	if r.State != "old_running" {
		t.Fatalf("الحالة غلط: %q", r.State)
	}
	if len(spawned) != 1 || !samePath(spawned[0], fake) {
		t.Fatalf("البرنامج ماتشغّلش تاني: %v", spawned)
	}
}

// Q1: تنضيف بداية التشغيل ما يمسحش الخطة، والعلامة بتتكتب فعلًا في المسار الكامل.
func TestStartupCleanupKeepsPlanAndMarkerWorks(t *testing.T) {
	dir := withDataDir(t)
	if err := os.MkdirAll(updateDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	upd := filepath.Join(updateDir(), "updater.exe")
	if err := os.WriteFile(upd, []byte("old helper"), 0o700); err != nil {
		t.Fatal(err)
	}
	m, _ := newManifest(t, version)
	if _, err := writePlan(m, filepath.Join(updateDir(), "new.exe"), filepath.Join(dir, "LaptopToolbox.exe")); err != nil {
		t.Fatal(err)
	}

	cleanupUpdateBinaries() // اللي بيحصل في بداية كل تشغيل عادي

	if _, err := os.Stat(planPath()); err != nil {
		t.Fatalf("الخطة اتمسحت في بداية التشغيل: %v", err)
	}
	if _, err := os.Stat(upd); !os.IsNotExist(err) {
		t.Fatal("updater.exe ما اتمسحش")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	writeStartupMarker(port)
	if !waitForMarker(markerPath(updateDir(), version), 5*time.Second) {
		t.Fatal("مفيش علامة رغم إن الخطة موجودة والسيرفر بيرد 204")
	}
	if _, err := os.Stat(planPath()); err == nil {
		t.Fatal("الخطة ما اتمسحتش بعد كتابة العلامة")
	}
}
