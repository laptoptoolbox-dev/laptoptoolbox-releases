package main

// اختبارات الصلاحية المؤقتة (1.4.7).
// أهم اختبار هنا: أمر بعد وقت الانتهاء بثانية واحدة لازم يترفض.

import (
	"strings"
	"testing"
	"time"
)

func withGrant(t *testing.T, on bool, until time.Time) {
	t.Helper()
	oldOn, oldUntil := appCfg.ExecGrantOn, appCfg.ExecGrantUntil
	appCfg.ExecGrantOn = on
	appCfg.ExecGrantUntil = ""
	if !until.IsZero() {
		appCfg.ExecGrantUntil = until.UTC().Format(time.RFC3339)
	}
	t.Cleanup(func() { appCfg.ExecGrantOn, appCfg.ExecGrantUntil = oldOn, oldUntil })
}

func TestGrantOffByDefault(t *testing.T) {
	withGrant(t, false, time.Time{})
	now := time.Now()
	if grantActive(now) {
		t.Fatal("الصلاحية شغالة من غير ما حد يفتحها")
	}
	c, _ := pendingCleanCmd(t, "usertemp")
	if ok, _ := grantAllows(c, now); ok {
		t.Fatal("أمر اتنفّذ تلقائيًا والصلاحية مقفولة")
	}
}

func TestGrantAllowsReversibleClean(t *testing.T) {
	now := time.Now()
	withGrant(t, true, now.Add(time.Hour))
	c, _ := pendingCleanCmd(t, "usertemp", "wintemp")
	ok, why := grantAllows(c, now)
	if !ok {
		t.Fatalf("الصلاحية شغالة والأمر اترفض: %s", why)
	}
}

// بند مالهوش رجوع مبيتنفّذش تلقائيًا مهما كانت الصلاحية شغالة.
func TestGrantRefusesIrreversibleItem(t *testing.T) {
	now := time.Now()
	withGrant(t, true, now.Add(time.Hour))
	c, _ := pendingCleanCmd(t, "usertemp", "recycle")
	ok, why := grantAllows(c, now)
	if ok {
		t.Fatal("بند مالهوش رجوع اتنفّذ تلقائيًا")
	}
	if !strings.Contains(why, "مالهوش رجوع") {
		t.Fatalf("السبب مش واضح: %q", why)
	}
}

// الاختبار اللي بيحكم: بعد الانتهاء بثانية = رفض، والإعداد بيتقفل على القرص.
func TestGrantOneSecondAfterExpiryIsRefused(t *testing.T) {
	now := time.Now()
	withGrant(t, true, now.Add(-time.Second))
	c, _ := pendingCleanCmd(t, "usertemp")
	ok, why := grantAllows(c, now)
	if ok {
		t.Fatal("أمر اتنفّذ بعد ما الصلاحية انتهت بثانية")
	}
	if !strings.Contains(why, "انتهت") {
		t.Fatalf("السبب مش واضح: %q", why)
	}
	if appCfg.ExecGrantOn {
		t.Fatal("الصلاحية فضلت مفتوحة في الإعدادات بعد الانتهاء")
	}
	if appCfg.ExecGrantUntil != "" {
		t.Fatalf("وقت الانتهاء فضل محفوظ: %q", appCfg.ExecGrantUntil)
	}
}

// آخر ثانية قبل الانتهاء لسه شغالة.
func TestGrantJustBeforeExpiryStillWorks(t *testing.T) {
	now := time.Now()
	withGrant(t, true, now.Add(2*time.Second))
	c, _ := pendingCleanCmd(t, "usertemp")
	if ok, why := grantAllows(c, now); !ok {
		t.Fatalf("الصلاحية لسه باقي لها ثانيتين واترفضت: %s", why)
	}
}

// إعادة التشغيل بعد الانتهاء بتقفل الصلاحية قبل ما القناة تسمع.
func TestGrantResetOnStartupAfterExpiry(t *testing.T) {
	now := time.Now()
	withGrant(t, true, now.Add(-time.Minute))
	if !grantResetIfExpired(now) {
		t.Fatal("الصلاحية المنتهية ماتقفلتش عند الإقلاع")
	}
	if appCfg.ExecGrantOn {
		t.Fatal("الصلاحية لسه مفتوحة بعد الإقلاع")
	}
}

