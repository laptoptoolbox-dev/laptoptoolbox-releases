package main

// وضع جلسة المساعدة: لازم يتفحص قبل قفل النسخة الواحدة (وإلا الجلسة تقفل
// اللوحة)، وملف الجلسة بيتقرا ويكتب بصلاحية المستخدم بس.

import (
	"os"
	"strings"
	"testing"
)

func TestHelperModeRunsBeforeSingleInstanceLock(t *testing.T) {
	src := readFileOrFail(t, "main.go")
	iHelper := strings.Index(src, "if hasArg(helperFlag)")
	if iHelper < 0 {
		t.Fatal("وضع الجلسة مش موصول في main")
	}
	iLock := strings.Index(src, "قفل باسم واحد بيتمسك مع العملية")
	if iLock < 0 {
		t.Fatal("مش لاقي مكان قفل النسخة الواحدة")
	}
	if iHelper > iLock {
		t.Fatal("الجلسة بتتفحص بعد القفل — هتقفل اللوحة الأصلية")
	}
}

func TestHelperInfoFileRoundTrip(t *testing.T) {
	withDataDir(t)
	clearHelperInfo()
	if _, ok := readHelperInfo(); ok {
		t.Fatal("فيه ملف جلسة من غير ما نكتبه")
	}
	info := helperSessionInfo{Port: 51234, Token: "tok-123", PID: 42, Started: "2026-12-09T23:00:00Z", Idle: 600}
	if err := writeHelperInfo(info); err != nil {
		t.Fatalf("كتابة ملف الجلسة: %v", err)
	}
	got, ok := readHelperInfo()
	if !ok || got.Port != 51234 || got.Token != "tok-123" || got.PID != 42 {
		t.Fatalf("ملف الجلسة رجع غلط: %+v", got)
	}
	st, err := os.Stat(helperInfoPath())
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("صلاحية ملف الجلسة %v، المفروض 0600", st.Mode().Perm())
	}
	clearHelperInfo()
	if _, ok := readHelperInfo(); ok {
		t.Fatal("المسح مانجحش")
	}
}

func TestHasArg(t *testing.T) {
	old := os.Args
	t.Cleanup(func() { os.Args = old })
	os.Args = []string{"LaptopToolbox.exe", "--helper-session", "--helper-single"}
	if !hasArg(helperFlag) || !hasArg(helperSingleFlag) {
		t.Fatal("الوسيطين المفروض يتعرفوا")
	}
	if hasArg("--nope") {
		t.Fatal("وسيط مش موجود اتعرّف")
	}
}

// نص صندوق التأكيد: ممنوع وعد مطلق «بأسماء ما حُذف» لما العدد ممكن يعدّي
// ٥٠٠٠. لازم يقول «أول ٥٠٠٠ اسم من أصل N».
func TestConfirmBoxLogTextIsAccurate(t *testing.T) {
	js := readFileOrFail(t, "ui/app.js")
	if strings.Contains(js, "وسيُسجَّل ملف بأسماء ما حُذف") {
		t.Fatal("النص القديم اللي بيوعد بكل الأسماء لسه موجود")
	}
	if !strings.Contains(js, "السجل فيه أول ٥٠٠٠ اسم من أصل") {
		t.Fatal("النص الدقيق مش موجود")
	}
	// نتيجة التنفيذ كمان لازم تقول نفس الحقيقة.
	if !strings.Contains(js, "r.logTruncated") {
		t.Fatal("نتيجة التنفيذ مش بتقول إن السجل مقتطع")
	}
	src := readFileOrFail(t, "clean.go")
	if !strings.Contains(src, "LogTruncated") {
		t.Fatal("النتيجة مش بتحمل معلومة الاقتطاع")
	}
}

// شاشة الجلسة: زرار فتح، زرار قفل، وسطر بيقول لحد امتى الصلاحية شغالة.
func TestHelperSessionUI(t *testing.T) {
	html := readFileOrFail(t, "ui/index.html")
	for _, want := range []string{`id="bhelperclose"`, `id="helperbox"`, "افتح جلسة صلاحية مؤقتة"} {
		if !strings.Contains(html, want) {
			t.Fatalf("الصفحة ناقصة «%s»", want)
		}
	}
	js := readFileOrFail(t, "ui/app.js")
	for _, want := range []string{"/api/helper/start", "/api/helper/state", "/api/helper/close", "الصلاحية شغالة لحد"} {
		if !strings.Contains(js, want) {
			t.Fatalf("الواجهة ناقصة «%s»", want)
		}
	}
	// 1.4.32: مفيش «طريقة قديمة» تفتح نسخة مرفوعة تانية. البرنامج مرفوع من
	// أول لحظة، فلو الجلسة مانجحتش الرسالة بتقول السبب.
	if strings.Contains(html, `id="belevold"`) {
		t.Fatal("زرار «الطريقة القديمة» لسه في الصفحة — بيفتح نسخة تقفل بصمت")
	}
}
