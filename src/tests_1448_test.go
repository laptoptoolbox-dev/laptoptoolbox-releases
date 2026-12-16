package main

// 1.4.48: خروج كامل تلقائي عند عدم الاستخدام، مفتاح «خليك شغال»،
// وكارت الموافقة مايقصّش النص ومايكررش العنوان، ونص dism الكامل في التشخيص.

import (
	"strings"
	"testing"
	"time"
)

// ١) الخروج بعد ١٥ دقيقة، والإشعار قبلها بدقيقة على الأقل.
func Test1448IdleExitTiming(t *testing.T) {
	if idleExitAfter != 15*time.Minute {
		t.Fatalf("الخروج المفروض بعد ١٥ دقيقة، وهو %v", idleExitAfter)
	}
	if idleExitAfter-idleNoticeAt < time.Minute {
		t.Fatalf("الإشعار لازم يكون قبل الخروج بدقيقة على الأقل، الفرق %v", idleExitAfter-idleNoticeAt)
	}
	if idleLeft(idleExitAfter) != 0 || idleLeft(idleExitAfter+time.Minute) != 0 {
		t.Fatal("بعد الميعاد لازم الباقي صفر")
	}
	if idleLeft(0) != int(idleExitAfter.Seconds()) {
		t.Fatal("من أول لحظة الباقي لازم يكون المدة كاملة")
	}
}

// ٢) المفتاح بيوقف الخروج، والسطر بيقول إن البرنامج المقفول مابيستقبلش أوامر.
func Test1448KeepAliveStopsExitAndSaysWhy(t *testing.T) {
	keep := idleExitLine(true, 3*time.Hour)
	if !strings.Contains(keep, "هيفضل شغال") {
		t.Fatalf("سطر المفتاح مش واضح: %s", keep)
	}
	off := idleExitLine(false, 0)
	if !strings.Contains(off, "مش بيستقبل أوامر عن بُعد") {
		t.Fatalf("السطر لازم يقول إن البرنامج المقفول مابيستقبلش أوامر: %s", off)
	}
	warn := idleExitLine(false, idleNoticeAt+30*time.Second)
	if !strings.Contains(warn, "هيقفل خلال") {
		t.Fatalf("سطر الإشعار مش بيقول باقي قد إيه: %s", warn)
	}
	if !strings.Contains(warn, "خليك شغال") {
		t.Fatalf("الإشعار لازم يدل على المفتاح: %s", warn)
	}
}

// ٣) الحالة للوحة فيها المفتاح والإشعار، ومابتدّعيش إن فيه شغل لما مفيش.
func Test1448IdleExitStateShape(t *testing.T) {
	st := idleExitState()
	for _, k := range []string{"keep", "idleSecs", "leftSecs", "notice", "busy", "line"} {
		if _, ok := st[k]; !ok {
			t.Fatalf("الحالة ناقصة %q", k)
		}
	}
	if _, ok := st["notice"].(bool); !ok {
		t.Fatal("notice لازم يكون bool")
	}
}

// ٤) كارت الموافقة: ٤٠٠ حرف وشيل تكرار العنوان — النص بقى ٢٠٧ حرف ومكانش بيظهر كامل.
func Test1448ApprovalCardNotTruncated(t *testing.T) {
	js := uiFileForTest(t, "app.js")
	if strings.Contains(js, "slice(0, 200)") {
		t.Fatal("لسه بيقصّ عند ٢٠٠ حرف")
	}
	if !strings.Contains(js, "slice(0, 400)") {
		t.Fatal("مفيش قص عند ٤٠٠ حرف")
	}
	if !strings.Contains(js, "stripCardTitle(it.preview") {
		t.Fatal("مفيش شيل لتكرار العنوان في الكارت")
	}
}

// ٥) النص التفصيلي لتفعيل الحماية أطول من ٢٠٠ حرف — ده سبب الإصلاح نفسه.
func Test1448EnableContentLongerThanOldLimit(t *testing.T) {
	if n := len([]rune(pendingContent(&command{Cmd: "restore-enable"}))); n <= 200 {
		t.Fatalf("النص %d حرف بس — المفروض أطول من الحد القديم", n)
	}
}

// ٦) التشخيص بيبعت نص dism الطويل (١٢٠٠) مش ١٢٠.
func Test1448DiagSendsLongDismText(t *testing.T) {
	long := strings.Repeat("x", 900)
	s := summaryText(&command{Cmd: "update-diag"},
		map[string]any{"ok": false, "failCode": 50, "failText": long, "packages": int(64)}, true, "")
	if len([]rune(s)) < 700 {
		t.Fatalf("نص dism لسه بيتقصّر: %d حرف", len([]rune(s)))
	}
}

