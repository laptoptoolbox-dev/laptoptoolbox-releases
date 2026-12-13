package main

// اختبارات قناة 1.3.8 — الأربعة اللي طلبها أنيس، على نفس مسار التشغيل الحقيقي:
// البرنامج بيسحب الموضوع، بيفك، بيتحقق، بينفّذ أو يرفض، وبينشر نتيجة مشفّرة.

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

// withChannel: يجهّز قناة مفتوحة على موضوع اختباري وشبكة وهمية.
func withChannel(t *testing.T) (*capRT, func()) {
	t.Helper()
	oldOff := appCfg.ChannelOff
	appCfg.ChannelOff = false
	// مفتاح نتائج اختباري، عشان publishResult تلاقي مين تشفّر له.
	resPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("توليد مفتاح النتايج: %v", err)
	}
	resPub := base64.StdEncoding.EncodeToString(resPriv.PublicKey().Bytes())
	if err := saveChanID(chanIdentity{Suffix: "testsuffix01", ResPub: resPub}); err != nil {
		t.Fatalf("مش قادر أكتب هوية القناة: %v", err)
	}
	rt := &capRT{}
	oldClient := channelHTTPClient()
	setChannelClient(&http.Client{Transport: rt})
	t.Cleanup(func() {
		appCfg.ChannelOff = oldOff
		setChannelClient(oldClient)
		_ = os.Remove(chanIDPath())
	})
	return rt, func() { appCfg.ChannelOff = oldOff }
}

func mkCmd(t *testing.T, id, cmd, dev string, issued time.Time, life time.Duration) *command {
	t.Helper()
	return &command{
		ID:      id,
		Cmd:     cmd,
		Dev:     dev,
		Ver:     version,
		Issued:  issued.UTC().Format(time.RFC3339),
		Expires: issued.Add(life).UTC().Format(time.RFC3339),
	}
}

func sign(t *testing.T, c *command, priv ed25519.PrivateKey) *command {
	t.Helper()
	c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(c.canonical())))
	return c
}

// feed: بيبني جسم رد ntfy اللي فيه الأمر (أو نص خام) زي ما السيرفر بيرجّعه.
func feed(t *testing.T, msg string) string {
	t.Helper()
	env, err := json.Marshal(map[string]string{"id": "msg1", "event": "message", "message": msg})
	if err != nil {
		t.Fatalf("مش قادر أبني رد ntfy: %v", err)
	}
	return string(env) + "\n"
}

func cmdLine(t *testing.T, c *command) string {
	t.Helper()
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("مش قادر أشفّر الأمر: %v", err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// ١) أمر موقّع صح بيتنفّذ.
func TestSignedCommandExecutes(t *testing.T) {
	rt, _ := withChannel(t)
	c := sign(t, mkCmd(t, strings.Repeat("ab", 16), "ping", deviceID(), time.Now(), 5*time.Minute), testCmdPriv)
	rt.body = feed(t, cmdLine(t, c))
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة رجّعت خطأ: %v", err)
	}
	if !isSeen(c.ID) {
		t.Fatal("الأمر الموقّع ما اتنفّذش (مش متسجل في اللي اتشاف)")
	}
	rt.mu.Lock()
	posts := append([]string{}, rt.posts...)
	rt.mu.Unlock()
	if len(posts) != 1 {
		t.Fatalf("المفروض نتيجة واحدة اتبعتت، اتبعت %d", len(posts))
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(posts[0]), &env); err != nil {
		t.Fatalf("النتيجة مش JSON: %v", err)
	}
	if env["e"] == nil || env["c"] == nil {
		t.Fatalf("النتيجة مش مشفّرة: %v", env)
	}
	if strings.Contains(posts[0], "القناة تعمل") || strings.Contains(posts[0], version) {
		t.Fatal("في نص مكشوف جوه النتيجة المنشورة")
	}
}

// ٢) أمر غير موقّع بيترفض.
func TestUnsignedCommandRejected(t *testing.T) {
	rt, _ := withChannel(t)
	c := mkCmd(t, strings.Repeat("cd", 16), "ping", deviceID(), time.Now(), 5*time.Minute)
	c.Sig = ""
	rt.body = feed(t, cmdLine(t, c))
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة رجّعت خطأ: %v", err)
	}
	if isSeen(c.ID) {
		t.Fatal("أمر غير موقّع اتنفّذ")
	}
	if rt.count() != 0 {
		t.Fatal("اتبعتت نتيجة لأمر مرفوض")
	}
}

