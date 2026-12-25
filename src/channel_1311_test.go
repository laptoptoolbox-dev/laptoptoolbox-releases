package main

// اختبارات 1.3.11: عائلة الفشل الصامت.
// القاعدة: المراقبة لو وقفت، الحالة لازم تقول كده، والواك دوغ لازم يرجّعها،
// وأمر بيتعلّق ما يوقفش السحب، وأي اسم برنامج ما يطلعش على القناة.

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func setChanRunning(t *testing.T, running bool) {
	t.Helper()
	chanMu.Lock()
	oldStop, oldDone := chanStop, chanDone
	if running {
		chanStop = make(chan struct{})
		chanDone = nil
	} else {
		chanStop = nil
		chanDone = nil
	}
	chanMu.Unlock()
	t.Cleanup(func() {
		chanMu.Lock()
		chanStop, chanDone = oldStop, oldDone
		chanMu.Unlock()
	})
}

func setChanLast(t *testing.T, at time.Time) {
	t.Helper()
	chanMu.Lock()
	old := chanLastAt
	chanLastAt = at
	chanMu.Unlock()
	t.Cleanup(func() {
		chanMu.Lock()
		chanLastAt = old
		chanMu.Unlock()
	})
}

func TestChannelStaleWhenLoopStopped(t *testing.T) {
	oldOff := appCfg.ChannelOff
	appCfg.ChannelOff = false
	t.Cleanup(func() { appCfg.ChannelOff = oldOff })
	setChanRunning(t, false)
	setChanLast(t, time.Now())
	if !channelStale(time.Now()) {
		t.Fatal("القناة اتحسبت حيّة والحلقة مش شغالة")
	}
}

func TestChannelStaleWhenLastPollOld(t *testing.T) {
	setChanRunning(t, true)
	setChanLast(t, time.Now().Add(-10*time.Minute))
	if !channelStale(time.Now()) {
		t.Fatal("آخر فحص قديم من ١٠ دقايق واتحسب حيّ")
	}
	setChanLast(t, time.Now().Add(-5*time.Second))
	if channelStale(time.Now()) {
		t.Fatal("فحص قبل ٥ ثواني اتحسب متوقف")
	}
}

func TestChannelStateReportsStale(t *testing.T) {
	oldOff := appCfg.ChannelOff
	appCfg.ChannelOff = false
	t.Cleanup(func() { appCfg.ChannelOff = oldOff })
	setChanRunning(t, true)
	setChanLast(t, time.Now().Add(-5*time.Minute))
	on, _, _, stale := channelState()
	if !on || !stale {
		t.Fatalf("الحالة مش بتقول إن المراقبة متوقفة: on=%v stale=%v", on, stale)
	}
}

