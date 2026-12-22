//go:build windows

package main

// 1.4.67: مسار زر «تحديث» نفسه على ويندوز حقيقي — من غير متصفح ومن غير لوحة
// تفاعلية. الاختبار بيفتح البرنامج، بياخد باب الدخول مرة واحدة اللي البرنامج
// فتحه، بيسجّل الدخول بيه (نفس الكوكي اللي المتصفح بياخده)، وبعدين بينفّذ نفس
// الطلب اللي الزرار بينفّذه: POST /api/update/apply. بعدها بيتأكد من النتيجة
// المقيسة: بصمة الملف، العلامة، سطر app-start، والبورت بيرد.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWindowsInstallReadersUpdateButton(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	work := t.TempDir()
	ticketFile := filepath.Join(work, "panel-ticket.txt")
	data := filepath.Join(work, "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	// الاختبار نفسه لازم يقرا من نفس مجلد بيانات البرنامج.
	oldDir := dataDirPath()
	setDataDir(data)
	t.Cleanup(func() { setDataDir(oldDir) })
	// أي عملية من اختبار سابق بتخلي القفل مفروض على النسخة الجديدة.
	killByName(t, "LaptopToolbox.exe")

	// «قديم» من نفس السورس برقم أقدم، وعنوان المانيفست الحي مدمج جواه —
	// فالمسار كله هو اللي بيشتغل، مش نسخة مزيّفة.
	oldBuild := filepath.Join(work, "old.exe")
	cmd := exec.Command("go", "build", "-ldflags",
		"-X main.version=1.4.60 -X main.defaultUpdateManifest="+releaseManifestURL, "-o", oldBuild, ".")
	wd, _ := os.Getwd()
	cmd.Dir = wd
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("بناء 1.4.60: %v\n%s", err, firstN(string(b), 600))
	}
	appExe := filepath.Join(data, "app.exe")
	if err := copySelfVerified(oldBuild, appExe); err != nil {
		t.Fatalf("تحضير البرنامج: %v", err)
	}

	env := append(os.Environ(), "LTB_DATA_DIR="+data, "LTB_PANEL_TICKET_FILE="+ticketFile)
	app := exec.Command(appExe)
	app.Env = env
	if err := app.Start(); err != nil {
		t.Fatalf("تشغيل البرنامج: %v", err)
	}
	defer func() { _ = app.Process.Kill(); _, _ = app.Process.Wait() }()
	// النسخة الجديدة بعد التحديث بتبقى شغالة بنفس الاسم (app.exe)، وبتقفل
	// ملفها — لازم تتقفل قبل ما مجلد الاختبار يتمسح، وإلا التنضيف بيفشل.
	t.Cleanup(func() {
		killByName(t, "app.exe")
		killByName(t, "LaptopToolbox.exe")
		time.Sleep(2 * time.Second)
	})

	// التذكرة بتتقرا فورًا بعد الإطلاق: الملف بيتشال بعد ٢٠ ثانية (عمر التذكرة)،
	// فلو استنينا اللوحة الأول ممكن نلاقيه اتشال على رنر بطيء.
	ticket := ""
	for i := 0; i < 160 && ticket == ""; i++ {
		if b, err := os.ReadFile(ticketFile); err == nil {
			if tk := strings.TrimSpace(string(b)); len(tk) == 32 {
				ticket = tk
			}
		}
		if ticket == "" {
			time.Sleep(200 * time.Millisecond)
		}
	}
	if ticket == "" {
		if b, err := os.ReadFile(filepath.Join(data, "app.log")); err == nil {
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			if len(lines) > 8 {
				lines = lines[len(lines)-8:]
			}
			t.Logf("APP-LOG-TAIL %s", strings.Join(lines, " | "))
		} else {
			t.Logf("APP-LOG-TAIL (مفيش سجل: %v)", err)
		}
		t.Fatal("مفيش ملف تذكرة دخول — مفيش طريق للوحة")
	}

	var in *instInfo
	for i := 0; i < 120; i++ {
		if got := readInstance(); got != nil && got.Pid == app.Process.Pid {
			in = got
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if in == nil {
		if b, err := os.ReadFile(filepath.Join(data, "app.log")); err == nil {
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			if len(lines) > 6 {
				lines = lines[len(lines)-6:]
			}
			t.Logf("APP-LOG-TAIL %s", strings.Join(lines, " | "))
		} else {
			t.Logf("APP-LOG-TAIL (مفيش سجل: %v)", err)
		}
		t.Fatal("البرنامج ما سجّلش نفسه في الوقت المتوقع")
	}
	for i := 0; i < 60 && !portAnswers(in.Port); i++ {
		time.Sleep(250 * time.Millisecond)
	}
	if !portAnswers(in.Port) {
		t.Fatal("لوحة البرنامج ما بقتش ترد")
	}

	// تذكرة الدخول اللي اتقرات فور الإطلاق.
	entry := "http://127.0.0.1:" + strconv.Itoa(in.Port) + "/t/" + ticket
	// ومفيش أي تذكرة في السجل: ده اللي كان بيتفتح بيه اللوحة قبل 1.4.68.
	if b, err := os.ReadFile(filepath.Join(data, "app.log")); err == nil {
		if strings.Contains(string(b), "/t/") || strings.Contains(string(b), "panel-entry") {
			t.Fatalf("السجل فيه أثر تذكرة دخول — الباب ده لازم يفضل مقفول")
		}
	}
	t.Logf("BUTTON-ENTRY from=file")

	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar, Timeout: 60 * time.Second}
	resp, err := cl.Get(entry)
	if err != nil {
		t.Fatalf("الدخول من باب البرنامج: %v", err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("باب الدخول رد بحالة %d", resp.StatusCode)
	}
	if len(jar.Cookies(resp.Request.URL)) == 0 {
		t.Fatal("الدخول ماعملش كوكي اللوحة")
	}

	// نفس طلب الزرار بالحرف.
	applyURL := "http://127.0.0.1:" + strconv.Itoa(in.Port) + "/api/update/apply"
	ar, err := cl.Post(applyURL, "application/json", nil)
	if err != nil {
		t.Fatalf("طلب التحديث: %v", err)
	}
	body, _ := io.ReadAll(ar.Body)
	ar.Body.Close()
	t.Logf("BUTTON-APPLY status=%d body=%s", ar.StatusCode, firstN(string(body), 300))
	var ans struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
		Why     string `json:"why"`
	}
	if err := json.Unmarshal(body, &ans); err != nil {
		t.Fatalf("رد الزرار مش JSON: %v — %s", err, firstN(string(body), 300))
	}
	if !ans.OK {
		t.Fatalf("الزرار رفض التحديث: %s", ans.Why)
	}

	m, err := fetchManifest(releaseManifestURL)
	if err != nil {
		t.Fatalf("مانيفست حي: %v", err)
	}
	if ans.Version != m.Version {
		t.Fatalf("الزرار قال %s والمانيفست الحي %s", ans.Version, m.Version)
	}

	var finalSHA, marker, ver string
	okPort := false
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		if h, err := fileSHA256(appExe); err == nil && strings.EqualFold(h, m.SHA256) {
			finalSHA = h
		}
		if _, err := os.Stat(markerPath(updateDir(), m.Version)); err == nil {
			marker = markerPath(updateDir(), m.Version)
		}
		if b, err := os.ReadFile(filepath.Join(data, "app.log")); err == nil {
			for _, ln := range strings.Split(string(b), "\n") {
				if strings.Contains(ln, `"ev":"app-start"`) && strings.Contains(ln, `"version":"`+m.Version+`"`) {
					ver = m.Version
				}
			}
		}
		if in2 := readInstance(); in2 != nil && portAnswers(in2.Port) {
			okPort = true
		}
		if finalSHA != "" && marker != "" && ver == m.Version && okPort {
			break
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("BUTTON-RESULT sha=%s marker=%s log_version=%s port_ok=%v", finalSHA, marker, ver, okPort)
	if finalSHA == "" || marker == "" || ver != m.Version || !okPort {
		killByName(t, "LaptopToolbox.exe")
		t.Fatalf("زرار التحديث ما كملش: sha=%q marker=%q ver=%q port=%v", finalSHA, marker, ver, okPort)
	}
	t.Logf("REAL-WINDOWS update-button ok from=1.4.60 to=%s marker=%s port=%v", m.Version, filepath.Base(marker), okPort)
	killByName(t, "app.exe")
}
