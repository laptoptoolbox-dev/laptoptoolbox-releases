//go:build windows

package main

// 1.4.66: مسار التحديث الكامل من سطر الأوامر (--check-update --yes) على ويندوز
// حقيقي، من غير لوحة ومن غير متصفح: مانيفست حي موقّع ← تحقق ← تنزيل ← استبدال
// ← إعادة تشغيل ← علامة ← خدمة. النسخة «القديمة» هنا بناء من نفس السورس برقم
// أقدم (1.4.60) عشان المانيفست الحي (1.4.65) يبقى أحدث منه فعلًا.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestWindowsInstallReadersUpdateCLI(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	const liveManifest = "https://raw.githubusercontent.com/laptoptoolbox-dev/laptoptoolbox-releases/main/manifest.json"
	work, err := os.MkdirTemp("", "ltb-cliupd-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(work) }()
	home := filepath.Join(work, "home")
	appdata := filepath.Join(home, "AppData", "Roaming")
	local := filepath.Join(home, "AppData", "Local")
	data := filepath.Join(appdata, "LaptopToolbox")
	for _, d := range []string{appdata, local, data} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// بناء «قديم» من نفس السورس برقم 1.4.60 (المانيفست الحي 1.4.65 أحدث منه)
	oldBuild := filepath.Join(work, "old.exe")
	cmd := exec.Command("go", "build", "-ldflags",
		"-X main.version=1.4.60 -X main.defaultUpdateManifest="+liveManifest, "-o", oldBuild, ".")
	wd, _ := os.Getwd()
	cmd.Dir = wd
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("بناء 1.4.60: %v\n%s", err, firstN(string(b), 600))
	}
	appExe := filepath.Join(work, "LaptopToolbox.exe")
	if err := copySelfVerified(oldBuild, appExe); err != nil {
		t.Fatalf("تحضير البرنامج: %v", err)
	}

	env := append(os.Environ(), "APPDATA="+appdata, "LOCALAPPDATA="+local, "USERPROFILE="+home)
	runCLI := func(tag string) string {
		out := filepath.Join(work, "cli-"+tag+".txt")
		f, _ := os.Create(out)
		c := exec.Command(appExe, "--check-update", "--yes")
		c.Dir = work
		c.Env = env
		c.Stdout = f
		c.Stderr = f
		err := c.Run()
		f.Close()
		b, _ := os.ReadFile(out)
		for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			t.Logf("CLI-OUT[%s] %s", tag, firstN(ln, 300))
		}
		t.Logf("CLI-EXIT[%s] err=%v", tag, err)
		return string(b)
	}

	first := runCLI("install")
	// البصمة والإصدار من المانيفست الحي نفسه (مش ثابت في الاختبار)
	re := regexp.MustCompile(`UPDATE-CLI found version=([0-9.]+) size=(\d+) sha256=([0-9a-f]{64})`)
	mm := re.FindStringSubmatch(first)
	if mm == nil {
		t.Fatalf("الأمر ما لقاش تحديث حي. المخرجات: %s", firstN(first, 400))
	}
	if strings.Contains(first, "UPDATE-CLI fail") {
		t.Fatalf("الأمر رجّع فشل قبل التحديث: %s", firstN(first, 500))
	}
	wantVer, wantSHA := mm[1], mm[3]
	t.Logf("CLI-TARGET version=%s sha256=%s", wantVer, wantSHA)
	wantMarker := "started-" + strings.ReplaceAll(wantVer, ".", "_") + ".txt"

	var finalSHA, marker, ver string
	okPort := false
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		if h, err := fileSHA256(appExe); err == nil && strings.EqualFold(h, wantSHA) {
			finalSHA = h
		}
		filepath.Walk(filepath.Join(data, "update"), func(p string, info os.FileInfo, err error) error {
			if err == nil && info != nil && !info.IsDir() && strings.HasPrefix(info.Name(), "started-") {
				marker = p
			}
			return nil
		})
		if b, err := os.ReadFile(filepath.Join(data, "app.log")); err == nil {
			for _, ln := range strings.Split(string(b), "\n") {
				if strings.Contains(ln, `"ev":"app-start"`) && strings.Contains(ln, `"version":"`+wantVer+`"`) {
					ver = wantVer
				}
			}
		}
		if finalSHA != "" && marker != "" && ver == wantVer {
			if b, err := os.ReadFile(filepath.Join(data, "instance.json")); err == nil {
				var in instInfo
				if json.Unmarshal(b, &in) == nil && portAnswers(in.Port) {
					okPort = true
				}
			}
		}
		if finalSHA != "" && marker != "" && okPort && ver == wantVer {
			break
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("CLI-RESULT sha=%s marker=%s log_version=%s port_ok=%v", finalSHA, marker, ver, okPort)
	if finalSHA == "" || marker == "" || ver != wantVer || !okPort {
		killByName(t, "LaptopToolbox.exe")
		t.Fatalf("مسار الـCLI ما كملش: sha=%q marker=%q ver=%q port=%v", finalSHA, marker, ver, okPort)
	}
	t.Logf("REAL-WINDOWS cli-update ok from=1.4.60 to=%s marker=%s (want %s) port=%v", ver, filepath.Base(marker), wantMarker, okPort)

	// فرع «على أحدث إصدار» مش بيتقاس هنا: النسخة اللي بتتركّب هي آخر إصدار
	// منشور (1.4.65)، ودي ماعندهاش الفلاج، فإعادة الأمر عليها بتفتح البرنامج
	// عادي ومابقفلش. الفرع مغطّى في TestUpdateCLIUpToDateSaysUpToDate.
	killByName(t, "LaptopToolbox.exe")
}
