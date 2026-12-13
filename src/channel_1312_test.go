package main

// اختبارات 1.3.12: إصلاحات القناة اللي كانت من غير اختبار، وحارس العنوان المدمج،
// وفصل التشخيص التلقائي عن أي مسار تنفيذ.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// ١) panic جوه الأمر لازم يرجع خطأ بسرعة، مش يستنى المهلة كلها ويتبلّغ «تعدّى المهلة».
func TestCommandPanicReturnsErrorNotTimeout(t *testing.T) {
	old := opsRunCommand
	opsRunCommand = func(c *command) (map[string]any, error) {
		panic("انفجار مقصود في الاختبار")
	}
	t.Cleanup(func() { opsRunCommand = old })
	start := time.Now()
	_, err := runCommandBounded(&command{ID: "abc", Cmd: "ping"}, 5*time.Second)
	took := time.Since(start)
	if err == nil {
		t.Fatal("panic رجع نجاح")
	}
	if !strings.Contains(err.Error(), "خطأ داخلي") {
		t.Fatalf("الخطأ مش مفهوم: %v", err)
	}
	if took > 2*time.Second {
		t.Fatalf("الأمر استنى المهلة بدل ما يرجع فورًا: %v", took)
	}
}

// ٢) أثناء أمر طويل، المراقبة مابتحسبش الحلقة واقفة (نبضة)، فالحارس مايبدأش حلقة تانية.
func TestLongCommandKeepsChannelFresh(t *testing.T) {
	old := opsRunCommand
	oldEvery := chanHeartbeatEvery
	chanHeartbeatEvery = 20 * time.Millisecond
	opsRunCommand = func(c *command) (map[string]any, error) {
		time.Sleep(300 * time.Millisecond)
		return map[string]any{"ok": true}, nil
	}
	t.Cleanup(func() {
		opsRunCommand = old
		chanHeartbeatEvery = oldEvery
	})
	// لازم يبان إن فيه حلقة شغالة، وإلا channelStale بترجّع «واقفة» على طول.
	chanMu.Lock()
	oldStop := chanStop
	chanStop = make(chan struct{})
	chanLastAt = time.Now().Add(-5 * time.Minute)
	chanMu.Unlock()
	t.Cleanup(func() {
		chanMu.Lock()
		chanStop = oldStop
		chanMu.Unlock()
	})
	done := make(chan struct{})
	go func() {
		_, _ = runCommandBounded(&command{ID: "abc", Cmd: "ping"}, 5*time.Second)
		close(done)
	}()
	time.Sleep(120 * time.Millisecond)
	if channelStale(time.Now()) {
		t.Fatal("القناة بانت واقفة وهي بتنفّذ أمرًا طويلًا — الحارس هيفتح حلقة تانية")
	}
	<-done
}

// ٣) أمر بدأ وماخلصش بيتسجل عند التشغيل مرة واحدة، والعلامة بتتشال.
func TestUnfinishedCommandIsRecorded(t *testing.T) {
	withDataDir(t)
	markUnfinishedCmd("env-123")
	if _, err := os.Stat(unfinishedCmdPath()); err != nil {
		t.Fatalf("العلامة ماتكتبتش: %v", err)
	}
	noteUnfinishedCmd()
	if _, err := os.Stat(unfinishedCmdPath()); err == nil {
		t.Fatal("العلامة لسه موجودة بعد ما اتسجلت")
	}
	b, err := os.ReadFile(filepath.Join(dataDirPath(), "app.log"))
	if err != nil {
		t.Fatalf("مفيش سجل: %v", err)
	}
	if !strings.Contains(string(b), "cmd-unfinished") {
		t.Fatal("مفيش سطر في السجل عن الأمر اللي ماخلصش")
	}
}

