package main

// 1.4.68: حماية الباب اللي الـQA كسره — التذكرة المكتوبة في السجل.
//
// الاختبارين دول بيشتغلوا على البرنامج نفسه (مش على دوال بس):
//   ١) الحالة الافتراضية: من غير أي متغير بيئة، مفيش تذكرة في السجل ولا ملف
//      تذكرة، وأي توكن موجود في السجل بيتأكد إنه مابيفتحش اللوحة (403).
//   ٢) لما يتطلب الأمر: ملف تذكرة بصلاحية 0600، يفتح مرة واحدة بس، ويتشال
//      بعد الاستخدام، ومابيتكتبش في السجل.
//
// لو حد شال الشرط وخلى التذكرة تتكتب في السجل دايمًا، الاختبار الأول بيفشل.

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// buildProbeApp: بيني البرنامج الحالي مرة واحدة ويستخدمه الاختبارين.
func buildProbeApp(t *testing.T) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "probe.exe")
	cmd := exec.Command("go", "build", "-o", out, ".")
	wd, _ := os.Getwd()
	cmd.Dir = wd
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("بناء البرنامج: %v\n%s", err, firstN(string(b), 500))
	}
	return out
}

// startApp: بيشغل البرنامج بمجلد بيانات خاص ويرجّع البورت والعملية.
func startApp(t *testing.T, exe string, env ...string) (int, *exec.Cmd) {
	t.Helper()
	work := t.TempDir()
	data := filepath.Join(work, "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	old := dataDirPath()
	setDataDir(data)
	t.Cleanup(func() { setDataDir(old) })
	appExe := filepath.Join(data, "app.exe")
	if err := copySelfVerified(exe, appExe); err != nil {
		t.Fatalf("تحضير البرنامج: %v", err)
	}
	cmd := exec.Command(appExe)
	cmd.Env = append(append(os.Environ(), "LTB_DATA_DIR="+data), env...)
	if err := cmd.Start(); err != nil {
		t.Fatalf("تشغيل البرنامج: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		time.Sleep(300 * time.Millisecond)
	})
	var port int
	for i := 0; i < 120; i++ {
		if got := readInstance(); got != nil && got.Pid == cmd.Process.Pid {
			port = got.Port
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if port == 0 {
		t.Fatal("البرنامج ما سجّلش نفسه في الوقت المتوقع")
	}
	for i := 0; i < 80 && !portAnswers(port); i++ {
		time.Sleep(250 * time.Millisecond)
	}
	if !portAnswers(port) {
		t.Fatal("لوحة البرنامج ما بقتش ترد")
	}
	return port, cmd
}

// الحالة الافتراضية: مفيش تذكرة في السجل، ومفيش توكن في السجل يفتح اللوحة.
func TestPanelTicketNoTicketInLogByDefault(t *testing.T) {
	exe := buildProbeApp(t)
	port, _ := startApp(t, exe)
	logPath := filepath.Join(dataDirPath(), "app.log")
	var raw []byte
	for i := 0; i < 40; i++ {
		if b, err := os.ReadFile(logPath); err == nil && len(b) > 0 {
			raw = b
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if raw == nil {
		t.Fatal("مفيش سجل خالص — مش قادر أتأكد من الحالة الافتراضية")
	}
	s := string(raw)
	if strings.Contains(s, "panel-entry") || strings.Contains(s, "/t/") {
		t.Fatalf("السجل فيه أثر تذكرة دخول والحالة الافتراضية مفروض مقفولة")
	}
	// توكن صناعي: بنزرعه في السجل ونشوف هل بيفتح اللوحة. الرقم ده لازم يكون
	// ١ على الأقل — قبل كده كان صفر ومفيش حاجة بتتقاس.
	synthetic := "0123456789abcdef0123456789abcdef"
	if err := os.WriteFile(logPath, append(raw, []byte(`{"t":"x","ev":"probe","ticket":"`+synthetic+`"}`+"\n")...), 0o600); err != nil {
		t.Fatalf("زرع التوكن الصناعي: %v", err)
	}
	raw, _ = os.ReadFile(logPath)
	s = string(raw)
	// أي توكن سداسي في السجل: لو فتح اللوحة يبقى الباب مفتوح.
	re := regexp.MustCompile(`[0-9a-f]{32}`)
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	checked := 0
	for _, tk := range re.FindAllString(s, 5) {
		checked++
		resp, err := cl.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/t/" + tk)
		if err != nil {
			t.Fatalf("طلب باب الدخول: %v", err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("توكن من السجل فتح باب الدخول (حالة %d) — ده اللي الـQA كسره", resp.StatusCode)
		}
	}
	t.Logf("PANEL-TICKET default-off ok tokens_checked=%d", checked)
	if checked == 0 {
		t.Fatal("مفيش أي توكن اتجرّب على باب الدخول — الاختبار مش بيقيس حاجة")
	}
}

// لما يتطلب الأمر: ملف بصلاحية 0600، مرة واحدة، ويتشال بعد الاستخدام.
func TestPanelTicketFileSingleUse(t *testing.T) {
	exe := buildProbeApp(t)
	work := t.TempDir()
	tf := filepath.Join(work, "panel-ticket.txt")
	port, _ := startApp(t, exe, "LTB_PANEL_TICKET_FILE="+tf)

	var tk string
	for i := 0; i < 80; i++ {
		if b, err := os.ReadFile(tf); err == nil {
			tk = strings.TrimSpace(string(b))
			if len(tk) == 32 {
				break
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	if len(tk) != 32 {
		t.Fatal("مفيش ملف تذكرة صالح")
	}
	if st, err := os.Stat(tf); err == nil {
		if mode := st.Mode().Perm(); mode&0o077 != 0 {
			t.Fatalf("صلاحية ملف التذكرة %o — لازم 0600", mode)
		}
	}

	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	u := "http://127.0.0.1:" + strconv.Itoa(port) + "/t/" + tk
	resp, err := cl.Get(u)
	if err != nil {
		t.Fatalf("الدخول بالتذكرة: %v", err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("التذكرة ما فتحتش اللوحة (حالة %d)", resp.StatusCode)
	}
	// الملف بيتشال أول استخدام.
	gone := false
	for i := 0; i < 40; i++ {
		if _, err := os.Stat(tf); os.IsNotExist(err) {
			gone = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !gone {
		t.Fatal("ملف التذكرة فضل موجود بعد الاستخدام")
	}
	// ونفس التذكرة تاني مابتنفعش.
	cl2 := &http.Client{Timeout: 10 * time.Second}
	r2, err := cl2.Get(u)
	if err != nil {
		t.Fatalf("إعادة استخدام التذكرة: %v", err)
	}
	io.Copy(io.Discard, r2.Body)
	r2.Body.Close()
	if r2.StatusCode != http.StatusForbidden {
		t.Fatalf("التذكرة اشتغلت تاني (حالة %d) — لازم لمرة واحدة", r2.StatusCode)
	}
	// ومفيش أي أثر ليها في السجل.
	if b, err := os.ReadFile(filepath.Join(dataDirPath(), "app.log")); err == nil {
		if strings.Contains(string(b), tk) || strings.Contains(string(b), "/t/") {
			t.Fatal("التذكرة اتكتبت في السجل — ممنوع")
		}
	}
	t.Logf("PANEL-TICKET single-use ok file_removed=%v", gone)
}
