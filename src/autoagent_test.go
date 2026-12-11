package main

// اختبارات المساعد المستقل: كل اختبار هنا بيقف على قاعدة من القواعد الثابتة،
// وكل واحدة منهم بيفشل لو الكود اتكسر (اتأكدت بكسر مقصود في نسخة مؤقتة).

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// deps بسيطة للاختبار: بتعدّ الاستدعاءات وتسجّل الرسائل.
type autoTestRig struct {
	collectCalls int
	applied      []string
	logs         []string
}

func (r *autoTestRig) deps(props []autoProposal, stop string) autoDeps {
	return autoDeps{
		Enabled:  func() bool { return true },
		IdleSecs: func() int { return 600 },
		OnAC:     func() (bool, int, bool) { return true, 100, true },
		Now:      func() time.Time { return time.Now() },
		Collect: func(time.Time) ([]autoProposal, string) {
			r.collectCalls++
			return props, stop
		},
		Log: func(ev string, extra map[string]any) {
			b, _ := json.Marshal(extra)
			r.logs = append(r.logs, ev+" "+string(b))
		},
	}
}

func resetAuto(t *testing.T) {
	t.Helper()
	withDataDir(t)
	oldCfg := appCfg
	oldHook := autoApplyHook
	oldYield := autoYieldMillis
	autoApplyCalls = 0
	t.Cleanup(func() {
		appCfg = oldCfg
		autoApplyHook = oldHook
		autoYieldMillis = oldYield
		autoApplyCalls = 0
	})
}

func sampleProposal(id string, mb int64) autoProposal {
	return autoProposal{
		ID: id, Kind: "تنظيف", Title: "بند " + id,
		Found:  "الحجم المقيس: " + ftoa(float64(mb), 1) + " ميجابايت.",
		Change: "حذف ملفات مؤقتة أقدم من يومين.",
		Gain:   "تحرير حتى " + ftoa(float64(mb), 1) + " ميجابايت.",
		Bytes:  mb << 20, State: autoStateProposed,
	}
}

// ١) مقفول افتراضيًا: إعدادات جديدة من غير أي تفعيل ← مفيش فحص خالص.
func TestAutoAgentOffByDefault(t *testing.T) {
	resetAuto(t)
	appCfg = config{Port: 8099}
	rig := &autoTestRig{}
	d := rig.deps([]autoProposal{sampleProposal("usertemp", 100)}, "")
	d.Enabled = func() bool { return appCfg.AutoAgentOn }
	ran, why := autoAgentTick(d)
	if ran {
		t.Fatal("المساعد اشتغل وهو مقفول")
	}
	if rig.collectCalls != 0 {
		t.Fatalf("الفحص اتنفّذ وهو مقفول: %d مرة", rig.collectCalls)
	}
	if why != "مقفول" {
		t.Fatalf("السبب مش واضح: %q", why)
	}
}

// ٢) مابيفحصش والجهاز مستخدم.
func TestAutoAgentWaitsForIdle(t *testing.T) {
	resetAuto(t)
	rig := &autoTestRig{}
	d := rig.deps([]autoProposal{sampleProposal("usertemp", 100)}, "")
	d.IdleSecs = func() int { return 5 }
	ran, why := autoAgentTick(d)
	if ran || rig.collectCalls != 0 {
		t.Fatal("المساعد فحص والجهاز مستخدم")
	}
	if !strings.Contains(why, "مستخدم") {
		t.Fatalf("السبب مش واضح: %q", why)
	}
}

// ٣) مابيفحصش على بطارية ضعيفة.
func TestAutoAgentWaitsForPower(t *testing.T) {
	resetAuto(t)
	rig := &autoTestRig{}
	d := rig.deps([]autoProposal{sampleProposal("usertemp", 100)}, "")
	d.OnAC = func() (bool, int, bool) { return false, 10, true }
	ran, _ := autoAgentTick(d)
	if ran || rig.collectCalls != 0 {
		t.Fatal("المساعد فحص على بطارية ١٠%")
	}
}

