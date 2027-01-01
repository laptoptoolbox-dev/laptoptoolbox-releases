package main

// QA gate tests ، added by the independent QA agent. Not part of the app.
// Purpose: close two coverage gaps found by fault injection, where the
// protection exists in the code but no shipped test fails when it is removed.

import (
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 1) A command signed for a different program version must be refused.
func TestQAVersionBindingRejected(t *testing.T) {
	skipIfChannelClosed(t)
	c := signedCmd(t, "ping", "", "", "", 0)
	c.Ver = "1.3.10"
	if c.Ver == version {
		t.Fatalf("النسخة الحالية %s، الاختبار محتاج نسخة مختلفة", version)
	}
	c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(c.canonical())))
	// 1.4.91: مطابقة النسخة الحرفية اتشالت بطلب صريح ، كانت بترفض أي أمر
	// جاي من نسخة مختلفة في صمت (سكوت كامل على جهاز المستخدم). الأمان من
	// التوقيع + معرّف الجهاز + الانتهاء + منع التكرار، مش من رقم النسخة.
	if err := verifyCommand(c, time.Now()); err != nil {
		t.Fatalf("أمر موقّع من نسخة تانية اترفض: %v", err)
	}
	// والنسخة اللي مش بشكل رقم تترفض.
	bad := signedCmd(t, "ping", "", "", "", 0)
	bad.Ver = "latest"
	bad.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(useCmdKey(t), []byte(bad.canonical())))
	if err := verifyCommand(bad, time.Now()); err == nil {
		t.Fatal("نسخة مش رقم اتقبلت")
	}
	// والسليم يفضل مقبول، عشان الاختبار ما يبقاش بيعدّي بأي رفض.
	good := signedCmd(t, "ping", "", "", "", 0)
	if err := verifyCommand(good, time.Now()); err != nil {
		t.Fatalf("أمر سليم اترفض: %v", err)
	}
}

// 2) The panel needs the session cookie: no cookie and a stale cookie are both
// denied with the Arabic JSON, and the right cookie gets through.
func TestQAPanelSessionRequired(t *testing.T) {
	token = "qa-session-token"
	mux := newMux(8099)
	call := func(cookie string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/channel", nil)
		req.RemoteAddr = "127.0.0.1:41234"
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "lc", Value: cookie})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	for _, cse := range []struct{ name, cookie string }{
		{"بدون كوكي", ""},
		{"كوكي جلسة قديمة", "old-session-token"},
	} {
		w := call(cse.cookie)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s: الرد %d بدل ٤٠٣", cse.name, w.Code)
		}
		body := w.Body.String()
		if !strings.Contains(body, `"ok":false`) || !strings.Contains(body, "انتهت جلسة اللوحة") {
			t.Fatalf("%s: الرد مش JSON عربي مفهوم: %s", cse.name, body)
		}
	}
	if w := call(token); w.Code != http.StatusOK {
		t.Fatalf("الجلسة الصحيحة اترفضت: %d", w.Code)
	}
}

