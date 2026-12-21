package main

// 1.3.39 — تقرير تليجرام.
//
// الاختبارات دي بتمشي على نفس المسار اللي المستخدم بيمشي عليه:
//   - نفس دالة الإرسال اللي الزرار بيناديها (sendAutoReportOnce).
//   - نفس نقطة الـAPI اللي الواجهة بتستخدمها لحفظ التوكن.
//   - نفس ملفات البيانات على القرص (مجلد بيانات حقيقي مؤقت).
// السيرفر الوهمي بياخد مكان api.telegram.org، والباقي كله كود البرنامج.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testTGToken = "123456789:AAFakeTokenForTests_abcdefghijklmnop"

// tgSetup: مجلد بيانات مؤقت + سيرفر وهمي مكان تليجرام.
// بيرجّع الدالة اللي بتوقف السيرفر والطلبات اللي وصلت.
func tgSetup(t *testing.T) (*[]url.Values, func()) {
	t.Helper()
	dir := t.TempDir()
	oldDir := dataDirPath()
	setDataDir(dir)
	// 1.4.39: التقرير مقفول افتراضيًا — الاختبارات دي بتفعّله صريح.
	_, _, _ = autoState()
	if err := setAutoReportEnabled(true); err != nil {
		t.Fatal(err)
	}
	oldBase := telegramBase
	oldClient := channelHTTPClient()

	var mu sync.Mutex
	var got []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/sendMessage") {
			w.WriteHeader(404)
			return
		}
		_ = r.ParseForm()
		mu.Lock()
		got = append(got, r.PostForm)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	telegramBase = srv.URL
	setChannelClient(srv.Client())

	return &got, func() {
		srv.Close()
		setChannelClient(oldClient)
		telegramBase = oldBase
		setDataDir(oldDir)
	}
}

// ---------------------------------------------------------------- التوكن

// التوكن مش بيتكتب على القرص كنص، وبيتقري تاني زي ما هو.
func TestTGTokenSealedOnDisk(t *testing.T) {
	_, done := tgSetup(t)
	defer done()

	if err := saveTGToken(testTGToken); err != nil {
		t.Fatalf("حفظ التوكن فشل: %v", err)
	}
	raw, err := os.ReadFile(tgTokenPath())
	if err != nil {
		t.Fatalf("ملف التوكن مش موجود: %v", err)
	}
	if strings.Contains(string(raw), testTGToken) || strings.Contains(string(raw), "AAFakeTokenForTests") {
		t.Fatal("التوكن مكتوب على القرص كنص صريح")
	}
	if st, err := os.Stat(tgTokenPath()); err == nil {
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("صلاحية ملف التوكن %o مش 600", st.Mode().Perm())
		}
	}
	got, err := loadTGToken()
	if err != nil {
		t.Fatalf("قراءة التوكن فشلت: %v", err)
	}
	if got != testTGToken {
		t.Fatalf("التوكن اللي رجع مش هو المحفوظ")
	}
}

// التوكن المحفوظ بيتقفل لو سر الجهاز اتغير (إعادة اقتران)، ومش بيرجع نص خام.
func TestTGTokenUnreadableAfterSecretRotation(t *testing.T) {
	_, done := tgSetup(t)
	defer done()

	if err := saveTGToken(testTGToken); err != nil {
		t.Fatalf("حفظ التوكن فشل: %v", err)
	}
	if _, err := newAutoSecret(); err != nil {
		t.Fatalf("تدوير السر فشل: %v", err)
	}
	tok, err := loadTGToken()
	if err == nil {
		t.Fatalf("المفروض التوكن يبقى مش مقروء بعد تدوير السر، رجع %q", tok)
	}
	if strings.Contains(err.Error(), testTGToken) {
		t.Fatal("رسالة الخطأ فيها التوكن")
	}
}

// التوكن مش بيرجع في أي رد للواجهة.
func TestTGStatusNeverReturnsToken(t *testing.T) {
	_, done := tgSetup(t)
	defer done()

	if err := saveTGToken(testTGToken); err != nil {
		t.Fatalf("حفظ التوكن فشل: %v", err)
	}
	st, _ := readAutoSettings()
	st.TelegramChat = "555"
	st.TelegramOn = true
	if err := saveAutoSettings(st); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(autoStatusJSON())
	if strings.Contains(string(b), testTGToken) || strings.Contains(string(b), "AAFakeTokenForTests") {
		t.Fatalf("رد الحالة فيه التوكن: %s", string(b))
	}
	if !strings.Contains(string(b), `"tgReady":true`) {
		t.Fatalf("رد الحالة مش بيقول إن التوكن جاهز: %s", string(b))
	}
}

// ---------------------------------------------------------------- الإرسال

