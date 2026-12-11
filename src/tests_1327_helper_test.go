package main

// جلسة المساعدة المرفوعة: أي أمر لازم يكون موقّع ومحدود الوقت ومستخدم مرة
// واحدة، والجلسة تقفل لوحدها بعد ١٠ دقايق من غير شغل.

import (
	"testing"
	"time"
)

func TestHelperCmdMustBeSigned(t *testing.T) {
	key := []byte("test-key-0123456789")
	now := time.Now()
	n, _ := newHelperNonce()
	c := signHelperCmd(key, "wintemp", now, n)
	if err := verifyHelperCmd(key, c, now, nil); err != nil {
		t.Fatalf("أمر موقّع صح اترفض: %v", err)
	}
	// تعديل البند بعد التوقيع = رفض.
	bad := c
	bad.Item = "recycle"
	if err := verifyHelperCmd(key, bad, now, nil); err == nil {
		t.Fatal("أمر متعدّل بعد التوقيع اتقبل")
	}
	// مفتاح غلط = رفض.
	if err := verifyHelperCmd([]byte("other-key"), c, now, nil); err == nil {
		t.Fatal("أمر بمفتاح غلط اتقبل")
	}
	// من غير معرّف = رفض.
	noNonce := c
	noNonce.Nonce = ""
	if err := verifyHelperCmd(key, noNonce, now, nil); err == nil {
		t.Fatal("أمر من غير معرّف اتقبل")
	}
}

func TestHelperCmdExpiresAndReplays(t *testing.T) {
	key := []byte("k")
	now := time.Now()
	n, _ := newHelperNonce()
	c := signHelperCmd(key, "wintemp", now, n)
	// بعد المهلة = رفض.
	if err := verifyHelperCmd(key, c, now.Add(helperTTL+time.Second), nil); err == nil {
		t.Fatal("أمر قديم اتقبل")
	}
	// نفس الأمر مرتين = رفض في المرة التانية.
	seen := map[string]bool{}
	once := func(nonce string) bool {
		if seen[nonce] {
			return true
		}
		seen[nonce] = true
		return false
	}
	if err := verifyHelperCmd(key, c, now, once); err != nil {
		t.Fatalf("أول استخدام اترفض: %v", err)
	}
	if err := verifyHelperCmd(key, c, now, once); err == nil {
		t.Fatal("إعادة استخدام نفس الأمر اتقبلت")
	}
}

func TestHelperCmdOnlyKnownItems(t *testing.T) {
	key := []byte("k")
	now := time.Now()
	n, _ := newHelperNonce()
	c := signHelperCmd(key, "not_an_item", now, n)
	if err := verifyHelperCmd(key, c, now, nil); err == nil {
		t.Fatal("بند مش من القائمة اتقبل")
	}
}

func TestHelperSessionClosesItself(t *testing.T) {
	now := time.Now()
	h, err := newHelperSession(now)
	if err != nil {
		t.Fatalf("إنشاء الجلسة: %v", err)
	}
	if h.Expired(now.Add(9*time.Minute), false) {
		t.Fatal("الجلسة قفلت قبل ١٠ دقايق")
	}
	if !h.Expired(now.Add(helperIdle+time.Second), false) {
		t.Fatal("الجلسة ماقفلتش بعد ١٠ دقايق من غير شغل")
	}
	// شغل جديد بيأجّل القفل.
	h.Touch(now.Add(9 * time.Minute))
	if h.Expired(now.Add(15*time.Minute), false) {
		t.Fatal("الشغل ماأجّلش القفل")
	}
	if h.Remaining(now.Add(15*time.Minute)) <= 0 {
		t.Fatal("الوقت الفاضل مش محسوب")
	}
	// جلسة اتفتحت لبند واحد: تقفل بعد ما البند يخلص.
	h2, _ := newHelperSession(now)
	h2.Touch(now.Add(time.Minute))
	if !h2.Expired(now.Add(2*time.Minute), true) {
		t.Fatal("جلسة بند واحد ماقفلتش بعد البند")
	}
	// التوكن: مطابقة تامة بس.
	h3, _ := newHelperSession(now)
	if !h3.tokenOK(h3.Token) {
		t.Fatal("التوكن الصحيح اترفض")
	}
	if h3.tokenOK(h3.Token + "x") {
		t.Fatal("توكن غلط اتقبل")
	}
}
