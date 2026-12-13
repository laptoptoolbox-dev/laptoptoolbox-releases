package main

// اقتران التقرير التلقائي (1.3.7).
//
// سر واحد بيتولّد على الجهاز من crypto/rand (١٦ بايت = ١٢٨ بت) وبيتخزن في
// ملف auto-secret.bin جوه مجلد بيانات البرنامج تحت بروفايل المستخدم، ومحمي
// بصلاحيات ويندوز زي أي ملف في البروفايل (مش 0600: وضع الملفات في ويندوز مش
// بيمنع قراءة ولا كتابة). منه بتشتق HKDF-SHA256 تلات قيم مستقلة،
// كل واحدة بـinfo مختلف، فمفيش قيمة بتتسرب من التانية:
//
//	"topic" → ١٦ بايت → موضوع ntfy (٣٢ حرف hex)
//	"enc"   → ٣٢ بايت → مفتاح تشفير ChaCha20-Poly1305
//	"sig"   → ٣٢ بايت → بذرة مفتاح توقيع ed25519
//
// الكود اللي بيتعرض مرة واحدة في الواجهة هو نفس السر بصيغة base32، وبيتبعت
// للقارئ بره البرنامج. اللي معاه الكود بيشتق نفس التلات قيم، فيقدر يقرا
// التقرير ويتحقق من توقيعه.
//
// مفيش أي قيمة مشتقة بتتكتب في السجل ولا في مخرجات التشخيص ولا في أي ملف بره
// ملفات بيانات البرنامج في بروفايل المستخدم، وأي نص خطأ بيتسجل بيعدي على
// scrubDerived الأول.

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const (
	autoSecretFile = "auto-secret.bin"
	autoSecretLen  = 16
	autoCodeHead   = "LTB1"
	autoEnvVersion = 1
	autoSigDomain  = "ltb-report-v1"
	autoHKDFSalt   = "ltb-auto-report-v1"
)

func autoSecretPath() string { return filepath.Join(dataDirPath(), autoSecretFile) }

// autoSecret: بيقرا السر الموجود، وبيولّد واحد جديد أول مرة بس.
// ملف تالف أو بطول غلط = خطأ، مش توليد صامت، عشان ما نغيّرش موضوع الجهاز من غير علم المستخدم.
func autoSecret() ([]byte, error) {
	b, err := os.ReadFile(autoSecretPath())
	if err == nil {
		if len(b) != autoSecretLen {
			return nil, errors.New("ملف سر الاقتران تالف")
		}
		return b, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	return newAutoSecret()
}

// newAutoSecret: سر جديد بيحل محل القديم. إعادة الاقتران بتغيّر الموضوع والمفاتيح كلها.
func newAutoSecret() ([]byte, error) {
	raw := make([]byte, autoSecretLen)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDirPath(), 0o755); err != nil {
		return nil, err
	}
	tmp := autoSecretPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, autoSecretPath()); err != nil {
		return nil, err
	}
	return raw, nil
}

func autoDerive(secret []byte, info string, n int) ([]byte, error) {
	r := hkdf.New(sha256.New, secret, []byte(autoHKDFSalt), []byte(info))
	out := make([]byte, n)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, err
	}
	return out, nil
}

