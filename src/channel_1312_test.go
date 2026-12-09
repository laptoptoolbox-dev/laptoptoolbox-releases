package main

// اختبارات 1.3.12: إصلاحات القناة اللي كانت من غير اختبار، وحارس العنوان المدمج،
// وفصل التشخيص التلقائي عن أي مسار تنفيذ.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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
	oldOn := appCfg.ChannelOn
	appCfg.ChannelOn = true
	t.Cleanup(func() { appCfg.ChannelOn = oldOn })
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
