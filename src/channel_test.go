package main

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// capRT: بديل الشبكة في الاختبارات — بيسجّل اللي بيتبعت وبيرجّع رد ثابت.
// حراسة: قناة الأوامر مقفولة في البناء ده، فالاختبارات اللي بتشغّل القناة بتتخطّى.
// الإثبات إن القناة مقفولة من الكود موجود في TestCommandChannelClosedInThisBuild.
func skipIfChannelClosed(t *testing.T) {
	t.Helper()
	if !commandChannelBuildEnabled {
		t.Skip("قناة الأوامر مقفولة في البناء ده")
	}
}

type capRT struct {
	mu     sync.Mutex
	posts  []string
	gets   int
	body   string
	fail   bool
	status int
}

func (c *capRT) RoundTrip(r *http.Request) (*http.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fail {
		return nil, errors.New("no network")
	}
	code := c.status
	if code == 0 {
		code = 200
	}
	hdr := http.Header{}
	hdr.Set("Content-Type", "application/json")
	if r.Method == "GET" {
		c.gets++
		return &http.Response{StatusCode: code, Header: hdr, Body: io.NopCloser(strings.NewReader(c.body)), Request: r}, nil
	}
	b, _ := io.ReadAll(r.Body)
	c.posts = append(c.posts, string(b))
	return &http.Response{StatusCode: 200, Header: hdr, Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
}

func (c *capRT) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.posts)
}

func (c *capRT) all() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Join(c.posts, "\n")
}

// useChannelNet: بيحوّل كل اتصالات القناة للرد الوهمي، وبيرجّع الحالة بعد الاختبار.
func useChannelNet(t *testing.T) *capRT {
	t.Helper()
	rt := &capRT{}
	old := channelHTTPClient()
	setChannelClient(&http.Client{Timeout: 2 * time.Second, Transport: rt})
	t.Cleanup(func() { setChannelClient(old) })
	return rt
}

func resetChannelState(t *testing.T) {
	t.Helper()
	stopChannel() // نقفل أي جوروتين قناة من اختبار سابق قبل ما نغيّر مجلد البيانات
	withDataDir(t)
	// 1.3.8: القناة مقفولة افتراضيًا، فالاختبارات بتفتحها بنفسها + رمز موضوع ومفتاح نتائج.
	oldOn := appCfg.ChannelOn
	appCfg.ChannelOn = true
	t.Cleanup(func() { appCfg.ChannelOn = oldOn })
	if rp, err := ecdh.X25519().GenerateKey(rand.Reader); err == nil {
		_ = saveChanID(chanIdentity{Suffix: "testsuffix01", ResPub: base64.StdEncoding.EncodeToString(rp.PublicKey().Bytes())})
	}
	chanMu.Lock()
	chanSeen = map[string]bool{}
	chanLastID = ""
	chanLastErr = ""
	chanLastAt = time.Time{}
	chanMu.Unlock()
	pendMu.Lock()
	pendings = map[string]*command{}
	pendOrder = nil
	pendMu.Unlock()
}

// signedCmd: أمر موقّع صح — الأساس اللي كل اختبارات الرفض بتعدّل فيه حاجة واحدة.
func signedCmd(t *testing.T, cmd, arg, data, sha string, size int64) *command {
	t.Helper()
	priv := useCmdKey(t)
	now := time.Now().UTC()
	c := &command{
		ID:      strings.Repeat("ab", 16),
		Cmd:     cmd,
		Dev:     deviceID(),
		Ver:     version,
		Arg:     arg,
		Data:    data,
		SHA256:  sha,
		Size:    size,
		Issued:  now.Add(-30 * time.Second).Format(time.RFC3339),
		Expires: now.Add(5 * time.Minute).Format(time.RFC3339),
	}
	c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(c.canonical())))
	return c
}

func TestCmdVerifyAcceptsGoodCommand(t *testing.T) {
	skipIfChannelClosed(t)
	c := signedCmd(t, "ping", "", "", "", 0)
	if err := verifyCommand(c, time.Now()); err != nil {
		t.Fatalf("أمر سليم اترفض: %v", err)
	}
}