// autoTopicOf: موضوع الجهاز. بيتغير لما السر يتغير.
func autoTopicOf(secret []byte) (string, error) {
	b, err := autoDerive(secret, "topic", 16)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func autoEncKeyOf(secret []byte) ([]byte, error) { return autoDerive(secret, "enc", 32) }

func autoSignKeyOf(secret []byte) (ed25519.PrivateKey, error) {
	seed, err := autoDerive(secret, "sig", ed25519.SeedSize)
	if err != nil {
		return nil, err
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// autoCodeOf: الكود اللي بيتعرض مرة واحدة. ٢٦ حرف base32 في مجموعات رباعية.
func autoCodeOf(secret []byte) string {
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
	parts := make([]string, 0, len(enc)/4+1)
	for i := 0; i < len(enc); i += 4 {
		end := i + 4
		if end > len(enc) {
			end = len(enc)
		}
		parts = append(parts, enc[i:end])
	}
	return autoCodeHead + "-" + strings.Join(parts, "-")
}

// autoParseCode: بيرجّع السر من الكود، مع تجاهل الشُرَط والمسافات وحالة الحروف.
func autoParseCode(code string) ([]byte, error) {
	s := strings.ToUpper(strings.TrimSpace(code))
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.TrimPrefix(s, autoCodeHead)
	b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
	if err != nil || len(b) != autoSecretLen {
		return nil, errors.New("كود الاقتران غير صالح")
	}
	return b, nil
}

// scrubDerived: بيمسح من أي نص أي قيمة مشتقة من السر (الموضوع، الكود، المفاتيح)
// قبل ما النص يتسجل أو يظهر في التشخيص. لو السر نفسه غير معروف، بيتمسح اللي يتعرف عليه.
func scrubDerived(s string, secret []byte) string {
	if s == "" {
		return s
	}
	if len(secret) == autoSecretLen {
		if t, err := autoTopicOf(secret); err == nil && t != "" {
			s = strings.ReplaceAll(s, t, "[محجوب]")
		}
		s = strings.ReplaceAll(s, autoCodeOf(secret), "[محجوب]")
		if k, err := autoEncKeyOf(secret); err == nil {
			s = strings.ReplaceAll(s, base64.StdEncoding.EncodeToString(k), "[محجوب]")
			s = strings.ReplaceAll(s, hex.EncodeToString(k), "[محجوب]")
		}
		if priv, err := autoSignKeyOf(secret); err == nil {
			s = strings.ReplaceAll(s, base64.StdEncoding.EncodeToString(priv), "[محجوب]")
			s = strings.ReplaceAll(s, base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)), "[محجوب]")
			s = strings.ReplaceAll(s, hex.EncodeToString(priv), "[محجوب]")
		}
		s = strings.ReplaceAll(s, hex.EncodeToString(secret), "[محجوب]")
	}
	// شبكة أمان: أي موضوع ntfy بالشكل اللي بنولّده، حتى لو السر مش متاح.
	if len(s) >= 32 {
		s = scrubHexTopics(s)
	}
	return s
}

// scrubHexTopics: بيمسح أي توكن ٣٢ حرف hex ملزوق في مسار URL، لأنه ممكن يكون موضوع.
func scrubHexTopics(s string) string {
	out := s
	for i := 0; i+32 <= len(out); i++ {
		seg := out[i : i+32]
		if !isHexToken(seg, 32) {
			continue
		}
		before := byte('/')
		if i > 0 {
			before = out[i-1]
		}
		after := byte(' ')
		if i+32 < len(out) {
			after = out[i+32]
		}
		if before == '/' && (after == ' ' || after == '/' || after == '?' || after == '"' || after == '\n') {
			out = out[:i] + "[محجوب]" + out[i+32:]
			i += len("[محجوب]") - 1
		}
	}
	return out
}

// autoEnvelope: اللي بيتبعت فعلًا على ntfy. مفيش نص صريح جواه.
type autoEnvelope struct {
	V      int    `json:"v"`
	Serial int64  `json:"serial"`
	At     string `json:"at"`
	Pub    string `json:"pub"`
	Sig    string `json:"sig"`
	CT     string `json:"ct"`
}

// autoAAD: الربط الإضافي للتشفير: النسخة والرقم التسلسلي والوقت والمفتاح العام.
// أي تغيير في أي واحد منهم بيفشل الفك.
func autoAAD(serial int64, at, pub string) []byte {
	return []byte(fmt.Sprintf("%s\n%d\n%s\n%s", autoSigDomain, serial, at, pub))
}

// autoSigInput: اللي بيتوقّع: نفس الربط + النص المشفّر. الرقم التسلسلي والوقت
// جوه التوقيع، فمفيش حد يقدر يعيد إرسال تقرير قديم أو يزوّر واحد.
func autoSigInput(serial int64, at, pub, ct string) []byte {
	return []byte(fmt.Sprintf("%s\n%d\n%s\n%s\n%s", autoSigDomain, serial, at, pub, ct))
}

// autoSealReport: بيشفّر نص التقرير ويوقّعه، وبيرجّع الـJSON اللي بيتبعت.
func autoSealReport(secret []byte, serial int64, at time.Time, plain string) ([]byte, error) {
	key, err := autoEncKeyOf(secret)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, err
	}
	priv, err := autoSignKeyOf(secret)
	if err != nil {
		return nil, err
	}
	pub := base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
	atS := at.UTC().Format(time.RFC3339)
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	sealed := aead.Seal(nonce, nonce, []byte(plain), autoAAD(serial, atS, pub))
	ct := base64.StdEncoding.EncodeToString(sealed)
	env := autoEnvelope{
		V:      autoEnvVersion,
		Serial: serial,
		At:     atS,
		Pub:    pub,
		CT:     ct,
		Sig:    base64.StdEncoding.EncodeToString(ed25519.Sign(priv, autoSigInput(serial, atS, pub, ct))),
	}
	return json.Marshal(env)
}

