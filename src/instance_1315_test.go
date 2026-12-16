package main

// اختبارات 1.3.15: نسخة واحدة، بورت ثابت، والصفحة اللي من نسخة ميتة.
// كل اختبار هنا بيفشل لو الخاصية اتكسرت — اتأكدنا بكسر متعمّد في نسخة مؤقتة.

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
)

// ١) البورت ثابت: لو مشغول، bindLocal بيفشل. مفيش انزياح صامت لبورت تاني.
func TestBindIsFixedNoDrift(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	ln, got, err := bindLocal(port)
	if err == nil {
		if ln != nil {
			ln.Close()
		}
		t.Fatalf("bindLocal نجح على بورت مشغول ورجّع %d بدل ما يفشل", got)
	}
	if ln != nil {
		t.Fatal("رجّع مستمع مع خطأ")
	}
	if !strings.Contains(err.Error(), "مشغول") {
		t.Fatalf("السبب مش واضح للمستخدم: %v", err)
	}
}

// ٢) البورت اللي بيطلبه هو اللي بيخدمه بالظبط، مش واحد تاني.
func TestBindUsesRequestedPortExactly(t *testing.T) {
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	free.Close()
	ln, got, err := bindLocal(port)
	if err != nil {
		t.Fatalf("بورت فاضي فشل: %v", err)
	}
	defer ln.Close()
	if got != port {
		t.Fatalf("طلبنا %d وخدم %d", port, got)
	}
}

// ٣) قرار بدء التشغيل: نسخة واحدة، وبهدوء.
// 1.4.32: لو فيه نسخة شغالة بترد — أي إصدار وأي صلاحية — الجديدة بتفتح لوحتها
// وتقفل. مفيش استلام ولا رسالة خطأ. الاستلام بقى للحالة الوحيدة: نسخة ما بتردش
// وإحنا مرفوعين.
func TestPlanStartup(t *testing.T) {
	yes := func() (bool, string, bool) { return true, version, false }
	no := func() (bool, string, bool) { return false, "", false }
	oldOne := func() (bool, string, bool) { return true, "", false }
	otherPriv := func() (bool, string, bool) { return true, version, true }
	elevYes := func() bool { return true }
	elevNo := func() bool { return false }
	cases := []struct {
		lock   bool
		reopen func() (bool, string, bool)
		weElev func() bool
		want   startAction
	}{
		{true, no, elevNo, actServe},  // القفل معانا: نخدم
		{true, yes, elevNo, actServe}, // القفل معانا يعني مفيش نسخة تانية بتخدم
		{false, yes, elevNo, actExitFocused},      // نسخة بترد: نفتح لوحتها ونقفل بهدوء
		{false, oldOne, elevNo, actExitFocused},   // حتى لو مش بتقول رقمها
		{false, otherPriv, elevNo, actExitFocused},// وحتى لو صلاحيتها مختلفة
		{false, yes, elevYes, actExitFocused},     // المرفوعة برضه مابتزاحمش
		// 1.4.43: مش بترد -> بتحاول تستلم مهما كانت صلاحيتها.
		{false, no, elevNo, actTakeOver},
		{false, no, elevYes, actTakeOver},         // مش بترد وإحنا مرفوعين: نستلم
	}
	for i, c := range cases {
		if got := planStartup(c.lock, c.reopen, c.weElev); got != c.want {
			t.Fatalf("حالة %d: النتيجة %v مش %v", i, got, c.want)
		}
	}
}

// ٤) القفل نفسه: النسخة التانية مابتاخدوش، وبعد التحرير بيتاخد تاني.
func TestSingleInstanceLockIsExclusive(t *testing.T) {
	releaseSingle()
	if !acquireSingle() {
		t.Fatal("النسخة الأولى ماقدرتش تاخد القفل")
	}
	if acquireSingle() {
		t.Fatal("نسخة تانية خدت القفل — يبقى ممكن نسختين يخدموا مع بعض")
	}
	releaseSingle()
	if !acquireSingle() {
		t.Fatal("القفل مابيتحرّرش بعد التحرير")
	}
	releaseSingle()
}

// ٥) /api/whoami بيرجّع البورت الفعلي وحالة الصلاحية والنسخة — ده اللي بيخلي
// تاب قديم ميبقاش شبه الحي.
func TestWhoamiReportsPortAndElevation(t *testing.T) {
	token = "test-token-1315"
	mux := newMux(8123)
	code, body := guardedGet(t, mux, "/api/whoami")
	if code != http.StatusOK {
		t.Fatalf("الحالة %d: %s", code, body)
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("رد مش JSON: %v", err)
	}
	if p, _ := m["port"].(float64); int(p) != 8123 {
		t.Fatalf("البورت في الرد %v مش 8123", m["port"])
	}
	if _, ok := m["elevated"].(bool); !ok {
		t.Fatal("مفيش حالة صلاحية في الرد")
	}
	if m["version"] != version {
		t.Fatalf("النسخة %v مش %s", m["version"], version)
	}
}

// ٦) الصفحة نفسها: عنصر «النسخة دي مقفولة» موجود، والنبضة بتظهره لما النبضة تفشل.
// اختبار بنيوي (مش متصفح): بيفشل لو العنصر اتشال أو النبضة اتشالت أو مابقتش تلمس البانر.
func TestPanelDeclaresDeadCopy(t *testing.T) {
	html, err := uiFS.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `id="deadbanner"`) {
		t.Fatal("مفيش بانر «النسخة دي مقفولة» في الصفحة")
	}
	if !strings.Contains(string(html), "النسخة دي مقفولة") {
		t.Fatal("نص البانر مش موجود")
	}
	js, err := uiFS.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(js)
	for _, need := range []string{"async function beat()", "'/api/ping'", "#deadbanner", "setInterval(beat"} {
		if !strings.Contains(s, need) {
			t.Fatalf("النبضة ناقصة: %q مش موجود في app.js", need)
		}
	}
	// QA 1.3.15: البحث عن «b.hidden = false» لوحده كان بيمرّي الاختبار وهو مش بيثبت
	// حاجة، لأن السطر ده موجود في أماكن تانية. بنطالب بالسطر كامل في مسار الفشل.
	// 1.3.45: مسار الفشل بقى بيتنادى showDead برسالة عربية صريحة، ومسار النجاح
	// بيمسح البانر بـhideDead. الاختبار بيتأكد إن الاتنين موجودين ومربوطين بالنبضة.
	for _, need := range []string{"showDead(DEAD_GONE)", "hideDead()", "deadKind = 'stale'", "DEAD_STALE"} {
		if !strings.Contains(s, need) {
			t.Fatalf("مسار النبضة ناقص: %q مش موجود في app.js", need)
		}
	}
	if !strings.Contains(s, "beat();") {
		t.Fatal("النبضة معرّفة ومش بتتنادى")
	}
}