// ٤) دورة كل ٦ ساعات بالظبط: ١ ساعة ← لأ، ٧ ساعات ← أيوه.
func TestAutoAgentRunsOncePerSixHours(t *testing.T) {
	resetAuto(t)
	now := time.Now()
	if err := writeAutoState(agentState{LastRun: now.Add(-1 * time.Hour).Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	rig := &autoTestRig{}
	d := rig.deps([]autoProposal{sampleProposal("usertemp", 100)}, "")
	if ran, _ := autoAgentTick(d); ran {
		t.Fatal("المساعد فحص قبل ٦ ساعات")
	}
	if err := writeAutoState(agentState{LastRun: now.Add(-7 * time.Hour).Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	if ran, _ := autoAgentTick(d); !ran {
		t.Fatal("المساعد مافحصش بعد ٧ ساعات")
	}
	if rig.collectCalls != 1 {
		t.Fatalf("عدد الفحوصات: %d", rig.collectCalls)
	}
}

// ٥) سقف ٥٠٠ ميجابايت للبند: اللي أكبر مابيتقترحش، وبيتسجل السبب.
func TestAutoAgentSkipsItemOverCap(t *testing.T) {
	resetAuto(t)
	rig := &autoTestRig{}
	big := sampleProposal("windowsold", 600)
	small := sampleProposal("usertemp", 100)
	d := rig.deps([]autoProposal{big, small}, "")
	ran, _ := autoAgentTick(d)
	if !ran {
		t.Fatal("الدورة ماشتغلتش")
	}
	st := readAutoState()
	if len(st.Proposals) != 1 || st.Proposals[0].ID != "usertemp" {
		t.Fatalf("الاقتراحات غلط: %+v", st.Proposals)
	}
	found := false
	for _, l := range rig.logs {
		if strings.Contains(l, "autoagent-over-cap") && strings.Contains(l, "٥٠٠") {
			found = true
		}
	}
	if !found {
		t.Fatalf("مفيش تسجيل لسبب تخطي البند الكبير: %v", rig.logs)
	}
}

// ٦) سقف ٦٠ ثانية: الحلقة الحقيقية بتقف وبتقول السبب.
func TestAutoAgentStopsAtTimeCap(t *testing.T) {
	resetAuto(t)
	items := []cleanItem{
		{ID: "usertemp", Name: "أ", Root: "/tmp/a"},
		{ID: "wintemp", Name: "ب", Root: "/tmp/b"},
	}
	// مهللة فاتت خلاص ← لازم يقف قبل أول بند ويقول السبب.
	got, stop := autoCollectWith(items, time.Now().Add(-time.Second), func(string, time.Duration) (int64, bool) {
		return 1 << 20, true
	})
	if len(got) != 0 {
		t.Fatalf("قاس بنود بعد ما السقف خلص: %d", len(got))
	}
	if !strings.Contains(stop, "السقف الزمني") {
		t.Fatalf("السبب مش مذكور: %q", stop)
	}
	// مهللة قصيرة جدًا مع قياس بطيء ← يقف في النص.
	calls := 0
	slow := func(string, time.Duration) (int64, bool) {
		calls++
		time.Sleep(60 * time.Millisecond)
		return 2 << 20, true
	}
	got2, stop2 := autoCollectWith(items, time.Now().Add(20*time.Millisecond), slow)
	if calls != 1 {
		t.Fatalf("كمّل قياس بعد السقف: %d بند", calls)
	}
	if len(got2) != 1 || !strings.Contains(stop2, "السقف الزمني") {
		t.Fatalf("السقف الزمني ماشتغلش: got=%d stop=%q", len(got2), stop2)
	}
}

// ٧) بيتنازل بين البنود (مش بيقفل الجهاز).
func TestAutoAgentYields(t *testing.T) {
	resetAuto(t)
	autoYieldMillis = 40
	items := []cleanItem{
		{ID: "usertemp", Name: "أ", Root: "/tmp/a"},
		{ID: "wintemp", Name: "ب", Root: "/tmp/b"},
	}
	start := time.Now()
	got, stop := autoCollectWith(items, time.Now().Add(5*time.Second), func(string, time.Duration) (int64, bool) {
		return 3 << 20, true
	})
	took := time.Since(start)
	if len(got) != 2 || stop != "" {
		t.Fatalf("الحلقة مارجعتش البندين: %d %q", len(got), stop)
	}
	if took < 80*time.Millisecond {
		t.Fatalf("مفيش تنازل بين البنود: %v", took)
	}
}

// ٨) القاعدة الأهم: مفيش تنفيذ من غير موافقة صريحة على البند نفسه.
func TestAutoAgentNeverAppliesWithoutApproval(t *testing.T) {
	resetAuto(t)
	rig := &autoTestRig{}
	d := rig.deps([]autoProposal{sampleProposal("usertemp", 120)}, "")
	if ran, _ := autoAgentTick(d); !ran {
		t.Fatal("الدورة ماشتغلتش")
	}
	if autoApplyCalls != 0 {
		t.Fatalf("الدورة التلقائية نفّذت من غير موافقة: %d", autoApplyCalls)
	}
	autoRunNow(time.Now())
	if autoApplyCalls != 0 {
		t.Fatalf("الفحص بضغطة نفّذ من غير موافقة: %d", autoApplyCalls)
	}
	// نرجّع البند للقائمة (الفحص بضغطة على غير ويندوز مابيرجّعش بنود).
	if err := writeAutoState(agentState{Proposals: []autoProposal{sampleProposal("usertemp", 120)}}); err != nil {
		t.Fatal(err)
	}
	// موافقة من غير تأكيد صريح ← مرفوضة.
	if _, err := autoAgentApprove("usertemp", false); err == nil {
		t.Fatal("قبل موافقة من غير تأكيد صريح")
	}
	if autoApplyCalls != 0 {
		t.Fatalf("نفّذ بموافقة غير صريحة: %d", autoApplyCalls)
	}
	// بند مش موجود في قائمة الاقتراحات ← مرفوض.
	if _, err := autoAgentApprove("not_a_real_item", true); err == nil {
		t.Fatal("قبل بند مش موجود")
	}
	if autoApplyCalls != 0 {
		t.Fatalf("نفّذ بند مش مقترح: %d", autoApplyCalls)
	}
	// 1.3.26: حتى الموافقة الصريحة على بند موجود مابتنفّذش من هنا. كان بينفّذ
	// runItem متزامن جوه الطلب (تعليق بلا عدّاد ولا إلغاء). المسار الوحيد بقى
	// قسم التنظيف، والتاب بيوجّه له.
	autoApplyHook = func(p autoProposal) (int64, int64, error) {
		rig.applied = append(rig.applied, p.ID)
		return 1000 << 20, 1300 << 20, nil
	}
	res, err := autoAgentApprove("usertemp", true)
	if err == nil {
		t.Fatalf("موافقة على بند تنظيف نفّذت من التاب: %v", res)
	}
	if !strings.Contains(err.Error(), "تنظيف") {
		t.Fatalf("الرسالة مش بتوجّه لقسم التنظيف: %q", err)
	}
	if autoApplyCalls != 0 || len(rig.applied) != 0 {
		t.Fatalf("عدد التنفيذات من التاب: %d / %d", autoApplyCalls, len(rig.applied))
	}
	st := readAutoState()
	if len(st.Proposals) != 1 || st.Proposals[0].State == autoStateApplied {
		t.Fatalf("البند اتسجّل كمنفّذ وهو مانفّذش: %+v", st.Proposals)
	}
}

// ٩) مفيش شبكة في مسار الإصلاح: الملف اللي فيه التشخيص والتنفيذ مافيهوش أي اتصال.
func TestAutoAgentNoNetwork(t *testing.T) {
	b, err := os.ReadFile("autoagent.go")
	if err != nil {
		t.Fatalf("مش لاقي الملف: %v", err)
	}
	src := string(b)
	for _, bad := range []string{"net/http", "http.Get", "http.Post", "net.Dial", "http.Client", "net.Listen"} {
		if strings.Contains(src, bad) {
			t.Fatalf("مسار المساعد المستقل فيه شبكة: %q", bad)
		}
	}
}

// ١٠) تاب السجل بيعرض الجملة العربية بالساعة بدل JSON خام.
func TestLogTabShowsArabicLine(t *testing.T) {
	line := `{"t":"2026-12-09T17:00:00Z","ev":"autoagent-apply","msg":"نفّذت «ملفات مؤقتة»: قبل ١٠٠٠ ميجابايت، وبعد ١٣٠٠."}`
	got := logLineForUser(line)
	if !strings.Contains(got, "نفّذت") || strings.Contains(got, "\"ev\"") {
		t.Fatalf("السطر مش مقروء: %q", got)
	}
	// 1.3.47: حتى السطر اللي مفيهوش جملة عربية بقى بيتحوّل لعرض عربي، مش JSON خام.
	raw := `{"t":"2026-12-09T17:00:00Z","ev":"clean-scan"}`
	gotRaw := logLineForUser(raw)
	if strings.Contains(gotRaw, "ev") || strings.Contains(gotRaw, "clean-scan") || strings.Contains(gotRaw, "{") {
		t.Fatalf("سطر من غير جملة فضل JSON خام: %q", gotRaw)
	}
	if !strings.Contains(gotRaw, "فحص مساحة التنظيف") {
		t.Fatalf("السطر مش مقروء: %q", gotRaw)
	}
}

// ١١) المسار الكامل: التفعيل من الواجهة، الفحص، ثم الموافقة على بند واحد.
func TestAutoAgentPanelFlow(t *testing.T) {
	resetAuto(t)
	mux := http.NewServeMux()
	registerAutoAgent(mux)
	post := func(path, body string) (int, []byte) {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:5555"
		r.AddCookie(&http.Cookie{Name: "lc", Value: token})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.Bytes()
	}
	if code, _ := post("/api/autoagent/toggle", `{"on":true}`); code != 200 {
		t.Fatalf("التفعيل فشل: %d", code)
	}
	if !appCfg.AutoAgentOn {
		t.Fatal("الإعداد ماتحفظش")
	}
	// موافقة على بند قبل أي فحص ← مرفوضة.
	code, body := post("/api/autoagent/approve", `{"id":"usertemp","confirmed":true}`)
	if code != 200 {
		t.Fatalf("code=%d", code)
	}
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	if out["ok"] != false {
		t.Fatalf("قبل موافقة على بند مش مقترح: %v", out)
	}
	if autoApplyCalls != 0 {
		t.Fatalf("نفّذ من غير فحص: %d", autoApplyCalls)
	}
	// حالة المساعد بتقول مقفول/مفتوح والاقتراحات.
	code, body = guardedGet(t, mux, "/api/autoagent")
	if code != 200 {
		t.Fatalf("code=%d", code)
	}
	_ = json.Unmarshal(body, &out)
	if out["enabled"] != true {
		t.Fatalf("الحالة مش مفتوحة: %v", out)
	}
}