// ٤) كل رفض بيتسجل بسبب ثابت، ومفيش نص من برّه.
func TestRejectionLogsFixedReasonCodes(t *testing.T) {
	withDataDir(t)
	oldOff := appCfg.ChannelOff
	appCfg.ChannelOff = false
	t.Cleanup(func() { appCfg.ChannelOff = oldOff })
	handleChannelMessage("e1", "!!!not-base64!!!", time.Now())
	handleChannelMessage("e2", "eyJub3QiOiJhIGNvbW1hbmQifQ==", time.Now()) // JSON مش أمر
	b, _ := os.ReadFile(filepath.Join(dataDirPath(), "app.log"))
	log := string(b)
	for _, want := range []string{`"reason":"not-base64"`, `"reason":"bad-json"`} {
		if !strings.Contains(log, want) {
			t.Fatalf("مفيش سبب ثابت %s في السجل: %s", want, log)
		}
	}
	if strings.Contains(log, "!!!not-base64!!!") {
		t.Fatal("نص من برّه اتكتب في السجل")
	}
}

// ٥) التشخيص التلقائي مابيوصلش لأي مسار تنفيذ — بالكود نفسه.
func TestAutoDiagnoseCycleHasNoExecutionPath(t *testing.T) {
	b, err := os.ReadFile("autoagent.go")
	if err != nil {
		t.Fatalf("مش لاقي الملف: %v", err)
	}
	src := string(b)
	body := func(name string) string {
		i := strings.Index(src, "func "+name)
		if i < 0 {
			t.Fatalf("مش لاقي الدالة %s", name)
		}
		rest := src[i:]
		if j := strings.Index(rest[1:], "\nfunc "); j >= 0 {
			rest = rest[:j+1]
		}
		// الكومنتات مش كود: بنشيلها عشان كلمة في تعليق ماتتحسبش مسار تنفيذ.
		keep := []string{}
		for _, ln := range strings.Split(rest, "\n") {
			if strings.HasPrefix(strings.TrimSpace(ln), "//") {
				continue
			}
			keep = append(keep, ln)
		}
		return strings.Join(keep, "\n")
	}
	forbidden := []string{"autoApply", "runItem", "cleanApply", "speedApply", "startupSet", "selfUpdate", "channelUpdate"}
	for _, fn := range []string{"autoAgentTick", "autoRunNow", "autoCollect", "autoCollectWith"} {
		code := body(fn)
		for _, f := range forbidden {
			if strings.Contains(code, f) {
				t.Fatalf("%s فيها مسار تنفيذ (%s) — التشخيص لازم يقترح بس", fn, f)
			}
		}
	}
}

// ٦) windowsold وbt مابيخرجوش على القناة نهائيًا.
func TestDangerousCleanItemsNeverOnChannel(t *testing.T) {
	now := time.Now()
	list := cleanListPayload(now)
	for _, raw := range list["items"].([]map[string]any) {
		id, _ := raw["id"].(string)
		_ = id
	}
	// بنتحقق من الجدول نفسه بالاسم، مش من المعرّفات العشوائية.
	for _, bad := range []string{"windowsold", "bt"} {
		if !channelBlockedClean[bad] {
			t.Fatalf("البند %s مش في قائمة المنع", bad)
		}
		if _, err := cleanApply(issueForTest(bad, now), now); err == nil {
			t.Fatalf("clean-apply قبل البند %s من القناة", bad)
		}
	}
}

// issueForTest: معرّف صادر للبند المطلوب، عشان نجرب مسار الرفض نفسه.
func issueForTest(itemID string, now time.Time) string {
	it, ok := findItem(itemID)
	if !ok {
		return "0000000000"
	}
	return issuePut("clean", it.ID, it.Name, now)
}

// ٧) اللوحة بتقول بصراحة إن البناء مش فيه عنوان تحديث.
func TestPanelReportsMissingUpdateURL(t *testing.T) {
	withDataDir(t)
	oldDef := defaultUpdateManifest
	oldCfg := appCfg
	defaultUpdateManifest = ""
	appCfg = config{Port: 8099}
	t.Cleanup(func() { defaultUpdateManifest = oldDef; appCfg = oldCfg })
	mux := http.NewServeMux()
	registerUpdateURL(mux)
	code, body := guardedGet(t, mux, "/api/update/urlcheck")
	if code != 200 {
		t.Fatalf("code=%d", code)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("رد مش JSON: %v", err)
	}
	if out["set"] != false {
		t.Fatalf("البناء من غير عنوان اتقرأ كإنه مضبوط: %v", out)
	}
	if msg, _ := out["msg"].(string); !strings.Contains(msg, "لا يوجد عنوان تحديث") {
		t.Fatalf("الرسالة مش واضحة: %v", out["msg"])
	}
}

