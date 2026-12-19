package main

// الصلاحية المؤقتة للتنفيذ (1.4.7): المستخدم بيفتح صلاحية بمدة، وفي خلالها
// أوامر التنظيف والتسريع بتتنفّذ لوحدها من غير ما يسأل كل مرة. التنظيف
// حذفه نهائي — مفيش رجوع — والوصف في الواجهة بيقول ده صريح.
//
// القواعد الثابتة:
//   - مقفولة افتراضيًا في أي تثبيت جديد، والفتح بضغطته هو.
//   - وقت الانتهاء مطلق ومحفوظ على القرص، والتحقق منه لحظة التنفيذ نفسها.
//   - بعد الانتهاء: رفض بسبب عربي واضح + الإعداد بيتقفل ويتكتب على القرص.
//   - لو البرنامج اتقفل وفتح بعد الانتهاء، الصلاحية بتتقفل قبل ما القناة تسمع.
//   - بنود مالهاش رجوع (السلة، Windows.old، $WINDOWS.~BT، MSOCache)، وتحديث
//     البرنامج، وإعادة التشغيل: خارج الصلاحية نهائيًا ومحتاجة ضغطته.
//   - كل تنفيذ تلقائي بيتسجل بوقته وبأمره.

import (
	"strings"
	"time"
)

const (
	execGrantDefault = 4 * time.Hour
	execGrantMin     = 15 * time.Minute
	execGrantMax     = 12 * time.Hour
)

// execGrantRunnable: الأوامر اللي ممكن تمشي تحت الصلاحية. أي حاجة تانية
// (تحديث البرنامج، إعادة التشغيل) محتاجة ضغطته دايمًا.
func execGrantRunnable(cmd string) bool {
	return cmd == "clean-apply" || cmd == "speed-apply"
}

// grantUntil: وقت الانتهاء المحفوظ على القرص. صفر = مفيش وقت سليم.
func grantUntil() time.Time {
	s := strings.TrimSpace(appCfg.ExecGrantUntil)
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// grantActive: الصلاحية شغالة فعلًا دلوقتي؟
func grantActive(now time.Time) bool {
	if !appCfg.ExecGrantOn {
		return false
	}
	u := grantUntil()
	return !u.IsZero() && now.Before(u)
}

// grantOpen: فتح الصلاحية بمدة. بيرجع سبب الرفض لو المدة مش مسموحة.
func grantOpen(d time.Duration, now time.Time) string {
	if d < execGrantMin || d > execGrantMax {
		return "المدة لازم تكون بين ١٥ دقيقة و١٢ ساعة"
	}
	appCfg.ExecGrantOn = true
	appCfg.ExecGrantUntil = now.Add(d).UTC().Format(time.RFC3339)
	saveConfig()
	logEv("grant-open", map[string]any{"until": appCfg.ExecGrantUntil})
	return ""
}

// grantClose: قفل فوري، ومحفوظ على القرص.
func grantClose() {
	appCfg.ExecGrantOn = false
	appCfg.ExecGrantUntil = ""
	saveConfig()
	logEv("grant-close", nil)
}

// grantResetIfExpired: عند الإقلاع — صلاحية فات وقتها بتتقفل وتتكتب على القرص
// قبل ما القناة تبدأ تسمع. بترجع true لو قفلت حاجة.
func grantResetIfExpired(now time.Time) bool {
	if !appCfg.ExecGrantOn {
		return false
	}
	if u := grantUntil(); !u.IsZero() && now.Before(u) {
		return false
	}
	grantClose()
	return true
}

// grantStatus: حالة الصلاحية للعرض في الواجهة.
func grantStatus(now time.Time) map[string]any {
	u := grantUntil()
	out := map[string]any{
		"autorun":      autoRunOn(),
		"on":           appCfg.ExecGrantOn,
		"active":       grantActive(now),
		"defaultHours": int(execGrantDefault.Hours()),
	}
	if !u.IsZero() {
		out["until"] = u.UTC().Format(time.RFC3339)
		out["until_local"] = u.Local().Format("03:04 م")
		left := int(u.Sub(now).Minutes())
		if left < 0 {
			left = 0
		}
		out["left_min"] = left
	}
	return out
}

// grantAllows: هل الأمر ده ينفّذ تلقائيًا دلوقتي؟ السبب بيرجع لو رفضنا وهو
// محتاج يتقال للمستخدم (مش كل رفض بيتقال: أمر مش من نوع الصلاحية بيرجع صامت).
func grantAllows(c *command, now time.Time) (bool, string) {
	if c == nil || !execGrantRunnable(c.Cmd) {
		return false, ""
	}
	// 1.4.61: المفتاح الدائم «نفّذ من غير ما تسألني» بيسري بنفس القيود بالظبط
	// (بنود التنظيف والتسريع بس، ومالهاش رجوع). من غيره، الصلاحية المؤقتة زي ما هي.
	if autoRunOn() {
		return grantItemChecks(c, now)
	}
	if !appCfg.ExecGrantOn {
		return false, ""
	}
	u := grantUntil()
	if u.IsZero() {
		// صلاحية مفتوحة من غير وقت = مفيش صلاحية. بتتقفل بدل ما تفضل مفتوحة.
		grantClose()
		return false, "الصلاحية المؤقتة كانت مفتوحة من غير وقت انتهاء، فاتقفلت. افتحها من جديد بمدة."
	}
	if !now.Before(u) {
		// التحقق هنا لحظة التنفيذ نفسها، مش لحظة العرض.
		grantClose()
		logEv("grant-expired", map[string]any{"until": u.UTC().Format(time.RFC3339)})
		return false, "الصلاحية المؤقتة انتهت الساعة " + u.Local().Format("03:04 م") + "، فالأمر ده محتاج ضغطتك."
	}
	return grantItemChecks(c, now)
}

// grantItemChecks: نفس فحص البنود لأي تنفيذ تلقائي — مفتاح أو صلاحية.
func grantItemChecks(c *command, now time.Time) (bool, string) {
	ids, err := parseApplyIDs(c.Arg, reApplyID)
	if err != nil || len(ids) == 0 {
		return false, "الأمر من غير بنود معروفة، فمحتاج ضغطتك."
	}
	for _, id := range ids {
		t, ok := issueGet(id, now)
		if !ok {
			return false, "بند في الأمر انتهت صلاحيته، فالأمر محتاج ضغطتك."
		}
		if t.Kind != "clean" {
			continue
		}
		ci, ok := findItem(t.Key)
		if !ok || ci.Strong || ci.Special == "recycle" || channelBlockedClean[ci.ID] {
			return false, "فيه بند مالهوش رجوع (" + t.Label + ")، وده محتاج ضغطتك."
		}
	}
	return true, ""
}
