package main

// «امسحه» في قسم التهديدات (1.3.29): الإزالة بتمشي على جلسة المساعدة المرفوعة
// بأمر موقّع. الاختبارات دي بتشغّل جلسة حقيقية على 127.0.0.1 وبتضرب نفس
// المسار اللي اللوحة بتضربه، والتنفيذ الحقيقي متبدّل بدالة بتسجّل الرقم اللي
// وصل — عشان نتأكد إن مفيش تنفيذ من غير أمر موقّع، وإن رقم التهديد نفسه داخل
// في التوقيع.

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// startThreatHelper: جلسة حقيقية بسيرفر حقيقي، والإزالة متبدّلة بدالة بتسجّل.
func startThreatHelper(t *testing.T, key []byte) (helperSessionInfo, *[]int64) {
	t.Helper()
	sess, err := newHelperSession(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	st := newHelperState(sess, false)
	calls := []int64{}
	deps := helperDeps{
		Key: key, Now: time.Now,
		RemoveThreat: func(id int64) map[string]any {
			calls = append(calls, id)
			return map[string]any{"ok": true, "gone": true,
				"msg": "التهديد رقم " + helperThreatItem(id) + " اتشال (اختبار)"}
		},
		Run: func(it cleanItem) *cleanJob { return &cleanJob{ID: "job-" + it.ID, Item: it.ID} },
		Job: func() map[string]any { return map[string]any{"state": "idle"} },
		Log: func(string, map[string]any) {},
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go http.Serve(ln, helperHandler(st, deps))
	return helperSessionInfo{Port: ln.Addr().(*net.TCPAddr).Port, Token: sess.Token,
		PID: 1, Idle: 600}, &calls
}

// TestThreatRemoveSignedCommandRuns: الأمر الموقّع بينفّذ برقم التهديد الصح.
func TestThreatRemoveSignedCommandRuns(t *testing.T) {
	withDataDir(t)
	key, ok := pendingKey()
	if !ok {
		t.Fatal("مفتاح التوقيع مش متاح")
	}
	info, calls := startThreatHelper(t, key)
	res, err := helperRemoveThreat(info, key, 42, time.Now())
	if err != nil {
		t.Fatalf("إرسال أمر الإزالة: %v", err)
	}
	if res["ok"] != true || res["kind"] != "threat" {
		t.Fatalf("الجلسة ماردّتش نجاح للأمر الموقّع: %v", res)
	}
	m, _ := res["result"].(map[string]any)
	if m == nil || m["ok"] != true {
		t.Fatalf("نتيجة الإزالة مش موجودة في الرد: %v", res)
	}
	if len(*calls) != 1 || (*calls)[0] != 42 {
		t.Fatalf("التنفيذ حصل بـ %v، المفروض مرة واحدة بالرقم 42", *calls)
	}
}

// TestThreatRemoveRefusesUnsignedStaleReplayedTampered: كل الحالات دي لازم
// تترفض قبل أي تنفيذ.
func TestThreatRemoveRefusesUnsignedStaleReplayedTampered(t *testing.T) {
	withDataDir(t)
	key, ok := pendingKey()
	if !ok {
		t.Fatal("مفتاح التوقيع مش متاح")
	}
	info, calls := startThreatHelper(t, key)
	now := time.Now()
	post := func(c any) (map[string]any, error) {
		return helperPost(info, "/run", c, 5*time.Second)
	}
	nonce := func() string { n, _ := newHelperNonce(); return n }

	// 1) أمر من غير توقيع خالص (التوكن لوحده مش كفاية).
	unsigned := map[string]any{"item": "threat:42", "at": now.Unix(), "nonce": nonce()}
	if r, err := post(unsigned); err == nil && r["ok"] == true {
		t.Fatal("أمر من غير توقيع اتقبل")
	}

	// 2) رقم التهديد اتغيّر بعد التوقيع.
	tampered := signHelperCmd(key, helperThreatItem(43), now, nonce())
	tampered.Item = helperThreatItem(42)
	if r, err := post(tampered); err == nil && r["ok"] == true {
		t.Fatal("رقم تهديد متغيّر بعد التوقيع اتقبل")
	}

	// 3) مفتاح غلط.
	wrongKey := signHelperCmd([]byte("not-the-key-0123456789"), helperThreatItem(42), now, nonce())
	if r, err := post(wrongKey); err == nil && r["ok"] == true {
		t.Fatal("أمر بمفتاح غلط اتقبل")
	}

	// 4) أمر قديم.
	stale := signHelperCmd(key, helperThreatItem(42), now.Add(-helperTTL-time.Minute), nonce())
	if r, err := post(stale); err == nil && r["ok"] == true {
		t.Fatal("أمر قديم اتقبل")
	}

	// 5) أرقام تهديد غلط، موقّعة بمفتاح صح — القائمة ثابتة.
	for _, bad := range []string{"threat:0", "threat:", "threat:abc", "threat:-1", "threat:42x", "threat:9999999999999999999999"} {
		c := signHelperCmd(key, bad, now, nonce())
		if r, err := post(c); err == nil && r["ok"] == true {
			t.Fatalf("أمر برقم غلط «%s» اتقبل", bad)
		}
	}

	// 6) نفس الأمر مرتين.
	good := signHelperCmd(key, helperThreatItem(7), now, nonce())
	if _, err := post(good); err != nil {
		t.Fatalf("الأمر السليم اترفض: %v", err)
	}
	if r, err := post(good); err == nil && r["ok"] == true {
		t.Fatal("إعادة نفس أمر الإزالة اتقبلت")
	}

	if len(*calls) != 1 || (*calls)[0] != 7 {
		t.Fatalf("حصل تنفيذ في حالات مرفوضة: %v", *calls)
	}
}

// TestThreatRemoveEndpointOpensSessionAndRuns: المسار اللي اللوحة بتناديه —
// من غير صلاحية مدير، بيفتح الجلسة ويبعت أمر موقّع، ويرجّع النتيجة الحقيقية.
func TestThreatRemoveEndpointOpensSessionAndRuns(t *testing.T) {
	withDataDir(t)
	if isElevated() {
		t.Skip("التشغيل ده كمسؤول، فالفرع اللي بنختبره مش بيتنفّذ")
	}
	key, ok := pendingKey()
	if !ok {
		t.Fatal("مفتاح التوقيع مش متاح")
	}
	info, calls := startThreatHelper(t, key)
	old := helperSpawnHook
	t.Cleanup(func() { helperSpawnHook = old })
	spawns := 0
	helperSpawnHook = func(single bool) error {
		spawns++
		return writeHelperInfo(info)
	}

	body := bytes.NewBufferString(`{"threatId":42,"confirmed":true}`)
	rec := httptest.NewRecorder()
	threatRemoveHandler(rec, httptest.NewRequest("POST", "/api/threats/remove", body))
	if rec.Code != 200 {
		t.Fatalf("كود الرد %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("رد مش مفهوم: %v (%s)", err, rec.Body.String())
	}
	if out["ok"] != true || out["viaHelper"] != true {
		t.Fatalf("الإزالة مامشيتش على الجلسة: %v", out)
	}
	if spawns != 1 {
		t.Fatalf("الجلسة اتفتحت %d مرة", spawns)
	}
	if len(*calls) != 1 || (*calls)[0] != 42 {
		t.Fatalf("التنفيذ: %v", *calls)
	}
	if _, has := out["needAdmin"]; has {
		t.Fatal("الرد لسه بيقول «محتاج صلاحية مدير» — يعني مفيش طريق للإزالة")
	}
}

// TestThreatRemoveEndpointNeedsConfirm: من غير موافقة من الشاشة مفيش أي تنفيذ.
func TestThreatRemoveEndpointNeedsConfirm(t *testing.T) {
	withDataDir(t)
	key, _ := pendingKey()
	info, calls := startThreatHelper(t, key)
	old := helperSpawnHook
	t.Cleanup(func() { helperSpawnHook = old })
	helperSpawnHook = func(bool) error { return writeHelperInfo(info) }

	for _, b := range []string{`{"threatId":42,"confirmed":false}`, `{"threatId":0,"confirmed":true}`} {
		rec := httptest.NewRecorder()
		threatRemoveHandler(rec, httptest.NewRequest("POST", "/api/threats/remove", bytes.NewBufferString(b)))
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		if out["ok"] == true {
			t.Fatalf("طلب «%s» اتقبل", b)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("حصل تنفيذ من غير موافقة: %v", *calls)
	}
}

// TestThreatRemoveEndpointFailsHonestly: لو الجلسة ماقامتش، الرد يقول كده
// ومفيش تنفيذ — مش «تم».
func TestThreatRemoveEndpointFailsHonestly(t *testing.T) {
	withDataDir(t)
	old := helperSpawnHook
	t.Cleanup(func() { helperSpawnHook = old })
	helperSpawnHook = func(bool) error { return autoErr("المستخدم رفض نافذة الصلاحيات") }

	rec := httptest.NewRecorder()
	threatRemoveHandler(rec, httptest.NewRequest("POST", "/api/threats/remove",
		bytes.NewBufferString(`{"threatId":42,"confirmed":true}`)))
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	if out["ok"] == true {
		t.Fatalf("رد بنجاح والجلسة ماقامتش: %v", out)
	}
	why, _ := out["why"].(string)
	if !strings.Contains(why, "مفيش حاجة اتغيرت") {
		t.Fatalf("الرد مش صريح: %v", out)
	}
}

// TestThreatRemoveWiredInPanel: اللوحة والمسار مربوطين فعلًا بالجلسة.
func TestThreatRemoveWiredInPanel(t *testing.T) {
	main := readFileOrFail(t, "main.go")
	if !strings.Contains(main, `mux.HandleFunc("/api/threats/remove", guard(threatRemoveHandler))`) {
		t.Fatal("مسار الإزالة مش مسجّل على المعالج الجديد")
	}
	route := readFileOrFail(t, "threat_remove_route.go")
	if !strings.Contains(route, "helperRemoveThreat(info, key, in.ThreatID, time.Now())") {
		t.Fatal("المسار مش بيبعت أمر موقّع للجلسة")
	}
	if strings.Contains(route, `"needAdmin": true`) {
		t.Fatal("لسه بيرجّع طريق مسدود «محتاج صلاحية مدير»")
	}
	// ترتيب: الجلسة قبل أي رفض.
	iHelper := strings.Index(route, "helperRemoveThreat(info, key, in.ThreatID, time.Now())")
	iGate := strings.Index(route, "if !isElevated()")
	if iHelper < 0 || iGate < 0 || iHelper < iGate {
		t.Fatal("ترتيب المسار غلط: لازم الأمر الموقّع يتبعت جوه فرع «مش مرفوع»")
	}
	ui := readFileOrFail(t, "ui/app.js")
	if !strings.Contains(ui, "بفتح جلسة صلاحية مؤقتة") {
		t.Fatal("اللوحة مش بتقول للمستخدم إن جلسة صلاحية هتفتح")
	}
}