func TestCmdVerifyRejectsBadCommands(t *testing.T) {
	skipIfChannelClosed(t)
	base := func() *command { return signedCmd(t, "ping", "", "", "", 0) }

	badSig := base()
	raw, _ := base64.StdEncoding.DecodeString(badSig.Sig)
	raw[0] ^= 0xFF
	badSig.Sig = base64.StdEncoding.EncodeToString(raw)

	notAllowed := base()
	notAllowed.Cmd = "rm"
	notAllowed.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(notAllowed.canonical())))

	tampered := base()
	tampered.Arg = "something"

	longLife := base()
	longLife.Issued = time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	longLife.Expires = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	longLife.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(longLife.canonical())))

	future := base()
	future.Issued = time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339)
	future.Expires = time.Now().UTC().Add(35 * time.Minute).Format(time.RFC3339)
	future.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(future.canonical())))

	badID := base()
	badID.ID = "ZZZ"
	badID.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(badID.canonical())))

	cases := []struct {
		name string
		c    *command
		at   time.Time
	}{
		{"توقيع مش مطابق", badSig, time.Now()},
		{"أمر مش مسموح", notAllowed, time.Now()},
		{"محتوى اتغيّر بعد التوقيع", tampered, time.Now()},
		{"عمر أطول من ١٠ دقايق", longLife, time.Now()},
		{"من المستقبل", future, time.Now()},
		{"معرّف غلط", badID, time.Now()},
		{"منتهي", base(), time.Now().Add(20 * time.Minute)},
	}
	for _, tc := range cases {
		if err := verifyCommand(tc.c, tc.at); err == nil {
			t.Fatalf("%s: كان لازم يترفض ومحصلش", tc.name)
		}
	}
}

func TestCmdReplayRejected(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	rt := useChannelNet(t)
	c := signedCmd(t, "ping", "", "", "", 0)
	b, _ := json.Marshal(c)
	msg := base64.StdEncoding.EncodeToString(b)
	handleChannelMessage("ev1", msg, time.Now())
	handleChannelMessage("ev2", msg, time.Now())
	if got := rt.count(); got != 1 {
		t.Fatalf("أمر متكرر اتنفّذ: اتبعت %d نتيجة، المفروض 1", got)
	}
}

func TestMutatingCommandWaitsForApproval(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	rt := useChannelNet(t)
	old := appCfg.UpdateManifest
	t.Cleanup(func() { appCfg.UpdateManifest = old })

	// 1.3.8: الأمر الوحيد اللي بيغيّر حاجة هو إعادة التشغيل، ومتغيّر في الاختبار.
	oldRestart := restartSelf
	restarted := 0
	restartSelf = func() error { restarted++; return nil }
	t.Cleanup(func() { restartSelf = oldRestart })

	c := signedCmd(t, "restart", "", "", "", 0)
	b, _ := json.Marshal(c)
	handleChannelMessage("ev1", base64.StdEncoding.EncodeToString(b), time.Now())

	if got := chanPendingList(); len(got) != 1 {
		t.Fatalf("الأمر مكانش مستني موافقة: %d", len(got))
	}
	if restarted != 0 {
		t.Fatal("أمر تغيير اتنفّذ قبل الموافقة")
	}
	// 1.3.8: النتيجة مشفّرة، فالإشعار بيتأكد من إنه اتبعت مش من نصه.
	if rt.count() != 1 {
		t.Fatalf("مكانش فيه إشعار انتظار: %d", rt.count())
	}

	pend := takePending(c.ID)
	if pend == nil {
		t.Fatal("الأمر مش موجود في قايمة الانتظار")
	}
	if _, err := runCommand(pend); err != nil {
		t.Fatalf("التنفيذ بعد الموافقة فشل: %v", err)
	}
	if restarted != 1 {
		t.Fatalf("التغيير محصلش بعد الموافقة: %d", restarted)
	}
}