// ٣) أمر منتهي الصلاحية بيترفض.
func TestExpiredCommandRejected(t *testing.T) {
	rt, _ := withChannel(t)
	issued := time.Now().Add(-30 * time.Minute)
	c := sign(t, mkCmd(t, strings.Repeat("ef", 16), "ping", deviceID(), issued, 10*time.Minute), testCmdPriv)
	rt.body = feed(t, cmdLine(t, c))
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة رجّعت خطأ: %v", err)
	}
	if isSeen(c.ID) {
		t.Fatal("أمر منتهي اتنفّذ")
	}
	if rt.count() != 0 {
		t.Fatal("اتبعتت نتيجة لأمر منتهي")
	}
}

// ٤) أمر موقّع صح لكن لجهاز تاني بيترفض.
func TestCommandForAnotherDeviceRejected(t *testing.T) {
	rt, _ := withChannel(t)
	other := strings.Repeat("9f", 16)
	if other == deviceID() {
		t.Fatal("معرّف الاختبار مساوي لمعرّف الجهاز")
	}
	c := sign(t, mkCmd(t, strings.Repeat("12", 16), "ping", other, time.Now(), 5*time.Minute), testCmdPriv)
	rt.body = feed(t, cmdLine(t, c))
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة رجّعت خطأ: %v", err)
	}
	if isSeen(c.ID) {
		t.Fatal("أمر جهاز تاني اتنفّذ")
	}
	if rt.count() != 0 {
		t.Fatal("اتبعتت نتيجة لأمر جهاز تاني")
	}
}

// القناة مقفولة افتراضيًا: مفيش أي طلب شبكة وهي مقفولة.
func TestChannelClosedByDefaultNoTraffic(t *testing.T) {
	oldOff := appCfg.ChannelOff
	appCfg.ChannelOff = true
	t.Cleanup(func() { appCfg.ChannelOff = oldOff })
	rt := &capRT{}
	oldClient := channelHTTPClient()
	setChannelClient(&http.Client{Transport: rt})
	t.Cleanup(func() { setChannelClient(oldClient) })
	if channelEnabled() {
		t.Fatal("القناة مفتوحة من غير قرار المستخدم")
	}
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة رجّعت خطأ: %v", err)
	}
	if rt.gets != 0 || rt.count() != 0 {
		t.Fatal("في طلب شبكة والقناة مقفولة")
	}
}

// مفيش موضوع ولا مفتاح ثابت في السورس.
func TestNoFixedSecretsInSource(t *testing.T) {
	for _, f := range []string{"channel.go", "update.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("مش قادر أقرأ %s: %v", f, err)
		}
		src := string(b)
		if strings.Contains(src, "var commandPubKey") {
			t.Fatalf("%s فيه مفتاح أوامر ثابت", f)
		}
		if m := regexp.MustCompile(`"ltb-(cmd|out)-[0-9a-f]{32}"`).FindString(src); m != "" {
			t.Fatalf("%s فيه موضوع ثابت: %s", f, m)
		}
	}
}

