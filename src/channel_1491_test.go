package main

// 1.4.91 — سبب سكوت الليلة: شرط مطابقة النسخة بالحرف كان بيرفض أي أمر
// جاي من نسخة مختلفة، في صمت. الشرط بقى على شكل النسخة بس، والأمان من
// التوقيع + معرّف الجهاز + الانتهاء + منع التكرار.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func signForTest(t *testing.T, c *command) {
	t.Helper()
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		t.Fatal(err)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	old := chanPubTest
	t.Cleanup(func() { chanPubTest = old })
	chanPubTest = base64.StdEncoding.EncodeToString(pub)
	c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(c.canonical())))
}

func baseCmd(ver string) *command {
	now := time.Now()
	return &command{
		ID:      strings.Repeat("a", 16),
		Cmd:     "facts",
		Dev:     deviceID(),
		Ver:     ver,
		Issued:  now.Format(time.RFC3339),
		Expires: now.Add(5 * time.Minute).Format(time.RFC3339),
	}
}

func TestVerifyCommandAcceptsOtherVersion(t *testing.T) {
	resetChannelState(t)
	c := baseCmd("1.4.89")
	signForTest(t, c)
	if err := verifyCommand(c, time.Now()); err != nil {
		t.Fatalf("أمر موقّع من نسخة 1.4.89 اترفض: %v", err)
	}
}

func TestVerifyCommandStillRejectsBadSignature(t *testing.T) {
	resetChannelState(t)
	c := baseCmd("1.4.89")
	signForTest(t, c)
	c.Cmd = "space"
	if err := verifyCommand(c, time.Now()); err == nil {
		t.Fatal("أمر متعدّل بعد التوقيع اتقبل")
	}
}

func TestVerifyCommandRejectsBadVersionString(t *testing.T) {
	resetChannelState(t)
	c := baseCmd("latest")
	signForTest(t, c)
	if err := verifyCommand(c, time.Now()); err == nil {
		t.Fatal("نسخة مش رقم اتقبلت")
	}
}

func TestReclaimVerifyIsReadOnly(t *testing.T) {
	if _, ok := allowedCmds["reclaim-verify"]; !ok {
		t.Fatal("reclaim-verify مش في الأوامر المسموحة")
	}
	if cmdNeedsApproval("reclaim-verify") {
		t.Fatal("reclaim-verify بيطلب موافقة وهو قراءة بس")
	}
}