func TestRejectedCommandNotRun(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	rt := useChannelNet(t)
	oldRestart := restartSelf
	restarted := 0
	restartSelf = func() error { restarted++; return nil }
	t.Cleanup(func() { restartSelf = oldRestart })

	c := signedCmd(t, "restart", "", "", "", 0)
	b, _ := json.Marshal(c)
	handleChannelMessage("ev1", base64.StdEncoding.EncodeToString(b), time.Now())
	pend := takePending(c.ID)
	if pend == nil {
		t.Fatal("الأمر مش موجود في قايمة الانتظار")
	}
	// مسار الرفض نفسه اللي في /api/channel/decide
	logEv("cmd-rejected", map[string]any{"id": pend.ID, "cmd": pend.Cmd})
	publishResult(pend, map[string]any{"rejected": true}, false, "المستخدم رفض الأمر")
	if restarted != 0 {
		t.Fatal("أمر مرفوض اتنفّذ")
	}
	// واحدة إشعار انتظار الموافقة، وواحدة إشعار الرفض.
	if rt.count() != 2 {
		t.Fatalf("الرفض مكانش مبلّغ: %d", rt.count())
	}
}

func TestPatchScriptGuards(t *testing.T) {
	resetChannelState(t)
	good := []byte("Get-CimInstance Win32_Battery | ConvertTo-Json -Compress")
	sum := sha256.Sum256(good)
	sha := hex.EncodeToString(sum[:])
	data := base64.StdEncoding.EncodeToString(good)

	c := &command{ID: "x", Cmd: "patch", Arg: "battery", Data: data, SHA256: sha, Size: int64(len(good))}
	if _, err := patchScript(c); err != nil {
		t.Fatalf("باتش سليم اترفض: %v", err)
	}
	if got, src := probeScript("battery"); got != string(good) || src != "file" {
		t.Fatalf("الباتش مكانش فعّال: src=%s len=%d", src, len(got))
	}

	bad := []struct {
		name string
		c    *command
	}{
		{"اسم مش معروف", &command{Cmd: "patch", Arg: "nope", Data: data, SHA256: sha, Size: int64(len(good))}},
		{"بصمة غلط", &command{Cmd: "patch", Arg: "battery", Data: data, SHA256: strings.Repeat("0", 64), Size: int64(len(good))}},
		{"حجم غلط", &command{Cmd: "patch", Arg: "battery", Data: data, SHA256: sha, Size: int64(len(good)) + 5}},
		{"مش base64", &command{Cmd: "patch", Arg: "battery", Data: "!!!", SHA256: sha, Size: 3}},
	}
	for _, tc := range bad {
		if _, err := patchScript(tc.c); err == nil {
			t.Fatalf("%s: كان لازم يترفض", tc.name)
		}
	}
}

