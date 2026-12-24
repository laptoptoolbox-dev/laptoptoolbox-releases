package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func testSecret(t *testing.T) []byte {
	t.Helper()
	b := make([]byte, autoSecretLen)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

// الكود: بيتقري زي ما بيتكتب (شُرَط ومسافات وحروف صغيرة)، وأي كود تاني بيترفض.
func TestAutoCodeRoundTrip(t *testing.T) {
	secret := testSecret(t)
	code := autoCodeOf(secret)
	if !strings.HasPrefix(code, autoCodeHead+"-") {
		t.Fatalf("بادئة الكود غلط: %q", code)
	}
	got, err := autoParseCode(code)
	if err != nil || !bytesEqual(got, secret) {
		t.Fatalf("الكود ما رجعش نفس السر: %v", err)
	}
	got2, err := autoParseCode(strings.ToLower(strings.ReplaceAll(code, "-", " ")))
	if err != nil || !bytesEqual(got2, secret) {
		t.Fatalf("الكود بحروف صغيرة ومسافات ما اقراش: %v", err)
	}
	for _, bad := range []string{"", "LTB1-", "LTB1-AAAA-BBBB", "كود-غلط", code[:len(code)-2]} {
		if _, err := autoParseCode(bad); err == nil {
			t.Fatalf("كود غير صالح اتقبل: %q", bad)
		}
	}
}

// التلات قيم مشتقة من نفس السر ومختلفة عن بعضها، وبتتغير كلها لما السر يتغير.
func TestAutoDerivedValuesDiffer(t *testing.T) {
	a := testSecret(t)
	b := testSecret(t)
	ta, _ := autoTopicOf(a)
	tb, _ := autoTopicOf(b)
	if ta == tb || !isHexToken(ta, 32) {
		t.Fatalf("موضوعين مش مستقلين: %q %q", ta, tb)
	}
	ka, _ := autoEncKeyOf(a)
	kb, _ := autoEncKeyOf(b)
	if bytesEqual(ka, kb) || len(ka) != 32 {
		t.Fatal("مفتاح التشفير مش مستقل أو طوله غلط")
	}
	sa, _ := autoSignKeyOf(a)
	sb, _ := autoSignKeyOf(b)
	if bytesEqual(sa, sb) || len(sa) != 64 {
		t.Fatal("مفتاح التوقيع مش مستقل أو طوله غلط")
	}
	if strings.Contains(ta, string(a)) {
		t.Fatal("الموضوع فيه السر نفسه")
	}
}

// التشفير والتوقيع: نفس السر بيقرا، وأي تغيير في الرسالة بيفشل.
func TestAutoSealOpenRoundTrip(t *testing.T) {
	secret := testSecret(t)
	at := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	plain := "تقرير تجريبي\nالقرص C: 237 جيجا، فاضي 19"
	raw, err := autoSealReport(secret, 7, at, plain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "تقرير تجريبي") {
		t.Fatal("النص الصريح ظاهر في الرسالة المشفّرة")
	}
	serial, gotAt, got, err := autoOpenReport(secret, raw)
	if err != nil {
		t.Fatalf("الفك فشل: %v", err)
	}
	if serial != 7 || !gotAt.Equal(at) || got != plain {
		t.Fatalf("اللي رجع مش اللي اتبعت: %d %v %q", serial, gotAt, got)
	}
	// سر تاني (جهاز تاني أو كود قديم بعد إعادة الاقتران) مش بيفك.
	if _, _, _, err := autoOpenReport(testSecret(t), raw); err == nil {
		t.Fatal("رسالة اتقرت بسر تاني")
	}
}

// الرقم التسلسلي والوقت جوه التوقيع: تغيير أي واحد منهم بيفشل التحقق.
func TestAutoSerialInsideSignature(t *testing.T) {
	secret := testSecret(t)
	at := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	raw, err := autoSealReport(secret, 3, at, "نص")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(e *autoEnvelope){
		"serial": func(e *autoEnvelope) { e.Serial = 4 },
		"at":     func(e *autoEnvelope) { e.At = "2026-12-10T09:00:00Z" },
		"ct":     func(e *autoEnvelope) { e.CT = e.CT[:len(e.CT)-4] + "AAAA" },
		"pub":    func(e *autoEnvelope) { e.Pub = base64.StdEncoding.EncodeToString(make([]byte, 32)) },
	}
	for name, mut := range cases {
		var env autoEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatal(err)
		}
		mut(&env)
		b, _ := json.Marshal(env)
		if _, _, _, err := autoOpenReport(secret, b); err == nil {
			t.Fatalf("تغيير %s عدّى من غير ما يترفض", name)
		}
	}
}

// من غير توقيع = مزوّر: بيترفض قبل أي فك تشفير.
func TestAutoUnsignedRejected(t *testing.T) {
	secret := testSecret(t)
	raw, err := autoSealReport(secret, 1, time.Now(), "نص")
	if err != nil {
		t.Fatal(err)
	}
	var env autoEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	env.Sig = ""
	b, _ := json.Marshal(env)
	if _, _, _, err := autoOpenReport(secret, b); err == nil {
		t.Fatal("رسالة من غير توقيع اتقبلت")
	}
	env.Sig = base64.StdEncoding.EncodeToString(make([]byte, 64))
	b, _ = json.Marshal(env)
	if _, _, _, err := autoOpenReport(secret, b); err == nil {
		t.Fatal("رسالة بتوقيع أصفار اتقبلت")
	}
}