func TestWatchdogRestartsStaleChannel(t *testing.T) {
	oldOff := appCfg.ChannelOff
	appCfg.ChannelOff = false
	t.Cleanup(func() { appCfg.ChannelOff = oldOff })
	pub := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if err := saveChanID(chanIdentity{Suffix: "testsuffix11", Pub: pub}); err != nil {
		t.Fatalf("هوية القناة: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(chanIDPath()) })
	setChanRunning(t, true)
	setChanLast(t, time.Now().Add(-10*time.Minute))
	if !checkChannelWatchdog(time.Now()) {
		t.Fatal("الواك دوغ ما اشتغلش على قناة متوقفة")
	}
	// اتسجل سطر في السجل، والحلقة الجديدة اشتغلت.
	lines := tailLog(60)
	found := false
	for _, l := range lines {
		if strings.Contains(l, "channel-watchdog") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("الواك دوغ عمل حاجة من غير ما يسجّل سطر")
	}
	chanMu.Lock()
	running := chanStop != nil
	chanMu.Unlock()
	if !running {
		t.Fatal("الحلقة ما اتعادتش")
	}
}

func TestWatchdogQuietWhenFresh(t *testing.T) {
	oldOff := appCfg.ChannelOff
	appCfg.ChannelOff = false
	t.Cleanup(func() { appCfg.ChannelOff = oldOff })
	// 1.4.90: الحارس بقى بيدوّر على رمز الموضوع والمفتاح كمان، فالقناة
	// «الشغالة» في الاختبار لازم تكون مضبوطة فعلًا.
	withDataDir(t)
	_ = saveChanID(chanIdentity{Suffix: "testsuffix01", Pub: chanPubTest})
	setChanRunning(t, true)
	setChanLast(t, time.Now().Add(-2*time.Second))
	if checkChannelWatchdog(time.Now()) {
		t.Fatal("الواك دوغ اتدخّل في قناة شغالة")
	}
}

func TestWatchdogQuietWhenChannelClosed(t *testing.T) {
	oldOff := appCfg.ChannelOff
	appCfg.ChannelOff = true
	t.Cleanup(func() { appCfg.ChannelOff = oldOff })
	setChanRunning(t, false)
	if checkChannelWatchdog(time.Now()) {
		t.Fatal("الواك دوغ فتح قناة المستخدم قافلها")
	}
}

func TestStuckCommandDoesNotFreezePolling(t *testing.T) {
	rt, priv := withResChannel(t)
	oldMax := cmdExecMax
	oldRun := opsRunCommand
	cmdExecMax = 30 * time.Millisecond
	opsRunCommand = func(c *command) (map[string]any, error) {
		time.Sleep(400 * time.Millisecond)
		return map[string]any{}, nil
	}
	t.Cleanup(func() { cmdExecMax = oldMax; opsRunCommand = oldRun })

	c := runSigned(t, rt, "ping", "")
	res := openResult(t, priv, c.ID, deviceID(), lastPost(t, rt))
	if res["ok"] == true {
		t.Fatalf("أمر متعلّق رجع نجاح: %v", res)
	}
	if s, _ := res["summary"].(string); !strings.Contains(s, "المهلة") {
		t.Fatalf("سبب التوقف مش واضح: %v", res)
	}
	// والسحب نفسه لسه شغال: أمر تاني بيتنفّذ.
	opsRunCommand = func(c *command) (map[string]any, error) { return map[string]any{"version": version}, nil }
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	c2 := &command{
		ID: hex.EncodeToString(buf), Cmd: "ping", Dev: deviceID(), Ver: version,
		Issued:  time.Now().UTC().Format(time.RFC3339),
		Expires: time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339),
	}
	c2 = sign(t, c2, testCmdPriv)
	rt.mu.Lock()
	rt.body = feed(t, cmdLine(t, c2))
	rt.posts = nil
	rt.mu.Unlock()
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة رجّعت خطأ: %v", err)
	}
	res2 := openResult(t, priv, c2.ID, deviceID(), lastPost(t, rt))
	if res2["ok"] != true {
		t.Fatalf("السحب وقف بعد أمر متعلّق: %v", res2)
	}
}

// الحمولة: الاسم مسموح جوه التشفير (سبكي لازم يشوف اللي بيوافق عليه)،
// وممنوع أي مسار أو اسم مستخدم.
func TestSpeedPayloadHasNameButNoPath(t *testing.T) {
	st := &startupStub{rows: []startupRow{
		{Name: "SomePrivateApp", State: "on", Hive: "HKCU"},
	}}
	st.install(t)
	list, err := speedListPayload(time.Now())
	if err != nil {
		t.Fatalf("القائمة فشلت: %v", err)
	}
	rb, _ := json.Marshal(list)
	raw := string(rb)
	if !strings.Contains(raw, "SomePrivateApp") {
		t.Fatal("اسم البند مش موجود — سبكي مش هيشوف اللي بيوافق عليه")
	}
	for _, bad := range []string{"C:\\", "/Users/", "/home/", "Sobky"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("مسار أو اسم مستخدم في الحمولة: %q", bad)
		}
	}
	id := list["items"].([]map[string]any)[0]["id"].(string)
	sum, err := speedApply(id, time.Now())
	if err != nil {
		t.Fatalf("التنفيذ فشل: %v", err)
	}
	rb2, _ := json.Marshal(sum)
	if !strings.Contains(string(rb2), "SomePrivateApp") {
		t.Fatal("اسم البند مش في نتيجة التنفيذ")
	}
	if !strings.Contains(string(rb2), `"before":"on"`) || !strings.Contains(string(rb2), `"after":"off"`) {
		t.Fatalf("النتيجة مش فيها قبل/بعد: %s", string(rb2))
	}
}