func TestLogResultHasNoFreeText(t *testing.T) {
	resetChannelState(t)
	logEv("scan", map[string]any{"path": `C:\Users\ahmed\Documents`})
	sum, err := runCommand(&command{Cmd: "log", Arg: "50"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(sum)
	s := string(b)
	if strings.Contains(s, "ahmed") || strings.Contains(s, "Documents") || strings.Contains(s, "tail") {
		t.Fatalf("نتيجة السجل فيها تفاصيل: %s", s)
	}
	if !strings.Contains(s, "events") {
		t.Fatalf("نتيجة السجل مفيهاش عدّاد: %s", s)
	}
}

func TestPublishResultStripsPaths(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	rt := useChannelNet(t)
	c := &command{ID: strings.Repeat("cd", 16), Cmd: "ping"}
	publishResult(c, map[string]any{"ok": true}, false, `open C:\Users\ahmed\AppData\Local\ltb\app.log failed`)
	all := rt.all()
	if all == "" {
		t.Fatal("مفيش نتيجة اتبعتت")
	}
	// 1.3.8: النتيجة مشفّرة، فمفيش أي مسار ولا نص مكشوف جواها.
	if strings.Contains(all, "ahmed") || strings.Contains(all, "AppData") || strings.Contains(all, "app.log") {
		t.Fatalf("النتيجة فيها مسار جهاز: %s", all)
	}
	if !strings.Contains(all, `"e"`) || !strings.Contains(all, `"c"`) {
		t.Fatalf("النتيجة مش مشفّرة: %s", all)
	}
}

func TestChannelQuietWhenNoNetwork(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	rt := useChannelNet(t)
	rt.fail = true
	done := make(chan error, 1)
	go func() { done <- pollChannelOnce(time.Now()) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("من غير نت كان لازم يرجع خطأ")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("القناة علّقت من غير نت")
	}
	if rt.count() != 0 {
		t.Fatal("في نتيجة اتبعتت والقناة فاشلة")
	}

	startChannel()
	stopChannel()
	if rt.count() != 0 {
		t.Fatal("بدء القناة من غير نت بعت حاجة")
	}
}

func TestPollQuietOn404(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	rt := useChannelNet(t)
	rt.status = 404
	err := pollChannelOnce(time.Now())
	if err == nil {
		t.Fatal("404 كان لازم يرجع خطأ هادي")
	}
	if rt.count() != 0 {
		t.Fatal("404 عمل نتيجة")
	}
	if _, last, lastErr, _ := channelState(); lastErr == "" || last != "" {
		t.Fatalf("حالة القناة مكانتش واضحة: last=%q err=%q", last, lastErr)
	}
}

func TestPollExecutesSignedPing(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	rt := useChannelNet(t)
	c := signedCmd(t, "ping", "", "", "", 0)
	b, _ := json.Marshal(c)
	env, _ := json.Marshal(map[string]any{"id": "evt-1", "event": "message", "message": base64.StdEncoding.EncodeToString(b)})
	rt.body = string(env) + "\n"

	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("poll فشل: %v", err)
	}
	all := rt.all()
	if !isSeen(c.ID) {
		t.Fatalf("أمر ping موقّع مكانش اتنفّذ: %s", all)
	}
	if !strings.Contains(all, `"c"`) {
		t.Fatalf("مفيش نتيجة مشفّرة اتبعتت: %s", all)
	}
	if chanLastID != "evt-1" {
		t.Fatalf("المؤشر مكانش اتحدّث: %q", chanLastID)
	}
}

func TestPollIgnoresGarbage(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	rt := useChannelNet(t)
	rt.body = "{}\nnot json\n" + `{"id":"e2","event":"message","message":"@@@"}` + "\n"
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("poll فشل: %v", err)
	}
	if rt.count() != 0 {
		t.Fatalf("كلام تالف عمل نتيجة: %s", rt.all())
	}
}

// ١) الأمر ما يتنفّذش مرتين حتى بعد إعادة تشغيل البرنامج: السجل على القرص.
func TestReplaySurvivesRestart(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	rt := useChannelNet(t)
	c := signedCmd(t, "ping", "", "", "", 0)
	b, _ := json.Marshal(c)
	msg := base64.StdEncoding.EncodeToString(b)
	handleChannelMessage("ev1", msg, time.Now())
	chanMu.Lock()
	chanSeen = map[string]bool{}
	chanMu.Unlock()
	loadChannelState()
	handleChannelMessage("ev2", msg, time.Now())
	if got := rt.count(); got != 1 {
		t.Fatalf("أمر اتنفّذ مرتين بعد إعادة التشغيل: %d نتيجة", got)
	}
}

// ٢) التوقيع بيغطي كل حقل، وأي تغيير في أي حقل بيترفض.
func TestSignatureCoversEveryField(t *testing.T) {
	skipIfChannelClosed(t)
	base := signedCmd(t, "config", "updateManifest", "https://a.test/x", "", 0)
	muts := map[string]func(*command){
		"id":      func(c *command) { c.ID = strings.Repeat("ef", 16) },
		"cmd":     func(c *command) { c.Cmd = "log" },
		"arg":     func(c *command) { c.Arg = "other" },
		"data":    func(c *command) { c.Data = "https://b.test/y" },
		"sha256":  func(c *command) { c.SHA256 = strings.Repeat("b", 64) },
		"size":    func(c *command) { c.Size = 99 },
		"dev":     func(c *command) { c.Dev = "another-device" },
		"ver":     func(c *command) { c.Ver = "9.9.9" },
		"issued":  func(c *command) { c.Issued = time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339) },
		"expires": func(c *command) { c.Expires = time.Now().UTC().Add(9 * time.Minute).Format(time.RFC3339) },
	}
	for name, mut := range muts {
		c := *base
		mut(&c)
		if err := verifyCommand(&c, time.Now()); err == nil {
			t.Fatalf("تغيير %s مكانش بيفسد التوقيع", name)
		}
	}
}