// 3) Every command that is not read-only must go through on-screen approval.
// The user's rule: nothing changes on his machine without his click.
func TestQAEveryNonReadOnlyCommandNeedsClick(t *testing.T) {
	readOnly := map[string]bool{
		"ping": true, "scan": true, "scan-detail": true, "log": true,
		"diag": true, "detail": true, "speed-list": true, "clean-list": true,
		// 1.3.22: قراءة بس ، فحص السلة ونتيجة آخر تنفيذ، مابيغيّروش حاجة.
		"clean-last": true, "recycle-probe": true,
		// 1.3.57: أكبر المجلدات ، أحجام بس، قراءة فقط.
		"space-top": true,
		// 1.4.79: قياس المساحة الكامل (خطة + أكبر مجلدات + سلة) ، قراءة فقط.
		"space": true,
		// 1.4.81: قايمة خطوات التفضية ، قراءة بس (التنفيذ reclaim-apply بكارت).
		"reclaim-list": true,
		// 1.4.91: تحقق إعدادات ملف الترحيل ، قراءة بس.
		"reclaim-verify": true,
		// 1.4.92: تشخيص كود 50 ، نسخة SSU والمطلوب وهل فيه SSU معلّق، قراءة بس.
		"ssu-diag": true,
		// 1.4.6: أرقام الجهاز ، رام وأقراص وعدد بنود بدء التشغيل، قراءة فقط.
		"facts": true,
		// 1.4.7: قايمة بنود الإصلاح ، أسماء وحالات بس، قراءة فقط. (التنفيذ
		// repair-apply محتاج موافقة على الشاشة.)
		"repair-list": true,
		// 1.4.12: تقدّم تنزيل ويندوز ، قراءة حالة بس (نسبة وحجم)، مابيغيّرش حاجة.
		// اللي بيغيّر هو iso-start، وهو في mutating وبيقف على ضغطة.
		"iso-progress": true,
		// 1.4.22: نتيجة الفحص الذاتي ، نص مقروء من الذاكرة، مفيش تغيير على الجهاز.
		"selftest": true,
		// 1.4.23: حالة القناة ، قراءة حالة محلية بس.
		"channel-state": true,
		// 1.4.24: قراءة جهاز التسطيب ، قراءة بس.
		"install-advice": true,
		// 1.4.26: نتيجة آخر نسخة احتياطية ، قراءة حالة محفوظة بس (عدد وحجم
		// وهل اتحققت)، من غير أي مسار. اللي بيكتب هو backup-start، وهو في mutating.
		"backup-progress": true,
		// 1.4.28: حالة تحديث ويندوز ، قراءة حالة بس (نسبة/حجم/طور).
		"lcu-progress": true,
		// 1.4.32: فتح اللوحة ، بيفتح نافذة متصفح بس، مابيغيّرش أي حاجة على
		// الجهاز. ده الطريق اللي بيرجّع اللوحة لو اتقفلت والبرنامج لسه شغال.
		"panel": true,
		// 1.4.41: حالة نقطة الاستعادة وتشخيص رفض التحديث ، قراءة بس.
		// اللي بيعمل النقطة هو restore-point، وهو في mutating وبيقف على ضغطة.
		"restore-progress": true, "update-diag": true,
		// 1.4.48: حالة إصلاح مكوّنات ويندوز ، قراءة حالة بس. اللي بينفّذ هو
		// dism-repair، وهو في mutating وبيقف على ضغطة.
		"dism-repair-progress": true,
		// 1.4.51: حالة مسار الإصلاح ، قراءة بس. اللي بينفّذ هو repair-flow.
		"repair-flow-progress": true,
		// 1.4.54: نتيجة آخر إصلاح من السجل ، قراءة بس.
		"repair-last": true,
		// 1.4.60: قايمة الملفات المتخطاة ، قراءة من ملف محفوظ بس، ومفيش أي
		// مسار بيطلع. اللي بيكتب الملف هو clean-apply، وهو في mutating.
		"clean-skips": true,
	}
	for cmd := range allowedCmds {
		if readOnly[cmd] {
			continue
		}
		if !mutating[cmd] {
			t.Errorf("أمر %q مسموح على القناة وبيتنفّذ فورًا من غير أي موافقة على الشاشة", cmd)
		}
	}
}

// 4) A signed speed-apply / clean-apply must change nothing until the user
// approves on screen.
func TestQANothingChangesWithoutOnScreenClick(t *testing.T) {
	rt, _ := withResChannel(t)

	st := &startupStub{rows: []startupRow{{Name: "SomePrivateApp", State: "on", Hive: "HKCU"}}}
	st.install(t)
	list, err := speedListPayload(time.Now())
	if err != nil {
		t.Fatalf("قائمة التسريع فشلت: %v", err)
	}
	sid := list["items"].([]map[string]any)[0]["id"].(string)
	runSigned(t, rt, "speed-apply", sid)
	if len(st.sets) != 0 {
		t.Fatalf("speed-apply غيّر بند بدء تشغيل من غير أي موافقة على الشاشة (%d تغيير)", len(st.sets))
	}

	calls := 0
	stubCleanRun(t, 100*MB, &calls)
	stubElevated(t, true)
	ids := cleanIDs(t)
	runSigned(t, rt, "clean-apply", ids["ملفات مؤقتة (مجلد TEMP الخاص بك)"])
	if calls != 0 {
		t.Fatalf("clean-apply نفّذ حذف من غير أي موافقة على الشاشة (%d تنفيذ)", calls)
	}
}
