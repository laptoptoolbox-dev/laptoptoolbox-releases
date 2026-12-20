//go:build windows

package main

// 1.4.66: مسار التحديث الكامل من سطر الأوامر (--check-update --yes) على ويندوز
// حقيقي: مانيفست موقّع ← تحقق ← تنزيل ← استبدال ← إعادة تشغيل ← علامة ← خدمة.
// الاختبار بيبني نسختين من نفس السورس (1.4.66 و1.4.67) بمفتاح اختبار، وبيخدم
// المانيفست والنسخة من سيرفر محلي.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsInstallReadersUpdateCLI(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	work, err := os.MkdirTemp("", "ltb-cliupd-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(work) }()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	build := func(out, v string) {
		cmd := exec.Command("go", "build", "-ldflags",
			"-X main.version="+v+" -X main.updatePubKey="+pubB64, "-o", out, ".")
		wd, _ := os.Getwd()
		cmd.Dir = wd
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("بناء %s: %v\n%s", v, err, firstN(string(b), 600))
		}
	}
	oldExe := filepath.Join(work, "old.exe")
	newExe := filepath.Join(work, "new.exe")
	build(oldExe, "1.4.66")
	build(newExe, "1.4.67")
	newSHA, err := fileSHA256(newExe)
	if err != nil {
		t.Fatal(err)
	}
	newBytes, err := os.ReadFile(newExe)
	if err != nil {
		t.Fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	now := time.Now().UTC()
	m := Manifest{Version: "1.4.67", URL: base + "/LaptopToolbox-1.4.67.exe",
		SHA256: newSHA, Size: int64(len(newBytes)),
		Issued: now.Format(time.RFC3339), Expires: now.Add(time.Hour).Format(time.RFC3339)}
	m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(m.canonical())))
	manRaw, _ := json.Marshal(m)
	manB64 := base64.StdEncoding.EncodeToString(manRaw)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			w.Write([]byte(manB64))
		case "/LaptopToolbox-1.4.67.exe":
			w.Write(newBytes)
		default:
			http.NotFound(w, r)
		}
	})}
	go srv.Serve(ln)
	defer srv.Close()

	home := filepath.Join(work, "home")
	appdata := filepath.Join(home, "AppData", "Roaming")
	local := filepath.Join(home, "AppData", "Local")
	data := filepath.Join(appdata, "LaptopToolbox")
	for _, d := range []string{appdata, local, data} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg, _ := json.Marshal(map[string]any{"updateManifest": base + "/manifest.json"})
	if err := os.WriteFile(filepath.Join(data, "config.json"), cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	appExe := filepath.Join(work, "LaptopToolbox.exe")
	if err := copySelfVerified(oldExe, appExe); err != nil {
		t.Fatalf("تحضير 1.4.66: %v", err)
	}

	env := append(os.Environ(), "APPDATA="+appdata, "LOCALAPPDATA="+local, "USERPROFILE="+home, "LTB_UPDATE_ALLOW_HTTP=1")
	outPath := filepath.Join(work, "cli.txt")
	of, _ := os.Create(outPath)
	c := exec.Command(appExe, "--check-update", "--yes")
	c.Dir = work
	c.Env = env
	c.Stdout = of
	c.Stderr = of
	runErr := c.Run()
	of.Close()
	if b, err := os.ReadFile(outPath); err == nil {
		for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			t.Logf("CLI-OUT %s", firstN(ln, 300))
		}
	}
	t.Logf("CLI-EXIT err=%v", runErr)

	var finalSHA, marker, ver string
	okPort := false
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		if h, err := fileSHA256(appExe); err == nil && strings.EqualFold(h, newSHA) {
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
				if strings.Contains(ln, `"ev":"app-start"`) {
					var ev struct {
						Version string `json:"version"`
					}
					if json.Unmarshal([]byte(ln), &ev) == nil && ev.Version != "" {
						ver = ev.Version
					}
				}
			}
		}
		if finalSHA != "" && marker != "" && ver == "1.4.67" {
			if b, err := os.ReadFile(filepath.Join(data, "instance.json")); err == nil {
				var in instInfo
				if json.Unmarshal(b, &in) == nil && portAnswers(in.Port) {
					okPort = true
				}
			}
		}
		if finalSHA != "" && marker != "" && okPort && ver == "1.4.67" {
			break
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("CLI-RESULT sha=%s marker=%s log_version=%s port_ok=%v", finalSHA, marker, ver, okPort)
	killByName(t, "LaptopToolbox.exe")
	if finalSHA == "" || marker == "" || ver != "1.4.67" || !okPort {
		t.Fatalf("مسار الـCLI ما كملش: sha=%q marker=%q ver=%q port=%v", finalSHA, marker, ver, okPort)
	}
	t.Logf("REAL-WINDOWS cli-update ok from=1.4.66 to=%s marker=%s port=%v", ver, filepath.Base(marker), okPort)
}
