package main

// عميل الجلسة: الاختبار بيشغّل جلسة حقيقية (نفس السيرفر اللي في البرنامج) على
// بورت عشوائي، وبيتكلم معاها بنفس المسار اللي اللوحة هتتكلم بيه.

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// startTestHelper: جلسة حقيقية بسيرفر حقيقي على 127.0.0.1.
func startTestHelper(t *testing.T, single bool) (helperSessionInfo, *helperState, *int) {
	t.Helper()
	key, ok := pendingKey()
	if !ok {
		t.Fatal("مفتاح التوقيع مش متاح")
	}
	sess, err := newHelperSession(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	st := newHelperState(sess, single)
	runs := 0
	closed := 0
	deps := helperDeps{
		Key: key, Now: time.Now,
		Run: func(it cleanItem) *cleanJob {
			runs++
			return &cleanJob{ID: "job-" + it.ID, Item: it.ID, State: "running"}
		},
		Job:   func() map[string]any { return map[string]any{"state": "running"} },
		Log:   func(string, map[string]any) {},
		Close: func() { closed++ },
	}
	h := helperHandler(st, deps)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go http.Serve(ln, h)
	port := ln.Addr().(*net.TCPAddr).Port
	return helperSessionInfo{Port: port, Token: sess.Token, PID: 1, Idle: 600}, st, &runs
}

func TestHelperClientRunItem(t *testing.T) {
	withDataDir(t)
	info, _, runs := startTestHelper(t, false)
	key, _ := pendingKey()
	res, err := helperRunItem(info, key, "wintemp", time.Now())
	if err != nil {
		t.Fatalf("إرسال البند: %v", err)
	}
	if res["ok"] != true {
		t.Fatalf("الجلسة رفضت بند سليم: %v", res)
	}
	if *runs != 1 {
		t.Fatalf("التنفيذ حصل %d مرة", *runs)
	}
}

func TestHelperClientWrongTokenIsRefused(t *testing.T) {
	withDataDir(t)
	info, _, runs := startTestHelper(t, false)
	info.Token = "wrong"
	key, _ := pendingKey()
	if _, err := helperRunItem(info, key, "wintemp", time.Now()); err == nil {
		t.Fatal("طلب بتوكن غلط ماردّش خطأ")
	}
	if *runs != 0 {
		t.Fatal("التنفيذ حصل رغم التوكن الغلط")
	}
}

func TestHelperClientReplayAndStaleRefused(t *testing.T) {
	withDataDir(t)
	info, _, runs := startTestHelper(t, false)
	key, _ := pendingKey()
	now := time.Now()
	n, _ := newHelperNonce()
	cmd := signHelperCmd(key, "wintemp", now, n)
	if _, err := helperPost(info, "/run", cmd, 5*time.Second); err != nil {
		t.Fatalf("أول أمر: %v", err)
	}
	// نفس الأمر تاني = مرفوض.
	if r, err := helperPost(info, "/run", cmd, 5*time.Second); err == nil && r["ok"] == true {
		t.Fatal("إعادة نفس الأمر اتقبلت")
	}
	// أمر قديم = مرفوض.
	old := signHelperCmd(key, "wintemp", now.Add(-helperTTL-time.Minute), "n-old")
	if r, err := helperPost(info, "/run", old, 5*time.Second); err == nil && r["ok"] == true {
		t.Fatal("أمر قديم اتقبل")
	}
	if *runs != 1 {
		t.Fatalf("التنفيذ حصل %d مرة، المفروض مرة واحدة", *runs)
	}
}

func TestHelperClientClose(t *testing.T) {
	withDataDir(t)
	info, _, _ := startTestHelper(t, false)
	if err := helperClose(info); err != nil {
		t.Fatalf("القفل: %v", err)
	}
}

func TestHelperStartFailsLoudly(t *testing.T) {
	withDataDir(t)
	old := helperSpawnHook
	t.Cleanup(func() { helperSpawnHook = old })
	// الرفع اترفض.
	helperSpawnHook = func(bool) error { return autoErr("المستخدم رفض نافذة الصلاحيات") }
	if _, err := helperStart(false, 300*time.Millisecond); err == nil || !strings.Contains(err.Error(), "رفض") {
		t.Fatalf("لازم يقول إن الرفع اترفض: %v", err)
	}
	// الرفع قام بس مفيش ملف جلسة.
	helperSpawnHook = func(bool) error { return nil }
	if _, err := helperStart(false, 300*time.Millisecond); err == nil {
		t.Fatal("جلسة ماقامتش وبرضه رجع نجاح")
	}
	// الرفع قام وكتب ملف جلسة سليم.
	helperSpawnHook = func(bool) error {
		return writeHelperInfo(helperSessionInfo{Port: 5000, Token: "tok", PID: 7,
			Started: time.Now().Format(time.RFC3339), Idle: 600})
	}
	info, err := helperStart(false, 2*time.Second)
	if err != nil {
		t.Fatalf("جلسة سليمة اترفضت: %v", err)
	}
	if info.Port != 5000 || info.Token != "tok" {
		t.Fatalf("ملف الجلسة غلط: %+v", info)
	}
	// ملف جلسة قديم = مش حيّة.
	if helperLive(helperSessionInfo{Port: 5000, Token: "t", Started: time.Now().Add(-time.Hour).Format(time.RFC3339), Idle: 600}, time.Now()) {
		t.Fatal("جلسة منتهية اتحسبت حيّة")
	}
	var _ = json.Marshal
}

// المسار في /api/clean/run: البند المحتاج مدير بيتحوّل للجلسة المرفوعة قبل
// ما البرنامج يقول «محتاج صلاحية مدير». لو الترتيب اتعكس، التحويل مش هيتنفّذ أبدًا.
func TestAdminItemRoutesToHelperFirst(t *testing.T) {
	src := readFileOrFail(t, "clean.go")
	iHelper := strings.Index(src, "helperRunItem(info, key, it.ID, time.Now())")
	if iHelper < 0 {
		t.Fatal("مفيش تحويل للجلسة المرفوعة")
	}
	iRefuse := strings.Index(src, "هذا البند يحتاج صلاحية مدير، والبرنامج لا يعمل كمسؤول.")
	if iRefuse < 0 {
		t.Fatal("مش لاقي مسار الرفض")
	}
	if iHelper > iRefuse {
		t.Fatal("التحويل للجلسة بعد الرفض — مش هيتنفّذ")
	}
	if !strings.Contains(src, "helperLive(info, time.Now())") {
		t.Fatal("لازم يتأكد إن الجلسة لسه حيّة قبل ما يبعت")
	}
	if !strings.Contains(src, `"viaHelper": true`) {
		t.Fatal("الرد لازم يقول إن التنفيذ حصل في الجلسة")
	}
	// الجلسة نفسها لازم تتحقق من التوقيع قبل أي تنفيذ.
	srv := readFileOrFail(t, "helper_server.go")
	if !strings.Contains(srv, "verifyHelperCmd(d.Key, c, d.Now(), seen)") {
		t.Fatal("الجلسة مش بتتحقق من توقيع الأمر")
	}
	main := readFileOrFail(t, "main.go")
	for _, want := range []string{"/api/helper/start", "/api/helper/state", "/api/helper/close"} {
		if !strings.Contains(main, want) {
			t.Fatalf("ناقص endpoint «%s»", want)
		}
	}
}