// صلاحية مفتوحة من غير وقت انتهاء = مفيش صلاحية.
func TestGrantWithoutUntilIsClosed(t *testing.T) {
	withGrant(t, true, time.Time{})
	c, _ := pendingCleanCmd(t, "usertemp")
	if ok, _ := grantAllows(c, time.Now()); ok {
		t.Fatal("صلاحية من غير وقت انتهاء اشتغلت")
	}
	if appCfg.ExecGrantOn {
		t.Fatal("الصلاحية ماتقفلتش")
	}
}

// تحديث البرنامج وإعادة التشغيل خارج الصلاحية نهائيًا.
func TestGrantNeverCoversUpdateOrRestart(t *testing.T) {
	now := time.Now()
	withGrant(t, true, now.Add(time.Hour))
	for _, cmd := range []string{"update", "restart"} {
		c := &command{ID: "x", Cmd: cmd}
		if ok, _ := grantAllows(c, now); ok {
			t.Fatalf("الأمر %s اتنفّذ تلقائيًا تحت الصلاحية", cmd)
		}
	}
}

// الاختبار اللي بيحكم من بره الدالة: أمر بيوصل على القناة والصلاحية شغالة
// بيتنفّذ تلقائيًا، ومابيفضلش مستني موافقة.
func TestGrantAutoRunsThroughChannel(t *testing.T) {
	rt, _ := withResChannel(t)
	stubElevated(t, true)
	calls := 0
	stubCleanRun(t, 100*MB, &calls)
	ids := cleanIDs(t)
	id := idOf(t, ids, "usertemp")
	if id == "" {
		t.Fatal("مفيش معرّف للبند")
	}
	withGrant(t, true, time.Now().Add(time.Hour))

	runSigned(t, rt, "clean-apply", id)
	if n := len(chanPendingList()); n != 0 {
		t.Fatalf("الأمر فضل مستني موافقة (%d) والصلاحية شغالة", n)
	}
	if calls != 1 {
		t.Fatalf("البند اتنفّذ %d مرة، والمتوقع مرة واحدة", calls)
	}
}

// ونفس الأمر بعد ما الصلاحية تنتهي: مابيتنفّذش، وبيقف على موافقة.
func TestGrantExpiredCommandWaitsForApproval(t *testing.T) {
	rt, _ := withResChannel(t)
	stubElevated(t, true)
	calls := 0
	stubCleanRun(t, 100*MB, &calls)
	ids := cleanIDs(t)
	id := idOf(t, ids, "usertemp")
	withGrant(t, true, time.Now().Add(-time.Second))

	runSigned(t, rt, "clean-apply", id)
	if calls != 0 {
		t.Fatalf("أمر اتنفّذ بعد انتهاء الصلاحية (%d مرة)", calls)
	}
	if n := len(chanPendingList()); n != 1 {
		t.Fatalf("الأمر مش مستني موافقة (%d)، والمفروض يفضل مستني", n)
	}
}

// المدة لازم تكون في المدى المعقول.
func TestGrantOpenValidatesDuration(t *testing.T) {
	withGrant(t, false, time.Time{})
	now := time.Now()
	if why := grantOpen(5*time.Minute, now); why == "" {
		t.Fatal("مدة ٥ دقايق اتقبلت")
	}
	if appCfg.ExecGrantOn {
		t.Fatal("الصلاحية اتفتحت بمدة مرفوضة")
	}
	if why := grantOpen(execGrantDefault, now); why != "" {
		t.Fatalf("٤ ساعات اترفضت: %s", why)
	}
	if !grantActive(now) {
		t.Fatal("الصلاحية مش شغالة بعد الفتح")
	}
	if u := grantUntil(); u.Sub(now) < execGrantDefault-time.Minute {
		t.Fatalf("وقت الانتهاء مش مظبوط: %v", u)
	}
}
