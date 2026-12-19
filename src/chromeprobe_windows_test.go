//go:build windows

package main

// تشخيص منفصل تمامًا: هل كروم على ويندوز عنده مُرمّز AAC (mp4a.40.2)؟
// الصفحة بترفع نتيجتها للسيرفر المحلي، فالاختبار بيستنى النتيجة بدل ما يخمّن من الـDOM.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func findChrome(t *testing.T) string {
	t.Helper()
	for _, c := range []string{
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
	} {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	t.Fatalf("مفيش كروم ولا إيدج في المسارات المعتادة")
	return ""
}

const probePage = `<!doctype html><html><body><h1>probe</h1><script>
(async () => {
  const out = {ua: navigator.userAgent};
  try {
    const r = await AudioEncoder.isConfigSupported({codec:'mp4a.40.2', sampleRate:48000, numberOfChannels:1});
    out.aac = !!r.supported;
  } catch (e) { out.aac = 'err:' + e; }
  try { out.mrMp4 = MediaRecorder.isTypeSupported('video/mp4;codecs=avc1.42E01E,mp4a.40.2'); } catch (e) { out.mrMp4 = 'err:' + e; }
  try { out.mrAudioMp4 = MediaRecorder.isTypeSupported('audio/mp4'); } catch (e) { out.mrAudioMp4 = 'err:' + e; }
  if (out.mrAudioMp4 === true || out.aac === true) {
    try {
      const st = await navigator.mediaDevices.getUserMedia({audio:true});
      const mime = out.mrAudioMp4 ? 'audio/mp4' : 'audio/webm';
      const rec = new MediaRecorder(st, {mimeType: mime});
      const chunks = [];
      rec.ondataavailable = e => { if (e.data && e.data.size) chunks.push(e.data); };
      const done = new Promise(r => { rec.onstop = r; });
      rec.start(200);
      await new Promise(r => setTimeout(r, 2000));
      rec.stop();
      await done;
      const blob = new Blob(chunks, {type: rec.mimeType});
      const buf = new Uint8Array(await blob.arrayBuffer());
      let s = '';
      for (let i = 0; i < buf.length; i++) s += String.fromCharCode(buf[i]);
      out.mime = rec.mimeType;
      out.size = buf.length;
      out.b64 = btoa(s);
    } catch (e) { out.recErr = String(e); }
  }
  try { await fetch('/result', {method:'POST', body: JSON.stringify(out)}); } catch (e) {}
  document.title = 'done';
})();
</script></body></html>`

func TestWindowsInstallReadersChromeAAC(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	chrome := findChrome(t)
	if b, err := exec.Command(chrome, "--version").CombinedOutput(); err == nil {
		t.Logf("CHROME-VERSION %s", strings.TrimSpace(string(b)))
	}
	resCh := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/result" {
			b, _ := io.ReadAll(r.Body)
			select {
			case resCh <- string(b):
			default:
			}
			w.Write([]byte("ok"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(probePage))
	}))
	defer srv.Close()

	dir, err := os.MkdirTemp("", "ltb-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new", "--disable-gpu", "--no-sandbox", "--no-first-run",
		"--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream",
		"--autoplay-policy=no-user-gesture-required",
		"--user-data-dir="+filepath.Join(dir, "profile"),
		srv.URL+"/")
	cmd.Dir = dir
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("تشغيل كروم: %v", err)
	}
	defer func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() }()

	var body string
	select {
	case body = <-resCh:
	case <-time.After(100 * time.Second):
		t.Fatalf("كروم ما رفعش نتيجة في ١٠٠ ثانية. stderr: %s", firstN(stderr.String(), 500))
	}
	var res struct {
		UA         string `json:"ua"`
		AAC        any    `json:"aac"`
		MRMp4      any    `json:"mrMp4"`
		MRAudioMp4 any    `json:"mrAudioMp4"`
		Mime       string `json:"mime"`
		Size       int    `json:"size"`
		B64        string `json:"b64"`
		RecErr     string `json:"recErr"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatalf("نتيجة مش مفهومة: %v — %s", err, firstN(body, 300))
	}
	t.Logf("CHROME-RESULT aac=%v mrMp4=%v mrAudioMp4=%v", res.AAC, res.MRMp4, res.MRAudioMp4)
	t.Logf("CHROME-RESULT ua=%s", res.UA)
	if res.RecErr != "" {
		t.Logf("CHROME-RESULT recErr=%s", res.RecErr)
	}
	if res.B64 != "" {
		t.Logf("CHROME-RESULT mime=%s size=%d", res.Mime, res.Size)
		raw, derr := base64Decode(res.B64)
		if derr != nil {
			t.Logf("CHROME-RESULT فك الترميز فشل: %v", derr)
			return
		}
		out := filepath.Join(dir, "rec.bin")
		if werr := os.WriteFile(out, raw, 0o600); werr != nil {
			t.Logf("CHROME-RESULT كتابة الملف فشلت: %v", werr)
			return
		}
		n := 16
		if len(raw) < n {
			n = len(raw)
		}
		t.Logf("CHROME-RESULT أول %d بايت: % x", n, raw[:n])
		// ffprobe مش موجود على الـrunner: بنقرا نوع الترميز من صندوق العيّنة نفسه
		// (stsd) — mp4a يعني AAC، Opus يعني أوبس.
		has := func(tag string) bool { return strings.Contains(string(raw), tag) }
		t.Logf("CHROME-RESULT sample-entry mp4a=%v Opus=%v avc1=%v", has("mp4a"), has("Opus"), has("avc1"))
		if pb, perr := exec.LookPath("ffprobe"); perr == nil {
			o, ferr := exec.Command(pb, "-v", "error", "-show_entries", "stream=codec_name,codec_type",
				"-of", "default=nw=1", out).CombinedOutput()
			t.Logf("CHROME-RESULT ffprobe err=%v %s", ferr, strings.ReplaceAll(firstN(string(o), 400), "\n", " "))
		} else {
			t.Logf("CHROME-RESULT مفيش ffprobe على الـrunner")
		}
	}
}

func base64Decode(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}