// ٢ب) مهلة أقصى: أمر عمره أطول من المسموح مرفوض.
func TestMaxLifeLimit(t *testing.T) {
	skipIfChannelClosed(t)
	c := signedCmd(t, "ping", "", "", "", 0)
	c.Issued = time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)
	c.Expires = time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
	c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(c.canonical())))
	if err := verifyCommand(c, time.Now()); err == nil {
		t.Fatal("أمر عمره ٤ ساعات اتعمل")
	}
}

// ٢ج) الأمر الموجّه لجهاز تاني بيترفض.
func TestDeviceBoundCommand(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	c := signedCmd(t, "ping", "", "", "", 0)
	c.Dev = "some-other-device-id"
	c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(c.canonical())))
	if err := verifyCommand(c, time.Now()); err == nil {
		t.Fatal("أمر لجهاز تاني اتعمل")
	}
	mine := signedCmd(t, "ping", "", "", "", 0)
	mine.Dev = deviceID()
	mine.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(mine.canonical())))
	if err := verifyCommand(mine, time.Now()); err != nil {
		t.Fatalf("أمر موجّه للجهاز ده اترفض: %v", err)
	}
}

// ٣) الموافقة مربوطة ببصمة الأمر، والمحتوى الكامل معروض.
func TestApprovalBoundToHash(t *testing.T) {
	resetChannelState(t)
	useChannelNet(t)
	c := signedCmd(t, "restart", "", "", "", 0)
	queueApproval(c)
	list := chanPendingList()
	if len(list) != 1 {
		t.Fatal("الأمر مكانش في الانتظار")
	}
	if list[0]["hash"] != cmdHash(c) {
		t.Fatalf("البصمة المعروضة مش بصمة الأمر: %v", list[0]["hash"])
	}
	if !strings.Contains(list[0]["content"].(string), "إعادة تشغيل") {
		t.Fatalf("المحتوى الكامل مش معروض: %v", list[0]["content"])
	}
	c2 := *c
	c2.Arg = "x"
	if cmdHash(&c2) == list[0]["hash"] {
		t.Fatal("تغيير الأمر مكانش بيغيّر البصمة")
	}
}

// ٥) القفل بيلغي المعلّق، وأي أمر بعد القفل مبيتنفّذش.
func TestLockCancelsPending(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	rt := useChannelNet(t)
	old := appCfg.ChannelOn
	t.Cleanup(func() { appCfg.ChannelOn = old })

	c := signedCmd(t, "config", "updateManifest", "https://example.test/c.json", "", 0)
	queueApproval(c)
	if n := clearPending(); n != 1 {
		t.Fatalf("القفل مكانش لغى المعلّق: %d", n)
	}
	if len(chanPendingList()) != 0 {
		t.Fatal("لسه فيه أوامر معلّقة بعد القفل")
	}
	appCfg.ChannelOn = false
	b, _ := json.Marshal(signedCmd(t, "ping", "", "", "", 0))
	handleChannelMessage("ev9", base64.StdEncoding.EncodeToString(b), time.Now())
	if rt.count() != 0 {
		t.Fatal("أمر اتنفّذ والقناة مقفولة")
	}
}

// ٦) مهلة القياس بتقتل عملية powershell نفسها، مش الـgoroutine بس.
func TestTimeoutKillsProcess(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip("مفيش sleep على النظام ده")
	}
	pid := cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	time.Sleep(200 * time.Millisecond)
	killProcessTree(cmd)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("العملية لسه شغالة بعد المهلة")
	}
	if cmd.ProcessState == nil {
		t.Fatal("مفيش حالة للعملية")
	}
	if processAlive(pid) {
		t.Fatal("العملية لسه موجودة في النظام بعد القتل")
	}
}

// M1: أوامر التغيير لازم يكون معاها معرّف الجهاز.
func TestMutatingNeedsDevice(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	for _, cmd := range []string{"patch", "config", "restart"} {
		c := signedCmd(t, cmd, "updateManifest", "https://x.test/a", "", 0)
		c.Dev = ""
		c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(c.canonical())))
		if err := verifyCommand(c, time.Now()); err == nil {
			t.Fatalf("%s من غير dev اتعمل", cmd)
		}
	}
}