// النتيجة بتتفك بمفتاح أنيس الخاص، وبس.
func TestResultSealedToOwnerKey(t *testing.T) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("توليد مفتاح: %v", err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes())
	plain := []byte(`{"ok":true}`)
	sealed, err := sealResult(pubB64, plain, strings.Repeat("ab", 16), "dev1")
	if err != nil {
		t.Fatalf("التشفير فشل: %v", err)
	}
	var env struct {
		V    int
		E, C string
	}
	if err := json.Unmarshal(sealed, &env); err != nil {
		t.Fatalf("الغلاف مش JSON: %v", err)
	}
	ephRaw, _ := base64.StdEncoding.DecodeString(env.E)
	ephPub, err := ecdh.X25519().NewPublicKey(ephRaw)
	if err != nil {
		t.Fatalf("مفتاح مؤقت تالف: %v", err)
	}
	shared, err := priv.ECDH(ephPub)
	if err != nil {
		t.Fatalf("ECDH فشل: %v", err)
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, []byte(chanResDomain), []byte("res")), key); err != nil {
		t.Fatalf("HKDF فشل: %v", err)
	}
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		t.Fatalf("AEAD: %v", err)
	}
	raw, _ := base64.StdEncoding.DecodeString(env.C)
	aad := []byte(chanResDomain + "\n" + strings.Repeat("ab", 16) + "\n" + "dev1")
	open, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], aad)
	if err != nil {
		t.Fatalf("الفك فشل: %v", err)
	}
	if string(open) != string(plain) {
		t.Fatalf("النص المفكوك مختلف: %q", string(open))
	}
	// ومفتاح تاني مش بيفكها.
	other, _ := ecdh.X25519().GenerateKey(rand.Reader)
	shared2, _ := other.ECDH(ephPub)
	key2 := make([]byte, 32)
	_, _ = io.ReadFull(hkdf.New(sha256.New, shared2, []byte(chanResDomain), []byte("res")), key2)
	aead2, _ := chacha20poly1305.New(key2)
	if _, err := aead2.Open(nil, raw[:aead2.NonceSize()], raw[aead2.NonceSize():], aad); err == nil {
		t.Fatal("مفتاح غريب قدر يفك النتيجة")
	}
}

// رمز الموضوع: ١٣ حرف، عشوائي، ومش مشتق من معرّف الجهاز.
func TestTopicSuffixRandomAndShort(t *testing.T) {
	a, err := newChanSuffix()
	if err != nil {
		t.Fatalf("توليد الرمز: %v", err)
	}
	b, _ := newChanSuffix()
	if len(a) != 13 {
		t.Fatalf("طول الرمز %d مش ١٣", len(a))
	}
	if a == b {
		t.Fatal("رمزين متساويين")
	}
	if strings.Contains(a, deviceID()[:4]) || strings.Contains(deviceID(), a) {
		t.Fatal("الرمز مشتق من معرّف الجهاز")
	}
	if hex.EncodeToString([]byte(a)) == a {
		t.Fatal("الرمز مش base32")
	}
}

// ملف الهوية بيتخزن ٠٦٠٠ ومفيهوش أي مفتاح خاص.
func TestIdentityFileHasNoPrivateKey(t *testing.T) {
	if err := saveChanID(chanIdentity{Suffix: "testsuffix02", Pub: "cHVibGlj"}); err != nil {
		t.Fatalf("حفظ الهوية: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(chanIDPath()) })
	st, err := os.Stat(filepath.Join(dataDirPath(), "channel-id.json"))
	if err != nil {
		t.Fatalf("الملف مش موجود: %v", err)
	}
	if st.Mode().Perm()&0o077 != 0 {
		t.Fatalf("صلاحيات الملف %v مفتوحة", st.Mode().Perm())
	}
	b, _ := os.ReadFile(chanIDPath())
	for _, bad := range []string{"priv", "seed", "secret"} {
		if strings.Contains(strings.ToLower(string(b)), bad) {
			t.Fatalf("الملف فيه حقل %q", bad)
		}
	}
}

// ٥) توقيع سليم الطول لكنه بمفتاح مش بتاع أنيس (مزوّر): لازم يترفض.
// الاختبار ده موجود عشان يثبت إن فحص التوقيع نفسه شغال، مش بس وجود توقيع.
func TestForgedSignatureRejected(t *testing.T) {
	rt, _ := withChannel(t)
	_, forged, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("توليد مفتاح مزوّر: %v", err)
	}
	c := sign(t, mkCmd(t, strings.Repeat("34", 16), "ping", deviceID(), time.Now(), 5*time.Minute), forged)
	rt.body = feed(t, cmdLine(t, c))
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة رجّعت خطأ: %v", err)
	}
	if isSeen(c.ID) {
		t.Fatal("أمر بتوقيع مزوّر اتنفّذ")
	}
	if rt.count() != 0 {
		t.Fatal("اتبعتت نتيجة لأمر بتوقيع مزوّر")
	}
}
