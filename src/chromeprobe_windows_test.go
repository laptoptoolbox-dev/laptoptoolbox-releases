//go:build windows

package main

// تشخيص منفصل تمامًا: هل كروم على ويندوز عنده مُرمّز AAC (mp4a.40.2)؟
// بيتشغّل مع نفس الووركفلو (LTB_WIN_READERS=1) على windows-latest.

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func findChrome(t *testing.T) string {
	t.Helper()
	cands := []string{
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	t.Fatalf("مفيش كروم ولا إيدج في المسارات المعتادة")
	return ""
}

func TestWindowsInstallReadersChromeAAC(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	chrome := findChrome(t)
	if b, err := exec.Command(chrome, "--version").CombinedOutput(); err == nil {
		t.Logf("CHROME-EXE %s", chrome)
		t.Logf("CHROME-VERSION %s", strings.TrimSpace(string(b)))
	} else {
		t.Logf("CHROME-VERSION فشل: %v %s", err, firstN(string(b), 200))
	}

	page := `<!doctype html><html><body><pre id="out">pending</pre><script>
(async () => {
  const out = [];
  let aac = false;
  try {
    const r = await AudioEncoder.isConfigSupported({codec:'mp4a.40.2', sampleRate:48000, numberOfChannels:1});
    aac = !!r.supported;
  } catch (e) { out.push('ERR1=' + e); }
  out.push('AAC_SUPPORTED=' + aac);
  let mrMp4 = false;
  try { mrMp4 = MediaRecorder.isTypeSupported('video/mp4;codecs=avc1.42E01E,mp4a.40.2'); } catch (e) { out.push('ERR2=' + e); }
  out.push('MR_MP4=' + mrMp4);
  let mrAudio = false;
  try { mrAudio = MediaRecorder.isTypeSupported('audio/mp4'); } catch (e) { out.push('ERR3=' + e); }
  out.push('MR_AUDIO_MP4=' + mrAudio);
  if (mrAudio || aac) {
    try {
      const st = await navigator.mediaDevices.getUserMedia({audio:true});
      const mime = mrAudio ? 'audio/mp4' : 'audio/webm';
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
      out.push('MIME=' + rec.mimeType);
      out.push('SIZE=' + buf.length);
      out.push('B64=' + btoa(s));
    } catch (e) { out.push('ERRREC=' + e); }
  }
  document.getElementById('out').textContent = out.join('\n');
})();
</script></body></html>`

	dir, err := os.MkdirTemp("", "ltb-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	html := filepath.Join(dir, "probe.html")
	if err := os.WriteFile(html, []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	url := "file:///" + strings.ReplaceAll(filepath.ToSlash(html), " ", "%20")
	args := []string{
		"--headless=new", "--disable-gpu", "--no-sandbox", "--no-first-run",
		"--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream",
		"--autoplay-policy=no-user-gesture-required",
		"--user-data-dir=" + filepath.Join(dir, "profile"),
		"--virtual-time-budget=20000",
		"--dump-dom", url,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome, args...)
	cmd.Dir = dir
	b, err := cmd.CombinedOutput()
	dom := string(b)
	if err != nil {
		t.Logf("CHROME-ERR %v", err)
	}
	for _, line := range strings.Split(dom, "\n") {
		l := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(l, "AAC_SUPPORTED="), strings.HasPrefix(l, "MR_MP4="),
			strings.HasPrefix(l, "MR_AUDIO_MP4="), strings.HasPrefix(l, "MIME="),
			strings.HasPrefix(l, "SIZE="), strings.HasPrefix(l, "ERR"):
			t.Logf("CHROME-RESULT %s", l)
		case strings.HasPrefix(l, "B64="):
			raw, derr := base64.StdEncoding.DecodeString(strings.TrimPrefix(l, "B64="))
			if derr != nil {
				t.Logf("CHROME-RESULT فك الترميز فشل: %v", derr)
				continue
			}
			out := filepath.Join(dir, "rec.bin")
			if werr := os.WriteFile(out, raw, 0o600); werr != nil {
				t.Logf("CHROME-RESULT كتابة الملف فشلت: %v", werr)
				continue
			}
			t.Logf("CHROME-RESULT حُفظ %d بايت", len(raw))
			t.Logf("CHROME-RESULT أول 16 بايت: % x", raw[:min(16, len(raw))])
			if pb, perr := exec.LookPath("ffprobe"); perr == nil {
				o, ferr := exec.Command(pb, "-v", "error", "-show_entries", "stream=codec_name,codec_type",
					"-of", "default=nw=1", out).CombinedOutput()
				t.Logf("CHROME-RESULT ffprobe err=%v %s", ferr, firstN(string(o), 400))
			} else {
				t.Logf("CHROME-RESULT مفيش ffprobe على الـrunner (%v)", perr)
			}
		}
	}
}