// أ٣: معرّف الجهاز إلزامي في أوامر القراءة كمان، مش أوامر التغيير بس.
func TestReadCommandsNeedDevice(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	for cmd := range allowedCmds {
		if !readOnly[cmd] {
			continue
		}
		c := signedCmd(t, cmd, "", "", "", 0)
		c.Dev = ""
		c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(c.canonical())))
		if err := verifyCommand(c, time.Now()); err == nil {
			t.Fatalf("أمر قراءة %s من غير dev اتعمل — المفروض يترفض", cmd)
		}
	}
}

// M3: حد السكريبت ٨ كيلو، والباتش القديم مبيشتغلش على نسخة تانية.
func TestScriptSizeAndVersion(t *testing.T) {
	resetChannelState(t)
	big := []byte(strings.Repeat("a", 9*1024))
	sum := sha256.Sum256(big)
	c := &command{Cmd: "patch", Arg: "battery", Data: base64.StdEncoding.EncodeToString(big), SHA256: hex.EncodeToString(sum[:]), Size: int64(len(big))}
	if _, err := patchScript(c); err == nil {
		t.Fatal("سكريبت ٩ كيلو اتحفظ")
	}
	// باتش سليم، وبعدها نسخة البرنامج تتغيّر → بيرجع للمدمج
	ok := []byte("Get-CimInstance Win32_Battery | ConvertTo-Json -Compress")
	s2 := sha256.Sum256(ok)
	c2 := &command{ID: "y", Cmd: "patch", Arg: "battery", Data: base64.StdEncoding.EncodeToString(ok), SHA256: hex.EncodeToString(s2[:]), Size: int64(len(ok))}
	if _, err := patchScript(c2); err != nil {
		t.Fatalf("باتش سليم اترفض: %v", err)
	}
	if got, src := probeScript("battery"); src != "file" || got != string(ok) {
		t.Fatalf("الباتش مش شغال: %s", src)
	}
	idx := loadScriptIndex()
	e := idx["battery"]
	e.Ver = "9.9.9"
	idx["battery"] = e
	if err := saveScriptIndex(idx); err != nil {
		t.Fatal(err)
	}
	if _, src := probeScript("battery"); src != "embedded" {
		t.Fatal("باتش لنسخة قديمة لسه شغال")
	}
}

// M3: رجوع لباتش وحش.
func TestRevertBadPatch(t *testing.T) {
	resetChannelState(t)
	good := []byte("Get-CimInstance Win32_Battery | ConvertTo-Json -Compress")
	g1 := sha256.Sum256(good)
	if _, err := patchScript(&command{ID: "a", Cmd: "patch", Arg: "battery", Data: base64.StdEncoding.EncodeToString(good), SHA256: hex.EncodeToString(g1[:]), Size: int64(len(good))}); err != nil {
		t.Fatal(err)
	}
	bad := []byte("Write-Output 'x'")
	b1 := sha256.Sum256(bad)
	if _, err := patchScript(&command{ID: "b", Cmd: "patch", Arg: "battery", Data: base64.StdEncoding.EncodeToString(bad), SHA256: hex.EncodeToString(b1[:]), Size: int64(len(bad))}); err != nil {
		t.Fatal(err)
	}
	if got, _ := probeScript("battery"); got != string(bad) {
		t.Fatal("الباتش الجديد مش شغال قبل الرجوع")
	}
	to, ok := revertScript("battery")
	if !ok || to != "prev" {
		t.Fatalf("الرجوع مشتغلش: %s %v", to, ok)
	}
	if got, _ := probeScript("battery"); got != string(good) {
		t.Fatal("الرجوع مرجّعش النسخة القديمة")
	}
}