// التنضيف: الموضوع والكود والمفاتيح بيتشالوا من أي نص قبل ما يتسجل.
func TestScrubDerivedRemovesSecrets(t *testing.T) {
	secret := testSecret(t)
	topic, _ := autoTopicOf(secret)
	code := autoCodeOf(secret)
	key, _ := autoEncKeyOf(secret)
	in := "post https://ntfy.sh/" + topic + ": dial error، كود " + code + " مفتاح " + base64.StdEncoding.EncodeToString(key)
	out := scrubDerived(in, secret)
	for _, bad := range []string{topic, code, base64.StdEncoding.EncodeToString(key)} {
		if strings.Contains(out, bad) {
			t.Fatalf("التنضيف ساب قيمة مشتقة: %q", out)
		}
	}
	if !strings.Contains(out, "dial error") {
		t.Fatalf("التنضيف مسح الرسالة نفسها: %q", out)
	}
	// شبكة أمان: موضوع hex في مسار URL بيتمسح حتى لو السر مش معروف.
	raw := "Post \"https://ntfy.sh/0123456789abcdef0123456789abcdef\": timeout"
	if got := scrubDerived(raw, nil); strings.Contains(got, "0123456789abcdef0123456789abcdef") {
		t.Fatalf("موضوع hex عدّى التنضيف: %q", got)
	}
}

// الموعد اليومي: الساعة ٩، ولو الوقت عدّاها يبقى بكرة.
func TestNextAutoRun(t *testing.T) {
	loc := time.Local
	morning := time.Date(2026, 12, 9, 7, 30, 0, 0, loc)
	if got := nextAutoRun(morning); !got.Equal(time.Date(2026, 12, 9, autoReportHour, 0, 0, 0, loc)) {
		t.Fatalf("موعد الصبح غلط: %v", got)
	}
	evening := time.Date(2026, 12, 9, 21, 0, 0, 0, loc)
	if got := nextAutoRun(evening); !got.Equal(time.Date(2026, 12, 10, autoReportHour, 0, 0, 0, loc)) {
		t.Fatalf("موعد بالليل غلط: %v", got)
	}
	exact := time.Date(2026, 12, 9, autoReportHour, 0, 0, 0, loc)
	if got := nextAutoRun(exact); !got.Equal(exact.AddDate(0, 0, 1)) {
		t.Fatalf("عند الموعد بالظبط لازم يبقى بكرة: %v", got)
	}
}

// الحالة اللي بتروح للواجهة: مفيش موضوع ولا مفاتيح، والكود بيظهر مرة واحدة بس.
func TestAutoStatusHidesSecrets(t *testing.T) {
	withDataDir(t)
	// 1.4.39: التقرير مقفول افتراضيًا، والسر بيتولّد بعد الموافقة بس.
	if err := setAutoReportEnabled(true); err != nil {
		t.Fatal(err)
	}
	st := autoStatusJSON()
	code, _ := st["code"].(string)
	if code == "" {
		t.Fatal("الكود مش ظاهر أول مرة")
	}
	for _, k := range []string{"topic", "key", "secret", "sig"} {
		if _, ok := st[k]; ok {
			t.Fatalf("الحالة فيها حقل %q", k)
		}
	}
	if _, err := autoParseCode(code); err != nil {
		t.Fatalf("الكود الظاهر مش صالح: %v", err)
	}
	// بعد ما المستخدم يشوفه، الرد مبقاش فيه كود خالص.
	settings, _ := readAutoSettings()
	settings.CodeShown = true
	if err := saveAutoSettings(settings); err != nil {
		t.Fatal(err)
	}
	st2 := autoStatusJSON()
	if _, ok := st2["code"]; ok {
		t.Fatal("الكود فضل ظاهر بعد ما اتشاف")
	}
	secret, _ := autoSecret()
	topic, _ := autoTopicOf(secret)
	b, _ := json.Marshal(st2)
	if strings.Contains(string(b), topic) || strings.Contains(string(b), code) {
		t.Fatal("الحالة فيها موضوع أو كود")
	}
}

// TestEmitSample: بيولّد رسالة حقيقية بنفس السر لتجربة القارئ (Node) عليها.
// بيشتغل بس لما LTB_EMIT=1، ومش بيدخل ضمن الاختبارات العادية.
func TestEmitSample(t *testing.T) {
	if os.Getenv("LTB_EMIT") != "1" {
		t.Skip("للتشغيل اليدوي: LTB_EMIT=1 go test -run TestEmitSample")
	}
	secret := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	at := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	plain := buildAutoReport(autoFacts{
		At:     at,
		Disks:  []autoDisk{{Letter: "C:", Total: 237, Free: 19}},
		Probes: []autoProbe{{Name: "قايمة الأقراص", OK: true}},
	})
	raw, err := autoSealReport(secret, 42, at, plain)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("/tmp/sample-env.json", raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("/tmp/sample-code.txt", []byte(autoCodeOf(secret)), 0o644); err != nil {
		t.Fatal(err)
	}
	// رسالتين بترتيب معكوس (الأحدث الأول) لاختبار ترتيب القارئ.
	older, err := autoSealReport(secret, 41, at.Add(-24*time.Hour), plain)
	if err != nil {
		t.Fatal(err)
	}
	two := "[" + string(raw) + "," + string(older) + "]"
	if err := os.WriteFile("/tmp/sample-two.json", []byte(two), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("code=%s", autoCodeOf(secret))
}