// ٧) التحديث الذاتي من اللوحة بيقفل ويفتح لوحده — النص بيقول كده للمستخدم.
func Test1448UpdateCopySaysItRestarts(t *testing.T) {
	js := uiFileForTest(t, "app.js")
	if strings.Contains(js, "التثبيت بعد ما تقفل البرنامج") {
		t.Fatal("النص لسه بيطلب من المستخدم يقفل البرنامج بنفسه")
	}
	if !strings.Contains(js, "هيقفل دلوقتي لحظة ويفتح لوحده") {
		t.Fatal("النص مش بيقول إن البرنامج بيعيد تشغيل نفسه")
	}
}

// uiFileForTest: محتوى ملف من واجهة اللوحة المدمجة (نفس اللي بيتشحن في الـexe).
func uiFileForTest(t *testing.T, name string) string {
	t.Helper()
	b, err := uiFS.ReadFile("ui/" + name)
	if err != nil {
		t.Fatalf("مش قادر أقرا ui/%s: %v", name, err)
	}
	return string(b)
}

// ٨) خطوة الإصلاح بتتقري من الأمر، وأي حاجة تانية تترفض.
func Test1448DismRepairArg(t *testing.T) {
	for _, in := range []string{"step=sfc", "sfc", " STEP=SFC "} {
		if got, err := dismRepairArg(in); err != nil || got != dismStepSFC {
			t.Fatalf("%q المفروض sfc، رجع %q (%v)", in, got, err)
		}
	}
	for _, in := range []string{"step=restorehealth", "restorehealth"} {
		if got, err := dismRepairArg(in); err != nil || got != dismStepHeal {
			t.Fatalf("%q المفروض restorehealth، رجع %q (%v)", in, got, err)
		}
	}
	for _, in := range []string{"", "step=", "dism", "sfc /scannow"} {
		if _, err := dismRepairArg(in); err == nil {
			t.Fatalf("%q المفروض يترفض", in)
		}
	}
}

// ٩) البوابة: مفيش نت = وقوف قبل dism، والخطوة المحلية مابتتأثرش.
func Test1448DismNetGate(t *testing.T) {
	old := netProbe
	defer func() { netProbe = old }()

	netProbe = func(string, time.Duration) string { return "الاتصال فشل: timeout" }
	why := dismNetGate(dismStepHeal)
	if why == "" {
		t.Fatal("restorehealth من غير نت لازم يقف")
	}
	if !strings.Contains(why, "Windows Update") || !strings.Contains(why, "مفيش أي حاجة اتغيّرت") {
		t.Fatalf("سبب الوقوف مش واضح: %s", why)
	}
	if why := dismNetGate(dismStepSFC); why != "" {
		t.Fatalf("sfc محلي ومابيتوقفش على النت: %s", why)
	}

	netProbe = func(string, time.Duration) string { return "" }
	if why := dismNetGate(dismStepHeal); why != "" {
		t.Fatalf("فيه نت، المفروض يكمّل: %s", why)
	}
}

// ١٠) كارت الموافقة بيقول الحقيقة: dism بيسحب من Windows Update وبياخد ١٥–٤٠ دقيقة.
func Test1448DismRepairApprovalTexts(t *testing.T) {
	heal := pendingContent(&command{Cmd: "dism-repair", Arg: "step=restorehealth"})
	for _, want := range []string{"restorehealth", "Windows Update", "١٥–٤٠", "ريستارت", "مفيش أي ملف من ملفاتك بيتمسح"} {
		if !strings.Contains(heal, want) {
			t.Fatalf("نص dism ناقص %q: %s", want, heal)
		}
	}
	preview := pendingPreview(&command{Cmd: "dism-repair", Arg: "step=restorehealth"})
	if !strings.Contains(preview, "Windows Update") || !strings.Contains(preview, "١٥–٤٠") {
		t.Fatalf("معاينة dism ناقصة: %s", preview)
	}
	sfc := pendingContent(&command{Cmd: "dism-repair", Arg: "step=sfc"})
	if !strings.Contains(sfc, "sfc /scannow") || !strings.Contains(sfc, "مابيحتاجش إنترنت") {
		t.Fatalf("نص sfc ناقص: %s", sfc)
	}
}