// scan-detail: أسماء القياسات اللي فشلت ونوع كل فشل، من غير أي مسار أو اسم برنامج.
func TestScanDetailHasNoPersonalDetail(t *testing.T) {
	resetChannelState(t)
	raw := &Raw{At: time.Now()}
	raw.Mem = Probe{OK: false, TimedOut: true, Err: `open C:\Users\ahmed\AppData\Local\ltb\procs.ps1: timeout`, Detail: `C:\Users\ahmed\x.ps1`}
	raw.Battery = Probe{OK: false, Unsupported: true, Err: "مش مدعوم على النسخة دي"}
	raw.Disks = Probe{OK: true}
	raw.Physical = Probe{OK: true}
	raw.Procs = Probe{OK: false, Err: `powershell.exe exited 1`}
	raw.Events = Probe{OK: true}
	raw.Startup = Probe{OK: true}
	raw.Temp = Temp{Files: 3, Bytes: 10, Partial: true}

	oldRaw := lastRaw
	lastRaw = raw
	defer func() { lastRaw = oldRaw }()

	sum, err := runCommand(&command{Cmd: "scan-detail"})
	if err != nil {
		t.Fatalf("scan-detail فشل: %v", err)
	}
	b, _ := json.Marshal(sum)
	s := string(b)
	for _, bad := range []string{"ahmed", "AppData", "powershell.exe", `C:\`, "procs.ps1"} {
		if strings.Contains(s, bad) {
			t.Fatalf("المخرج فيه تفصيلة شخصية (%s): %s", bad, s)
		}
	}
	counts, _ := sum["counts"].(map[string]int)
	if counts["timeout"] != 1 || counts["unsupported"] != 1 || counts["error"] != 1 || counts["empty"] != 0 {
		t.Fatalf("عدّادات نوع الفشل غلط: %v", counts)
	}
	failed, _ := sum["failed"].([]string)
	if len(failed) != 3 || failed[0] != "الذاكرة" {
		t.Fatalf("أسماء القياسات الفاشلة غلط: %v", failed)
	}
	if sum["partial"] != true {
		t.Fatal("الفحص الجزئي مش معلّم")
	}
	if sum["total"] != 7 {
		t.Fatalf("إجمالي القياسات غلط: %v", sum["total"])
	}
	line, _ := sum["line"].(string)
	if !strings.Contains(line, "الذاكرة") || !strings.Contains(line, "جزئي") {
		t.Fatalf("السطر الملخّص غلط: %s", line)
	}
	if strings.Contains(line, "\n") {
		t.Fatalf("الملخص مش سطر واحد: %q", line)
	}
}

// scan-detail من غير فحص حديث: رسالة واضحة، مش نتيجة فاضية.
func TestScanDetailWithoutScan(t *testing.T) {
	resetChannelState(t)
	oldRaw := lastRaw
	lastRaw = nil
	defer func() { lastRaw = oldRaw }()
	if _, err := runCommand(&command{Cmd: "scan-detail"}); err == nil {
		t.Fatal("scan-detail رجّع نتيجة من غير فحص")
	}
}

// الموافقة المعلّقة بتنتهي مع الأمر: أمر عدّى وقته بيتشال من القايمة ومش بيتنفّذ.
func TestPendingApprovalExpires(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	old := appCfg.UpdateManifest
	t.Cleanup(func() { appCfg.UpdateManifest = old })
	appCfg.UpdateManifest = ""

	c := signedCmd(t, "config", "updateManifest", "https://example.test/expired.json", "", 0)
	c.Expires = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	queueApproval(c)

	if got := chanPendingList(); len(got) != 0 {
		t.Fatalf("أمر منتهي لسه معروض للموافقة: %v", got)
	}
	if pend := takePending(c.ID); pend != nil {
		t.Fatal("أمر منتهي لسه في قايمة الانتظار")
	}
	if appCfg.UpdateManifest != "" {
		t.Fatal("أمر منتهي غيّر الإعدادات")
	}
}

// أمر لسه في وقته بيفضل معروض.
func TestPendingApprovalFreshStays(t *testing.T) {
	skipIfChannelClosed(t)
	resetChannelState(t)
	c := signedCmd(t, "config", "updateManifest", "https://example.test/fresh.json", "", 0)
	queueApproval(c)
	if got := chanPendingList(); len(got) != 1 {
		t.Fatalf("أمر سليم مش معروض: %v", got)
	}
	takePending(c.ID)
}