// ٨) ومع وجود العنوان، الحالة تبقى مضبوطة.
func TestPanelReportsPresentUpdateURL(t *testing.T) {
	withDataDir(t)
	oldDef := defaultUpdateManifest
	defaultUpdateManifest = "https://example.invalid/manifest.json"
	t.Cleanup(func() { defaultUpdateManifest = oldDef })
	mux := http.NewServeMux()
	registerUpdateURL(mux)
	_, body := guardedGet(t, mux, "/api/update/urlcheck")
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	if out["set"] != true {
		t.Fatalf("العنوان الموجود ماتقرأش: %v", out)
	}
}

// ٩) اللوحة بترفض اسم مضيف من برّه، وOrigin مختلف.
func TestPanelRejectsForeignHostAndOrigin(t *testing.T) {
	withDataDir(t)
	mux := http.NewServeMux()
	registerUpdateURL(mux)
	call := func(host, origin string) int {
		r := httptest.NewRequest("GET", "/api/update/urlcheck", nil)
		r.RemoteAddr = "127.0.0.1:5555"
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		r.AddCookie(&http.Cookie{Name: "lc", Value: token})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	if c := call("evil.example", ""); c != http.StatusForbidden {
		t.Fatalf("اسم مضيف غريب اتقبل: %d", c)
	}
	if c := call("127.0.0.1:8099", "http://evil.example"); c != http.StatusForbidden {
		t.Fatalf("Origin غريب اتقبل: %d", c)
	}
	if c := call("127.0.0.1:8099", "http://127.0.0.1:8099"); c != http.StatusOK {
		t.Fatalf("الطلب السليم اترفض: %d", c)
	}
	if c := call("localhost:8099", ""); c != http.StatusOK {
		t.Fatalf("localhost اترفض: %d", c)
	}
}

// ١٠) دورة السحب بتحط حد لعدد المغلفات، وبتقول في السجل إن فيه باقي.
func TestChannelPollCapsEnvelopesPerCycle(t *testing.T) {
	withDataDir(t)
	oldOff := appCfg.ChannelOff
	appCfg.ChannelOff = false
	t.Cleanup(func() { appCfg.ChannelOff = oldOff })
	rt := &capRT{}
	oldClient := channelHTTPClient()
	setChannelClient(&http.Client{Transport: rt})
	t.Cleanup(func() { setChannelClient(oldClient) })

	var b strings.Builder
	for i := 0; i < chanMaxPerPoll+5; i++ {
		env, _ := json.Marshal(map[string]string{"id": "k" + itoa10(i), "event": "keepalive"})
		b.WriteString(string(env))
		b.WriteString("\n")
	}
	rt.body = b.String()
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة فشلت: %v", err)
	}
	logb, _ := os.ReadFile(filepath.Join(dataDirPath(), "app.log"))
	if !strings.Contains(string(logb), "channel-batch-capped") {
		t.Fatalf("مفيش تسجيل لتجاوز الحد: %s", string(logb))
	}
}

func itoa10(n int) string {
	if n == 0 {
		return "0"
	}
	out := ""
	for n > 0 {
		out = string(rune('0'+n%10)) + out
		n /= 10
	}
	return out
}

