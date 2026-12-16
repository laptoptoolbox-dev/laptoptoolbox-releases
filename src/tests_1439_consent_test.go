package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// 1.4.39: أول تشغيل = التقرير مقفول. مفيش إرسال، ومفيش سر اقتران بيتولّد من
// غير موافقة صريحة.
func TestFirstRunReportIsOffAndNoSecret(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)

	enabled, paired, broken := autoState()
	if enabled {
		t.Fatal("التقرير اتفعّل من نفسه على أول تشغيل")
	}
	if paired || broken {
		t.Fatalf("حالة غير متوقعة: paired=%v broken=%v", paired, broken)
	}
	if _, err := os.Stat(autoSettingsPath()); err != nil {
		t.Fatalf("ملف الإعدادات مكتتبش صريح: %v", err)
	}
	st, err := readAutoSettings()
	if err != nil {
		t.Fatal(err)
	}
	if st.Enabled {
		t.Fatal("الملف المكتوب مفعّل")
	}
	// والواجهة ما تولّدش سر من غير تشغيل.
	_ = autoStatusJSON()
	if _, err := os.Stat(autoSecretPath()); err == nil {
		t.Fatal("سر اقتران اتولّد والتقرير مقفول")
	}
}

// ولما يكون مقفول، مفيش إرسال خالص.
func TestDisabledReportSendsNothing(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)
	if err := saveAutoSettings(autoSettings{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if _, ok, why := autoReadyToSend(); ok {
		t.Fatalf("التقرير المقفول عدّى كجاهز للإرسال: %q", why)
	}
	if _, err := sendAutoReportOnce(time.Now()); err == nil {
		t.Fatal("sendAutoReportOnce بعت والتقرير مقفول")
	} else if !strings.Contains(err.Error(), "مقفول") {
		t.Fatalf("السبب مش واضح: %v", err)
	}
}

// ونص الموافقة لازم يقول إيه اللي بيتبعت وفين بيروح، والزرار باسم الموافقة.
func TestConsentTextAndButton(t *testing.T) {
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	for _, want := range []string{"أوافق وأشغّل التقرير التلقائي", "إيه اللي هيتبعت", "فين بيروح", "مش هيتبعت", "إيقافه في أي وقت"} {
		if !strings.Contains(html, want) {
			t.Fatalf("نص الموافقة ناقص «%s»", want)
		}
	}
	js, err := os.ReadFile("ui/extra.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "أوافق وأشغّل التقرير التلقائي") {
		t.Fatal("الزرار في الواجهة مش بيتغيّر لاسم الموافقة")
	}
}