// نفس المسار اللي الزرار بيناديها: sendAutoReportOnce، والقناة تليجرام.
func TestSendGoesToTelegramWithScrubbedPlainText(t *testing.T) {
	got, done := tgSetup(t)
	defer done()

	if err := saveTGToken(testTGToken); err != nil {
		t.Fatalf("حفظ التوكن فشل: %v", err)
	}
	st, _ := readAutoSettings()
	st.TelegramChat = "555"
	st.TelegramOn = true
	if err := saveAutoSettings(st); err != nil {
		t.Fatal(err)
	}

	text, err := sendAutoReportOnce(time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("الإرسال فشل: %v", err)
	}
	if len(*got) != 1 {
		t.Fatalf("المفروض طلب واحد لتليجرام، وصل %d", len(*got))
	}
	form := (*got)[0]
	if form.Get("chat_id") != "555" {
		t.Fatalf("chat_id غلط: %q", form.Get("chat_id"))
	}
	if form.Get("text") != text {
		t.Fatalf("النص المبعوت مش هو نص التقرير بالحرف")
	}
	for _, bad := range []string{"DevUser", `C:\Users`, "AppData", "probe.ps1"} {
		if strings.Contains(form.Get("text"), bad) {
			t.Fatalf("النص المبعوت فيه بيانات ممنوعة %q", bad)
		}
	}
	// مفيش حقول زيادة غير المتفق عليها.
	for k := range form {
		switch k {
		case "chat_id", "text", "disable_web_page_preview":
		default:
			t.Fatalf("حقل مش متوقع في الطلب: %q", k)
		}
	}
	// الحالة اتحفظت على القناة الصح.
	st2, _ := readAutoSettings()
	if st2.LastChannel != "telegram" {
		t.Fatalf("آخر قناة متسجلة %q مش telegram", st2.LastChannel)
	}
	if st2.LastSent == "" {
		t.Fatal("وقت آخر إرسال مش متسجل")
	}
}

// لو تليجرام فشل، التقرير بيرجع على ntfy المشفّر، والفشل بيتسجل من غير توكن.
func TestTelegramFailureFallsBackToNtfy(t *testing.T) {
	dir := t.TempDir()
	oldDir := dataDirPath()
	setDataDir(dir)
	_, _, _ = autoState()
	if err := setAutoReportEnabled(true); err != nil {
		t.Fatal(err)
	}
	oldBase, oldNtfy, oldClient := telegramBase, ntfyBase, channelHTTPClient()
	defer func() {
		setChannelClient(oldClient)
		telegramBase, ntfyBase = oldBase, oldNtfy
		setDataDir(oldDir)
	}()

	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		// رد تليجرام الحقيقي بيرجّع الوصف من غير التوكن، بس بنحط التوكن هنا
		// عشان نتأكد إننا بننقّيه لو ظهر في أي رد.
		_, _ = w.Write([]byte(`{"ok":false,"description":"Unauthorized ` + testTGToken + `"}`))
	}))
	defer tgSrv.Close()
	telegramBase = tgSrv.URL

	var mu sync.Mutex
	ntfyHits := 0
	ntfySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ntfyHits++
		mu.Unlock()
		w.WriteHeader(200)
	}))
	defer ntfySrv.Close()
	ntfyBase = ntfySrv.URL
	setChannelClient(tgSrv.Client())

	if err := saveTGToken(testTGToken); err != nil {
		t.Fatalf("حفظ التوكن فشل: %v", err)
	}
	st, _ := readAutoSettings()
	st.TelegramChat = "555"
	st.TelegramOn = true
	if err := saveAutoSettings(st); err != nil {
		t.Fatal(err)
	}

	text, err := sendAutoReportOnce(time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("المفروض ntfy ينجح كخطة بديلة: %v", err)
	}
	if strings.TrimSpace(text) == "" {
		t.Fatal("نص التقرير فاضي")
	}
	mu.Lock()
	n := ntfyHits
	mu.Unlock()
	if n != 1 {
		t.Fatalf("ntfy اتضرب %d مرة، المفروض مرة واحدة", n)
	}
	st2, _ := readAutoSettings()
	if st2.LastChannel != "ntfy" {
		t.Fatalf("آخر قناة %q مش ntfy", st2.LastChannel)
	}
	// السجل: فيه فشل تليجرام، ومفيش توكن جوّاه.
	logRaw, _ := os.ReadFile(filepath.Join(dir, "app.log"))
	if !strings.Contains(string(logRaw), "auto-report-telegram-fail") {
		t.Fatalf("فشل تليجرام مش متسجل في السجل:\n%s", string(logRaw))
	}
	if strings.Contains(string(logRaw), testTGToken) || strings.Contains(string(logRaw), "AAFakeTokenForTests") {
		t.Fatalf("التوكن مكتوب في السجل:\n%s", string(logRaw))
	}
}