// ١١) ملف إعدادات تالف: عرض الحالة، ومفيش إعادة بناء من غير ضغطة، والنسخة التالفة محفوظة.
func TestBrokenConfigNeedsClickAndKeepsBadCopy(t *testing.T) {
	dir := withDataDir(t)
	bad := []byte(`{"port": "مش رقم",`)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), bad, 0o600); err != nil {
		t.Fatal(err)
	}
	loadConfig()
	if cfgBrokenWhy == "" {
		t.Fatal("الملف التالف اتقرأ كإنه سليم")
	}
	mux := http.NewServeMux()
	registerConfigHealth(mux)
	code, body := guardedGet(t, mux, "/api/config/health")
	if code != 200 {
		t.Fatalf("code=%d", code)
	}
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	if out["broken"] != true {
		t.Fatalf("الحالة مش بتقول تالف: %v", out)
	}
	// من غير تأكيد: مرفوض والملف زي ما هو.
	post := func(body string) map[string]any {
		r := httptest.NewRequest("POST", "/api/config/rebuild", strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:5555"
		r.AddCookie(&http.Cookie{Name: "lc", Value: token})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var o map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &o)
		return o
	}
	res := post(`{"confirmed":false}`)
	if res["ok"] != false {
		t.Fatalf("قبل إعادة بناء من غير تأكيد: %v", res)
	}
	if cur, _ := os.ReadFile(filepath.Join(dir, "config.json")); string(cur) != string(bad) {
		t.Fatal("الملف اتغيّر من غير موافقة")
	}
	// بتأكيد: نسخة .bad بنفس البايتات + ملف جديد سليم.
	res = post(`{"confirmed":true}`)
	if res["ok"] != true {
		t.Fatalf("إعادة البناء فشلت: %v", res)
	}
	kept, err := os.ReadFile(filepath.Join(dir, "config.json.bad"))
	if err != nil || string(kept) != string(bad) {
		t.Fatalf("النسخة التالفة مش محفوظة زي ما كانت: %v", err)
	}
	fresh, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	var parsed config
	if err := json.Unmarshal(fresh, &parsed); err != nil {
		t.Fatalf("الملف الجديد مش JSON سليم: %v", err)
	}
	if parsed.Port != 8099 {
		t.Fatalf("الافتراضي مش مضبوط: %+v", parsed)
	}
	logb, _ := os.ReadFile(filepath.Join(dir, "app.log"))
	if !strings.Contains(string(logb), "config-rebuilt") {
		t.Fatal("مفيش سطر في السجل عن إعادة البناء")
	}
}

// ١٢) الخروج بعد التحديث: مرة واحدة بالظبط في المسارين، وصفر لو التحديث فشل.
func TestUpdateExitExactlyOnceBothPaths(t *testing.T) {
	withDataDir(t)
	oldUp := opsSelfUpdate
	oldExit := opsExit
	oldDelay := updateExitDelay
	var exits int32
	opsSelfUpdate = func(now time.Time) (string, error) { return "1.3.99", nil }
	opsExit = func() { atomic.AddInt32(&exits, 1) }
	updateExitDelay = 2 * time.Millisecond
	t.Cleanup(func() { opsSelfUpdate = oldUp; opsExit = oldExit; updateExitDelay = oldDelay })

	// المسار ١: زر اللوحة.
	mux := http.NewServeMux()
	registerUpdate(mux)
	r := httptest.NewRequest("POST", "/api/update/apply", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("المسار الأول رجع %d: %s", w.Code, w.Body.String())
	}
	time.Sleep(120 * time.Millisecond)
	if got := atomic.LoadInt32(&exits); got != 1 {
		t.Fatalf("المسار الأول: الخروج اتنفّذ %d مرة بدل مرة", got)
	}

	// المسار ٢: أمر القناة بعد الموافقة.
	rt, _ := withResChannel(t)
	c := runSigned(t, rt, "update", "")
	approveViaPanel(t, c.ID)
	time.Sleep(120 * time.Millisecond)
	if got := atomic.LoadInt32(&exits); got != 2 {
		t.Fatalf("المسار التاني: إجمالي الخروج %d بدل ٢", got)
	}

	// فشل التحديث: مفيش خروج خالص.
	opsSelfUpdate = func(now time.Time) (string, error) { return "", errNotNewer }
	c2 := runSigned(t, rt, "update", "")
	approveViaPanel(t, c2.ID)
	time.Sleep(120 * time.Millisecond)
	if got := atomic.LoadInt32(&exits); got != 2 {
		t.Fatalf("الخروج اتنفّذ بعد تحديث فاشل: %d", got)
	}
}
