package main

// جلسة المساعدة المرفوعة (1.3.27): عملية مرفوعة واحدة بتخدم البنود اللي
// محتاجة مدير، واللوحة نفسها بتفضل غير مرفوعة.
//
// الأمان هنا مش شكلي: كل أمر بيتبعت للجلسة موقّع بمفتاح محلي (نفس مفتاح البند
// المعلّق)، وليه مهلة قصيرة، ومعرّف استخدام مرة واحدة. أي أمر مش موقّع أو قديم
// أو مكرر بيترفض قبل أي تنفيذ.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

// helperTTL: أقصى عمر للأمر الموقّع. الأمر بيمثل ضغطة مستخدم حالية، فمش معقول
// يفضل صالح دقيقة كاملة لو اتسرب.
const helperTTL = 60 * time.Second

// helperIdle: الجلسة بتقفل لوحدها بعد المدة دي من غير شغل.
const helperIdle = 10 * time.Minute

// helperCmd: أمر تنفيذ بند واحد في الجلسة المرفوعة.
type helperCmd struct {
	Item  string `json:"item"`
	At    int64  `json:"at"`
	Nonce string `json:"nonce"`
	Sig   string `json:"sig"`
}

// helperSig: توقيع HMAC-SHA256 على (البند + الوقت + المعرّف). النص اللي بيتوقّع
// ثابت الشكل عشان مفيش لبس في الحدود بين الحقول.
func helperSig(key []byte, item string, at int64, nonce string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("ltb-helper-v1\n" + item + "\n" + strconv.FormatInt(at, 10) + "\n" + nonce))
	return hex.EncodeToString(m.Sum(nil))
}

// newHelperNonce: معرّف عشوائي لكل أمر.
func newHelperNonce() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// signHelperCmd: بيوقّع أمر تنفيذ بند.
func signHelperCmd(key []byte, item string, now time.Time, nonce string) helperCmd {
	at := now.Unix()
	return helperCmd{Item: item, At: at, Nonce: nonce, Sig: helperSig(key, item, at, nonce)}
}

// helperThreatPrefix: نوع أمر «إزالة تهديد» (1.3.29). رقم التهديد جزء من النص
// الموقّع، فأي تغيير في الرقم بعد التوقيع = رفض الأمر قبل أي تنفيذ.
const helperThreatPrefix = "threat:"

// helperThreatItem: صياغة أمر إزالة تهديد برقمه.
func helperThreatItem(id int64) string {
	return helperThreatPrefix + strconv.FormatInt(id, 10)
}

// parseHelperItem: بيفصل الأمر لنوعه ورقمه. قائمة الأنواع ثابتة: بنود التنظيف
// المعروفة، أو إزالة تهديد برقم صحيح موجب. أي حاجة تانية مرفوضة.
func parseHelperItem(item string) (kind string, id int64, ok bool) {
	if strings.HasPrefix(item, helperThreatPrefix) {
		rest := item[len(helperThreatPrefix):]
		if rest == "" || len(rest) > 18 {
			return "", 0, false
		}
		for i := 0; i < len(rest); i++ {
			if rest[i] < '0' || rest[i] > '9' {
				return "", 0, false
			}
		}
		n, err := strconv.ParseInt(rest, 10, 64)
		if err != nil || n <= 0 {
			return "", 0, false
		}
		return "threat", n, true
	}
	if _, found := findItem(item); found {
		return "clean", 0, true
	}
	return "", 0, false
}

// errHelperCmd: أسباب الرفض بالعربي، عشان تتسجل وتتعرض من غير لبس.
var (
	errHelperSig    = errors.New("أمر الجلسة المرفوعة مش موقّع صح، فاترفض قبل أي تنفيذ")
	errHelperStale  = errors.New("أمر الجلسة المرفوعة قديم، فاترفض قبل أي تنفيذ")
	errHelperItem   = errors.New("البند المطلوب مش من قائمة البنود الثابتة")
	errHelperNonce  = errors.New("أمر الجلسة المرفوعة مفيهوش معرّف، فاترفض")
	errHelperReplay = errors.New("أمر الجلسة المرفوعة اتنفّذ قبل كده، فاترفض")
)

// verifyHelperCmd: بيتحقق من الأمر قبل التنفيذ. مفيش أي تنفيذ لو رجع خطأ.
func verifyHelperCmd(key []byte, c helperCmd, now time.Time, seen func(nonce string) bool) error {
	if c.Nonce == "" {
		return errHelperNonce
	}
	want := helperSig(key, c.Item, c.At, c.Nonce)
	if subtle.ConstantTimeCompare([]byte(want), []byte(c.Sig)) != 1 {
		return errHelperSig
	}
	if d := now.Sub(time.Unix(c.At, 0)); d > helperTTL || d < -helperTTL {
		return errHelperStale
	}
	if _, _, ok := parseHelperItem(c.Item); !ok {
		return errHelperItem
	}
	if seen != nil && seen(c.Nonce) {
		return errHelperReplay
	}
	return nil
}

// helperSession: حالة الجلسة المرفوعة على مستوى الوقت.
type helperSession struct {
	Token    string
	Started  time.Time
	LastWork time.Time
	Items    int
}

// newHelperSession: جلسة جديدة بتوكن عشوائي.
func newHelperSession(now time.Time) (*helperSession, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return &helperSession{Token: base64.RawURLEncoding.EncodeToString(b), Started: now, LastWork: now}, nil
}

// Touch: بيتنادى بعد أي شغل فعلي — بيأجّل القفل.
func (h *helperSession) Touch(now time.Time) {
	h.LastWork = now
	h.Items++
}

// Expired: هل الجلسة لازم تقفل؟ بعد ١٠ دقايق من غير شغل، أو بعد ما البند
// الوحيد اللي اتفتحت مخصوص له يخلص (singleItem).
func (h *helperSession) Expired(now time.Time, singleItem bool) bool {
	if singleItem && h.Items >= 1 {
		return true
	}
	return now.Sub(h.LastWork) >= helperIdle
}

// Remaining: كام دقيقة فاضلة قبل القفل التلقائي — للعرض على الشاشة.
func (h *helperSession) Remaining(now time.Time) time.Duration {
	d := helperIdle - now.Sub(h.LastWork)
	if d < 0 {
		return 0
	}
	return d
}

// tokenOK: مقارنة التوكن بزمن ثابت.
func (h *helperSession) tokenOK(got string) bool {
	return subtle.ConstantTimeCompare([]byte(h.Token), []byte(got)) == 1
}