// autoOpenReport: الطرف التاني: بيتحقق من التوقيع الأول (أي تقرير من غير توقيع
// صحيح = مزوّر)، وبعدين بيفك التشفير. بيرجّع الرقم التسلسلي والوقت والنص.
func autoOpenReport(secret []byte, raw []byte) (serial int64, at time.Time, plain string, err error) {
	var env autoEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return 0, time.Time{}, "", errors.New("الرسالة مش JSON صالح")
	}
	if env.V != autoEnvVersion {
		return 0, time.Time{}, "", errors.New("نسخة رسالة غير معروفة")
	}
	pubB, err := base64.StdEncoding.DecodeString(env.Pub)
	if err != nil || len(pubB) != ed25519.PublicKeySize {
		return 0, time.Time{}, "", errors.New("المفتاح العام تالف")
	}
	priv, err := autoSignKeyOf(secret)
	if err != nil {
		return 0, time.Time{}, "", err
	}
	want := priv.Public().(ed25519.PublicKey)
	if !bytesEqual(pubB, want) {
		return 0, time.Time{}, "", errors.New("المفتاح العام مش مطابق للكود")
	}
	sigB, err := base64.StdEncoding.DecodeString(env.Sig)
	if err != nil || len(sigB) != ed25519.SignatureSize {
		return 0, time.Time{}, "", errors.New("توقيع تالف")
	}
	if !ed25519.Verify(want, autoSigInput(env.Serial, env.At, env.Pub, env.CT), sigB) {
		return 0, time.Time{}, "", errors.New("توقيع غير مطابق")
	}
	atT, err := time.Parse(time.RFC3339, env.At)
	if err != nil {
		return 0, time.Time{}, "", errors.New("وقت غير صالح")
	}
	key, err := autoEncKeyOf(secret)
	if err != nil {
		return 0, time.Time{}, "", err
	}
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return 0, time.Time{}, "", err
	}
	sealed, err := base64.StdEncoding.DecodeString(env.CT)
	if err != nil || len(sealed) < aead.NonceSize() {
		return 0, time.Time{}, "", errors.New("نص مشفّر تالف")
	}
	nonce, body := sealed[:aead.NonceSize()], sealed[aead.NonceSize():]
	open, err := aead.Open(nil, nonce, body, autoAAD(env.Serial, env.At, env.Pub))
	if err != nil {
		return 0, time.Time{}, "", errors.New("فك التشفير فشل")
	}
	return env.Serial, atT, string(open), nil
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var d byte
	for i := range a {
		d |= a[i] ^ b[i]
	}
	return d == 0
}
