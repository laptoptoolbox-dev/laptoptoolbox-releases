package main

// تقرير تليجرام (1.3.39): المسار التاني لإرسال التقرير اليومي.
//
// قرار المالك: التقرير اليومي على تليجرام نص عادي، وntfy يفضل مسار مشفّر
// كخطة بديلة لو تليجرام فشل.
//
// قواعد ثابتة هنا:
//   - التوكن سر. مش بيتكتب في اللوج، ومش بيرجع في أي رد للواجهة، ومش بيظهر
//     في أي رسالة خطأ. أي نص جاي من تليجرام أو من الشبكة بيعدي على tgSafeErr
//     قبل ما يتخزن أو يتعرض.
//   - التوكن على القرص مشفّر (ChaCha20-Poly1305) بمفتاح مشتق من سر الجهاز
//     (autoSecret) بـHKDF، بملف 0600 وكتابة ذرّية.
//   - المحتوى هو نفس نص التقرير المنقّى (buildAutoReport) بالحرف. مفيش أي حقل
//     زيادة بيتحط في الطلب.

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
)

const (
	tgTokenFile = "telegram-token.bin"
	tgAAD       = "ltb-tg-token-v1"
	tgMaxText   = 4096 // حد تليجرام للرسالة الواحدة
	tgErrMax    = 200
)

// telegramBase: العنوان الأساسي. متغيّر عشان الاختبارات تحط سيرفر وهمي مكانه،
// زي ntfyBase في القناة. مش بيتغير من أي إعداد ولا من أي طلب شبكة.
var telegramBase = "https://api.telegram.org"

func tgTokenPath() string { return filepath.Join(dataDirPath(), tgTokenFile) }

// tgKey: مفتاح تشفير التوكن، مشتق من سر الجهاز. إعادة الاقتران بتغيّر السر،
// فالتوكن المحفوظ بيبقى غير مقروء وساعتها الواجهة بتطلب لصقه تاني.
func tgKey() ([]byte, error) {
	secret, err := autoSecret()
	if err != nil {
		return nil, errors.New("مش قادر أقرا سر الجهاز")
	}
	return autoDerive(secret, "tg-token", 32)
}

// tgCheckToken: فحص شكلي فقط، مش اتصال. توكن تليجرام فيه نقطتين وشكل محدد.
func tgCheckToken(tok string) error {
	if strings.ContainsAny(tok, " \t\r\n") {
		return errors.New("التوكن فيه مسافة، اتأكد إنك نسخته كامل زي ما هو")
	}
	if !strings.Contains(tok, ":") || len(tok) < 20 || len(tok) > 120 {
		return errors.New("التوكن مش بالشكل المتوقع (بيبقى أرقام ونقطتين وحروف)")
	}
	return nil
}

// tgCheckChat: معرّف المحادثة أرقام، وبيقبل سالب في الجروبات.
func tgCheckChat(chat string) error {
	c := strings.TrimSpace(chat)
	if c == "" {
		return errors.New("معرّف المحادثة فاضي")
	}
	if strings.HasPrefix(c, "-") {
		c = c[1:]
	}
	if c == "" || len(c) > 20 {
		return errors.New("معرّف المحادثة لازم يكون أرقام")
	}
	for _, r := range c {
		if r < '0' || r > '9' {
			return errors.New("معرّف المحادثة لازم يكون أرقام")
		}
	}
	return nil
}

// saveTGToken: تشفير وكتابة ذرّية بصلاحية 0600.
func saveTGToken(tok string) error {
	tok = strings.TrimSpace(tok)
	if err := tgCheckToken(tok); err != nil {
		return err
	}
	key, err := tgKey()
	if err != nil {
		return err
	}
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return errors.New("مش قادر أجهّز التشفير")
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return errors.New("مش قادر أولّد رقم عشوائي")
	}
	sealed := aead.Seal(nonce, nonce, []byte(tok), []byte(tgAAD))
	if err := os.MkdirAll(dataDirPath(), 0o755); err != nil {
		return errors.New("مش قادر أجهّز مجلد البيانات")
	}
	tmp := tgTokenPath() + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return errors.New("مش قادر أحفظ التوكن")
	}
	return os.Rename(tmp, tgTokenPath())
}

// loadTGToken: بيرجّع "" وnil لو مفيش توكن محفوظ.
func loadTGToken() (string, error) {
	b, err := os.ReadFile(tgTokenPath())
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", errors.New("مش قادر أقرا توكن تليجرام")
	}
	key, err := tgKey()
	if err != nil {
		return "", err
	}
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return "", errors.New("مش قادر أجهّز التشفير")
	}
	if len(b) <= aead.NonceSize() {
		return "", errors.New("ملف توكن تليجرام تالف")
	}
	plain, err := aead.Open(nil, b[:aead.NonceSize()], b[aead.NonceSize():], []byte(tgAAD))
	if err != nil {
		return "", errors.New("التوكن المحفوظ مش مقروء على الجهاز ده. الصقه تاني.")
	}
	return string(plain), nil
}