// التوكن مش بيظهر في رسالة الخطأ اللي بتوصل للواجهة.
func TestTelegramErrorNeverCarriesToken(t *testing.T) {
	_, done := tgSetup(t)
	defer done()

	// عنوان مش موجود → خطأ شبكة، والخطأ الأصلي فيه العنوان كامل بالتوكن.
	telegramBase = "http://127.0.0.1:1"
	err := postTelegramReport(testTGToken, "555", "نص")
	if err == nil {
		t.Fatal("المفروض الإرسال يفشل")
	}
	if strings.Contains(err.Error(), testTGToken) || strings.Contains(err.Error(), "AAFakeTokenForTests") {
		t.Fatalf("رسالة الخطأ فيها التوكن: %v", err)
	}
}

// ---------------------------------------------------------------- الواجهة

// نفس نقطة الـAPI اللي الواجهة بتناديها: توكن + محادثة + تشغيل.
func TestTelegramSettingsEndpoint(t *testing.T) {
	_, done := tgSetup(t)
	defer done()

	mux := http.NewServeMux()
	registerAutoReport(mux)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/autoreport/telegram", strings.NewReader(body))
		req.Host = "127.0.0.1:8099"
		req.RemoteAddr = "127.0.0.1:5555"
		req.AddCookie(&http.Cookie{Name: "lc", Value: token})
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}

	// تشغيل من غير توكن = رفض مفهوم.
	if rr := post(`{"On":true,"Chat":"555"}`); rr.Code == 200 {
		t.Fatalf("المفروض رفض التشغيل من غير توكن: %s", rr.Body.String())
	}
	// حفظ توكن ومحادثة.
	rr := post(`{"Token":"` + testTGToken + `","Chat":"555"}`)
	if rr.Code != 200 {
		t.Fatalf("حفظ الإعدادات فشل: %d %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), testTGToken) {
		t.Fatal("رد الحفظ فيه التوكن")
	}
	if !hasTGToken() {
		t.Fatal("التوكن مش محفوظ بعد الرد بالنجاح")
	}
	// تشغيل.
	if rr := post(`{"On":true}`); rr.Code != 200 {
		t.Fatalf("التشغيل فشل: %d %s", rr.Code, rr.Body.String())
	}
	st, _ := readAutoSettings()
	if !st.TelegramOn || st.TelegramChat != "555" {
		t.Fatalf("الإعدادات مش محفوظة: on=%v chat=%q", st.TelegramOn, st.TelegramChat)
	}
	// معرّف محادثة غلط = رفض.
	if rr := post(`{"Chat":"abc"}`); rr.Code == 200 {
		t.Fatalf("المفروض رفض معرّف محادثة مش أرقام: %s", rr.Body.String())
	}
}

// فحص التوكن: مفيش رسالة بتتبعت، والرد فيه اسم البوت ومفيش فيه التوكن.
func TestTelegramCheckReportsBotName(t *testing.T) {
	dir := t.TempDir()
	oldDir := dataDirPath()
	setDataDir(dir)
	_, _, _ = autoState()
	oldBase, oldClient := telegramBase, channelHTTPClient()
	defer func() { setChannelClient(oldClient); telegramBase = oldBase; setDataDir(oldDir) }()

	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if !strings.HasSuffix(r.URL.Path, "/getMe") {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"username":"sobky_report_bot","first_name":"Reports"}}`))
	}))
	defer srv.Close()
	telegramBase = srv.URL
	setChannelClient(srv.Client())

	if err := saveTGToken(testTGToken); err != nil {
		t.Fatalf("حفظ التوكن فشل: %v", err)
	}
	name, err := tgGetMe(testTGToken)
	if err != nil {
		t.Fatalf("فحص التوكن فشل: %v", err)
	}
	if name != "sobky_report_bot" {
		t.Fatalf("اسم البوت %q غلط", name)
	}
	if len(paths) != 1 || !strings.HasSuffix(paths[0], "/getMe") {
		t.Fatalf("الفحص نادى مسار تاني: %v", paths)
	}
}

// توكن مرفوض: رسالة عربية واضحة، ومفيش توكن جوّاها.
func TestTelegramCheckRejectsBadToken(t *testing.T) {
	_, done := tgSetup(t)
	defer done()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"ok":false,"description":"Unauthorized ` + testTGToken + `"}`))
	}))
	defer srv.Close()
	telegramBase = srv.URL
	setChannelClient(srv.Client())

	_, err := tgGetMe(testTGToken)
	if err == nil {
		t.Fatal("التوكن الغلط عدّى")
	}
	if strings.Contains(err.Error(), testTGToken) || strings.Contains(err.Error(), "AAFakeTokenForTests") {
		t.Fatalf("رسالة الخطأ فيها التوكن: %v", err)
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("رسالة الخطأ مش فيها كود الرفض: %v", err)
	}
}
