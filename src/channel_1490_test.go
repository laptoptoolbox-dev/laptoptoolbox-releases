package main

// 1.4.90 — القناة ماتسكتش أبدًا: لو رمز الموضوع أو مفتاح التحقق ناقص، الحالة
// على الشاشة تقول الناقص بالنص، والحارس يصلّحه بدل ما يستنى.
// (السبب: سكوت طويل على جهاز سبكي بعد التحديث، من غير أي إشارة.)

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"
)

func TestChannelStateLineSaysTopicMissing(t *testing.T) {
	resetChannelState(t)
	_ = saveChanID(chanIdentity{})
	line := channelStateLine(time.Now())
	if !strings.Contains(line, "رمز الموضوع") {
		t.Fatalf("الحالة لازم تقول إن رمز الموضوع ناقص: %q", line)
	}
}

func TestChannelStateLineSaysKeyMissing(t *testing.T) {
	resetChannelState(t)
	oldPub := chanPubTest
	t.Cleanup(func() { chanPubTest = oldPub })
	chanPubTest = ""
	c := loadChanID()
	c.Pub = ""
	_ = saveChanID(c)
	line := channelStateLine(time.Now())
	if !strings.Contains(line, "مفتاح التحقق") {
		t.Fatalf("الحالة لازم تقول إن مفتاح التحقق ناقص: %q", line)
	}
}

func TestWatchdogHealsMissingTopic(t *testing.T) {
	resetChannelState(t)
	old := refreshChanKeysFn
	t.Cleanup(func() { refreshChanKeysFn = old })
	refreshChanKeysFn = func() error { return nil }
	_ = saveChanID(chanIdentity{})
	setChanRunning(t, false)
	if got := checkChannelWatchdog(time.Now()); !got {
		t.Fatal("الحارس مااتحركش ورمز الموضوع ناقص")
	}
	if chanTopic() == "" {
		t.Fatal("رمز الموضوع ماتولّدش")
	}
	stopChannel()
}

func TestWatchdogHealsMissingKey(t *testing.T) {
	resetChannelState(t)
	oldPub := chanPubTest
	t.Cleanup(func() { chanPubTest = oldPub })
	chanPubTest = ""
	c := loadChanID()
	c.Pub = ""
	_ = saveChanID(c)
	old := refreshChanKeysFn
	t.Cleanup(func() { refreshChanKeysFn = old })
	refreshChanKeysFn = func() error {
		pub, _, _ := ed25519.GenerateKey(rand.Reader)
		cc := loadChanID()
		cc.Pub = base64.StdEncoding.EncodeToString(pub)
		return saveChanID(cc)
	}
	setChanRunning(t, false)
	if got := checkChannelWatchdog(time.Now()); !got {
		t.Fatal("الحارس مااتحركش ومفتاح التحقق ناقص")
	}
	if chanPubKeyMissing() {
		t.Fatal("مفتاح التحقق ماتظبطش")
	}
	stopChannel()
}

func TestWatchdogSaysKeyStillMissing(t *testing.T) {
	resetChannelState(t)
	oldPub := chanPubTest
	t.Cleanup(func() { chanPubTest = oldPub })
	chanPubTest = ""
	c := loadChanID()
	c.Pub = ""
	_ = saveChanID(c)
	old := refreshChanKeysFn
	t.Cleanup(func() { refreshChanKeysFn = old })
	refreshChanKeysFn = func() error { return errString("المانيفست الموقّع مش فيه مفتاح قناة") }
	setChanRunning(t, false)
	if got := checkChannelWatchdog(time.Now()); got {
		t.Fatal("الحارس قال اتصلحت وهي ناقصة")
	}
	if !strings.Contains(channelStateLine(time.Now()), "مفتاح التحقق") {
		t.Fatalf("الحالة لازم تفضل تقول إن المفتاح ناقص: %q", channelStateLine(time.Now()))
	}
}

// بعد التحديث: السطر يقول إن القناة بعده ولسه بتجرّب، مش «مفيش نبضة» وخلاص.
func TestChannelStateLineSaysAfterUpdate(t *testing.T) {
	resetChannelState(t)
	writeAfterUpdateMarker("1.4.90")
	t.Cleanup(func() { _ = os.Remove(afterUpdatePath()) })
	line := channelStateLine(time.Now())
	if !strings.Contains(line, "بعد التحديث") {
		t.Fatalf("السطر لازم يقول إن الجهاز جاي من تحديث: %q", line)
	}
}

// وأول نبضة ناجحة بتقفل العلامة، فالسطر يرجع عادي.
func TestAfterUpdateMarkerClearedOnPulse(t *testing.T) {
	resetChannelState(t)
	writeAfterUpdateMarker("1.4.90")
	if afterUpdateVersion() == "" {
		t.Fatal("العلامة ماتكتبتش")
	}
	clearAfterUpdateMarker()
	if afterUpdateVersion() != "" {
		t.Fatal("العلامة لسه موجودة بعد أول نبضة")
	}
	if strings.Contains(channelStateLine(time.Now()), "بعد التحديث") {
		t.Fatalf("السطر لسه بيقول بعد التحديث: %q", channelStateLine(time.Now()))
	}
}