func hasTGToken() bool {
	t, err := loadTGToken()
	return err == nil && strings.TrimSpace(t) != ""
}

// tgSafeErr: أي نص جاي من الشبكة أو من تليجرام بيتنقّى من التوكن ومن أي توكن
// بالشكل ده قبل أي عرض أو تخزين. كمان بيقصّ الطول.
var tgBotRe = regexp.MustCompile(`bot[0-9]+:[A-Za-z0-9_-]+`)

func tgSafeErr(s string, tok string) string {
	if t := strings.TrimSpace(tok); t != "" {
		s = strings.ReplaceAll(s, t, "[محجوب]")
	}
	s = tgBotRe.ReplaceAllString(s, "bot[محجوب]")
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > tgErrMax {
		s = s[:tgErrMax] + "…"
	}
	return s
}

// tgTruncate: حد تليجرام ٤٠٩٦ حرف. التقرير الحالي أقصر من كده بكتير، بس لو
// زاد بنقص ونقول إنه اتقص بدل ما الطلب يترفض كله.
func tgTruncate(text string) (string, bool) {
	r := []rune(text)
	if len(r) <= tgMaxText {
		return text, false
	}
	cut := string(r[:tgMaxText-20]) + "\n… (اتقص)"
	return cut, true
}

// postTelegramReport: بيبعت نص التقرير زي ما هو، نص عادي.
// مفيش أي حقل تاني في الطلب غير chat_id والنص ومنع معاينة الروابط.
func postTelegramReport(tok, chat, text string) error {
	tok = strings.TrimSpace(tok)
	chat = strings.TrimSpace(chat)
	if err := tgCheckToken(tok); err != nil {
		return err
	}
	if err := tgCheckChat(chat); err != nil {
		return err
	}
	body, _ := tgTruncate(text)
	form := url.Values{}
	form.Set("chat_id", chat)
	form.Set("text", body)
	form.Set("disable_web_page_preview", "true")
	req, err := http.NewRequest("POST", telegramBase+"/bot"+tok+"/sendMessage", strings.NewReader(form.Encode()))
	if err != nil {
		return errors.New("مش قادر أجهّز طلب تليجرام")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := channelHTTPClient().Do(req)
	if err != nil {
		// مش بنرجّع الخطأ الأصلي: جواه العنوان الكامل، والعنوان فيه التوكن.
		return errors.New("تعذّر الوصول لتليجرام: " + tgSafeErr(err.Error(), tok))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	var r struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(raw, &r)
	if resp.StatusCode >= 300 {
		d := r.Description
		if d == "" {
			d = string(raw)
		}
		return fmt.Errorf("تليجرام رجع %d: %s", resp.StatusCode, tgSafeErr(d, tok))
	}
	if !r.OK {
		d := r.Description
		if d == "" {
			d = "رد غير مفهوم"
		}
		return fmt.Errorf("تليجرام رفض الرسالة: %s", tgSafeErr(d, tok))
	}
	return nil
}

// tgStatus: اللي الواجهة محتاجاه. مفيش توكن في الرد إطلاقًا.
func tgStatus() (on bool, chat string, ready bool, why string) {
	st, err := readAutoSettings()
	if err != nil {
		return false, "", false, "مش قادر أقرا إعدادات التقرير"
	}
	if _, terr := loadTGToken(); terr != nil {
		return st.TelegramOn, st.TelegramChat, false, terr.Error()
	}
	return st.TelegramOn, st.TelegramChat, hasTGToken(), ""
}

// tgGetMe: بيختبر التوكن نفسه بس — مفيش أي رسالة بتتبعت.
// بيرجّع اسم البوت (مش سر) عشان المستخدم يشوف إن التوكن بتاع البوت الصح.
func tgGetMe(tok string) (string, error) {
	tok = strings.TrimSpace(tok)
	if err := tgCheckToken(tok); err != nil {
		return "", err
	}
	req, err := http.NewRequest("GET", telegramBase+"/bot"+tok+"/getMe", nil)
	if err != nil {
		return "", errors.New("مش قادر أجهّز طلب الفحص")
	}
	resp, err := channelHTTPClient().Do(req)
	if err != nil {
		// الخطأ الأصلي فيه العنوان كامل بالتوكن، فمش بنمرّره.
		return "", errors.New("تعذّر الوصول لتليجرام: " + tgSafeErr(err.Error(), tok))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	var r struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Result      struct {
			Username  string `json:"username"`
			FirstName string `json:"first_name"`
		} `json:"result"`
	}
	_ = json.Unmarshal(raw, &r)
	if resp.StatusCode >= 300 || !r.OK {
		d := r.Description
		if d == "" {
			d = "رد غير مفهوم من تليجرام"
		}
		return "", fmt.Errorf("تليجرام رفض التوكن (%d): %s", resp.StatusCode, tgSafeErr(d, tok))
	}
	name := strings.TrimSpace(r.Result.Username)
	if name == "" {
		name = strings.TrimSpace(r.Result.FirstName)
	}
	if name == "" {
		name = "بوت من غير اسم"
	}
	return name, nil
}
