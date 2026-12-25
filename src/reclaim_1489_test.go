package main

// 1.4.89 — بوابة الجودة على 1.4.88: البند كان بيرجّع «تم» وملف الترحيل لسه
// متظبط على C. السبب: السكربت كان بيتحقق من وجود إعداد D بس، وكان بيبلع فشل
// إزالة إعداد قرص النظام. الاختبارات دي بتفشل على السلوك القديم (كان بيعتبر
// "PAGEFILE_SET" نجاح كفاية) وبتقبل بس النقل المتحقق من المصدرين.

import (
	"strings"
	"testing"
	"time"
)

// الحكم: أي إعداد لقرص النظام لسه موجود (في ويندوز أو في الريجستري) = فشل.
func TestPagefileVerdictRejectsSystemDriveStillSet(t *testing.T) {
	cases := map[string]string{
		"رد 1.4.88 القديم من غير أي تحقق": "PAGEFILE_SET",
		"إعداد C في الاتنين":              "PF ond=1 onc=1 regd=1 regc=1",
		"إعداد C في الريجستري بس":         "PF ond=1 onc=0 regd=1 regc=1",
	}
	for name, out := range cases {
		if err := pagefileVerdict(out); err == nil {
			t.Fatalf("%s: قبل رد مفيهوش نقل حقيقي: %q", name, out)
		}
	}
}

// الحكم: النقل مقبول بس لما إعداد قرص النظام يختفي من المصدرين وإعداد D يظهر.
func TestPagefileVerdictAcceptsOnlyCleanMove(t *testing.T) {
	if err := pagefileVerdict("PF ond=1 onc=0 regd=1 regc=0"); err != nil {
		t.Fatalf("نقل نضيف اترفض: %v", err)
	}
	// 1.4.90: الملف الشغال على C بيفضل لحد الريستارت، والإعداد هو الحكم.
	if err := pagefileVerdict("PF ond=1 onc=1 regd=1 regc=0"); err != nil {
		t.Fatalf("إعداد متنقل وملف شغال اترفض: %v", err)
	}
	// فشل الإزالة لازم يوصل بنصه، مش يتحول لنجاح.
	err := pagefileVerdict("ERR:إزالة إعداد قرص النظام فشلت: Access is denied")
	if err == nil || !strings.Contains(err.Error(), "Access is denied") {
		t.Fatalf("سبب ويندوز لازم يوصل: %v", err)
	}
	// مفيش إعداد D بعد الأمر = فشل.
	if err := pagefileVerdict("PF ond=0 onc=0 regd=0 regc=0"); err == nil {
		t.Fatal("مفيش إعداد D ومفيش فشل")
	}
}

// المسار الحقيقي: نفس اللي بيتنفّذ على الجهاز، بالرد اللي ويندوز بيرجّعه.
// على السلوك القديم (1.4.88) الاختبار ده بيفشل، لأن res.OK كانت true.
func TestReclaimRunPagefileFailsWhenSystemDriveStays(t *testing.T) {
	oldWin, oldElev, oldRaw, oldSize := reclaimOnWindows, reclaimElevated, reclaimPSRaw, pagefileSize
	t.Cleanup(func() {
		reclaimOnWindows, reclaimElevated, reclaimPSRaw, pagefileSize = oldWin, oldElev, oldRaw, oldSize
	})
	reclaimOnWindows = func() bool { return true }
	reclaimElevated = func() bool { return true }
	pagefileSize = func() (int64, string, bool) { return 2415919104, "", true }

	reclaimPSRaw = func(string, time.Duration) (string, int) {
		return "PF ond=1 onc=1 regd=1 regc=1", 0
	}
	res := reclaimRunOne("pagefile-d")
	if res.OK {
		t.Fatalf("إعداد قرص النظام لسه موجود والبرنامج قال «تم»: %+v", res)
	}
	if !strings.Contains(res.Why, "قرص النظام") {
		t.Fatalf("السبب لازم يقول إن إعداد قرص النظام لسه موجود: %q", res.Why)
	}
	if !strings.Contains(strings.Join(res.Steps, " | "), "onc=1") {
		t.Fatalf("الخطوات لازم تعرض تحقق ويندوز: %v", res.Steps)
	}
}

// والنقل النضيف: «تم» بس مع تحقق ظاهر، وقالب الريستارت، ومن غير ادّعاء مساحة.
func TestReclaimRunPagefileCleanMoveSaysReboot(t *testing.T) {
	oldWin, oldElev, oldRaw, oldSize := reclaimOnWindows, reclaimElevated, reclaimPSRaw, pagefileSize
	t.Cleanup(func() {
		reclaimOnWindows, reclaimElevated, reclaimPSRaw, pagefileSize = oldWin, oldElev, oldRaw, oldSize
	})
	reclaimOnWindows = func() bool { return true }
	reclaimElevated = func() bool { return true }
	pagefileSize = func() (int64, string, bool) { return 2415919104, "", true }
	reclaimPSRaw = func(string, time.Duration) (string, int) {
		return "PF ond=1 onc=0 regd=1 regc=0", 0
	}
	res := reclaimRunOne("pagefile-d")
	if !res.OK {
		t.Fatalf("نقل نضيف اتقال عليه فشل: %s", res.Why)
	}
	steps := strings.Join(res.Steps, " | ")
	if !strings.Contains(steps, "onc=0") {
		t.Fatalf("التحقق مش ظاهر في الخطوات: %v", res.Steps)
	}
	if !res.NeedsReboot {
		t.Fatal("نقل ملف الترحيل لازم يقول إنه محتاج ريستارت")
	}
	if !strings.Contains(steps, "ريستارت") {
		t.Fatalf("الخطوات لازم تقول إن المساحة بتتحرر بعد الريستارت: %v", res.Steps)
	}
	if res.Freed != 0 {
		t.Fatalf("مفيش مساحة اتفرّجت قبل الريستارت، والبرنامج قال %d", res.Freed)
	}
}

// السكربت نفسه: ممنوع يبلع فشل إزالة إعداد قرص النظام، ولازم يتحقق من الريجستري.
func TestPagefileScriptDoesNotSwallowRemovalFailure(t *testing.T) {
	src := pagefileMoveScript()
	if !strings.Contains(src, "$c0 | Remove-CimInstance -ErrorAction Stop") {
		t.Fatal("إزالة إعداد قرص النظام لازم تكون بـStop وبتقول فشلها")
	}
	if !strings.Contains(src, "ROLLBACK") {
		t.Fatal("لازم رجوع لو التحقق فشل")
	}
	if !strings.Contains(src, "PagingFiles") {
		t.Fatal("لازم يتحقق من PagingFiles في الريجستري")
	}
	if !strings.Contains(src, "onc=") || !strings.Contains(src, "regc=") {
		t.Fatalf("لازم يرجّع عدّادات التحقق: %q", src)
	}
}

// الاختبار اللي بيمسك العيب نفسه: رد بالسكربت القديم ("PAGEFILE_SET" من غير
// أي تحقق من قرص النظام) لازم يتقال عليه فشل. على 1.4.88 الاختبار ده بيفشل،
// لأن res.OK كانت true بمجرد ما الكلمة تظهر في الرد.
func TestReclaimRunPagefileRejectsOldStyleSuccess(t *testing.T) {
	oldWin, oldElev, oldRaw, oldSize := reclaimOnWindows, reclaimElevated, reclaimPSRaw, pagefileSize
	t.Cleanup(func() {
		reclaimOnWindows, reclaimElevated, reclaimPSRaw, pagefileSize = oldWin, oldElev, oldRaw, oldSize
	})
	reclaimOnWindows = func() bool { return true }
	reclaimElevated = func() bool { return true }
	pagefileSize = func() (int64, string, bool) { return 2415919104, "", true }
	reclaimPSRaw = func(string, time.Duration) (string, int) { return "PAGEFILE_SET", 0 }
	res := reclaimRunOne("pagefile-d")
	if res.OK {
		t.Fatalf("رد مفيهوش تحقق من قرص النظام اتحسب «تم»: %+v", res)
	}
	if res.Why == "" {
		t.Fatal("فشل من غير سبب")
	}
}

// 1.4.89: الإسبات — الأمر اللي ويندوز رفضه ممنوع يتحول لنجاح.
func TestHibernateRefusedIsNotSuccess(t *testing.T) {
	oldWin, oldElev, oldRaw, oldHib := reclaimOnWindows, reclaimElevated, reclaimPSRaw, hibernateSize
	t.Cleanup(func() {
		reclaimOnWindows, reclaimElevated, reclaimPSRaw, hibernateSize = oldWin, oldElev, oldRaw, oldHib
	})
	reclaimOnWindows = func() bool { return true }
	reclaimElevated = func() bool { return true }
	hibernateSize = func() (int64, string, bool) { return 1610612736, "", true }
	reclaimPSRaw = func(string, time.Duration) (string, int) { return "PWRFAIL=1", 1 }
	res := reclaimRunOne("hibernate-off")
	if res.OK {
		t.Fatalf("أمر ويندوز فشل والبرنامج قال تم: %+v", res)
	}
	if !strings.Contains(res.Why, "رفض") {
		t.Fatalf("السبب لازم يقول إن ويندوز رفض: %q", res.Why)
	}
}

// المسار السعيد: قبل ١.٥ جيجا مقاس → الأمر نجح → الملف اتشال → بعد صفر مقاس.
// لازم «تم» و«اتفرّج» = الحجم اللي قبل بالظبط.
func TestHibernateHappyPathMeasuresFreed(t *testing.T) {
	oldWin, oldElev, oldRaw, oldHib := reclaimOnWindows, reclaimElevated, reclaimPSRaw, hibernateSize
	t.Cleanup(func() {
		reclaimOnWindows, reclaimElevated, reclaimPSRaw, hibernateSize = oldWin, oldElev, oldRaw, oldHib
	})
	reclaimOnWindows = func() bool { return true }
	reclaimElevated = func() bool { return true }
	const before = int64(1610612736) // 1.5 جيجا
	calls := 0
	hibernateSize = func() (int64, string, bool) {
		calls++
		if calls == 1 {
			return before, "", true
		}
		return 0, "", true
	}
	reclaimPSRaw = func(string, time.Duration) (string, int) { return "GONE", 0 }
	res := reclaimRunOne("hibernate-off")
	if !res.OK {
		t.Fatalf("مسار سعيد اتقال عليه فشل: %s", res.Why)
	}
	if !res.BeforeOK || res.Before != before {
		t.Fatalf("القياس قبل غلط: before=%d measured=%v", res.Before, res.BeforeOK)
	}
	if !res.AfterOK || res.After != 0 {
		t.Fatalf("القياس بعد غلط: after=%d measured=%v", res.After, res.AfterOK)
	}
	if !res.FreedOK || res.Freed != before {
		t.Fatalf("اللي اتحرر لازم يساوي اللي قبل: freed=%d measured=%v", res.Freed, res.FreedOK)
	}
	if !strings.Contains(strings.Join(res.Steps, " | "), "hiberfil.sys اتشال") {
		t.Fatalf("الخطوات لازم تقول إن الملف اتشال: %v", res.Steps)
	}
}

// ومفيش ملف إسبات أصلًا: مفيش «تم» ومفيش ادّعاء مساحة.
func TestHibernateNothingToRemoveIsNotSuccess(t *testing.T) {
	oldWin, oldElev, oldRaw, oldHib := reclaimOnWindows, reclaimElevated, reclaimPSRaw, hibernateSize
	t.Cleanup(func() {
		reclaimOnWindows, reclaimElevated, reclaimPSRaw, hibernateSize = oldWin, oldElev, oldRaw, oldHib
	})
	reclaimOnWindows = func() bool { return true }
	reclaimElevated = func() bool { return true }
	hibernateSize = func() (int64, string, bool) { return 0, "", true }
	reclaimPSRaw = func(string, time.Duration) (string, int) { return "GONE", 0 }
	res := reclaimRunOne("hibernate-off")
	if res.OK {
		t.Fatalf("قال تم من غير ملف إسبات: %+v", res)
	}
	if !strings.Contains(res.Why, "مفيش ملف إسبات") {
		t.Fatalf("السبب لازم يقول إن مفيش ملف إسبات: %q", res.Why)
	}
	if res.FreedOK || res.Freed != 0 {
		t.Fatalf("ادّعى مساحة من غير ملف: freed=%d measured=%v", res.Freed, res.FreedOK)
	}
}

// ولو القياس قبل نفسه فشل: مفيش تم كمان.
func TestHibernateUnmeasuredBeforeIsNotSuccess(t *testing.T) {
	oldWin, oldElev, oldRaw, oldHib := reclaimOnWindows, reclaimElevated, reclaimPSRaw, hibernateSize
	t.Cleanup(func() {
		reclaimOnWindows, reclaimElevated, reclaimPSRaw, hibernateSize = oldWin, oldElev, oldRaw, oldHib
	})
	reclaimOnWindows = func() bool { return true }
	reclaimElevated = func() bool { return true }
	hibernateSize = func() (int64, string, bool) { return 0, "مقدرتش أقرا ملف الإسبات", false }
	reclaimPSRaw = func(string, time.Duration) (string, int) { return "GONE", 0 }
	res := reclaimRunOne("hibernate-off")
	if res.OK {
		t.Fatalf("قال تم والقياس قبل فاشل: %+v", res)
	}
}

// 1.4.90 (تحفظ الـQA بعد 1.4.89): ترتيب «D الأول وبعدين C» لازم يكون محروس.
// الـQA ورّى إن إزالة C قبل التحقق من D بتسيب السويت خضراء — والنتيجة جهاز
// من غير ملف ترحيل خالص (ond=0 regd=0). الاختبار ده بيثبت الترتيب بالنص.
func TestPagefileScriptAddsDBeforeRemovingC(t *testing.T) {
	src := pagefileMoveScript()
	iAddD := strings.Index(src, "New-CimInstance -ClassName Win32_PageFileSetting")
	iVerifyD := strings.Index(src, "إعداد D مااتظبطش")
	iRemoveC := strings.Index(src, "Remove-CimInstance")
	switch {
	case iAddD < 0:
		t.Fatal("مفيش إضافة إعداد D في السكربت")
	case iVerifyD < 0:
		t.Fatal("مفيش تحقق من إعداد D في السكربت")
	case iRemoveC < 0:
		t.Fatal("مفيش إزالة لإعداد قرص النظام في السكربت")
	}
	if !(iAddD < iVerifyD) {
		t.Fatalf("إضافة D لازم تكون قبل التحقق منه: addD@%d verifyD@%d", iAddD, iVerifyD)
	}
	if !(iVerifyD < iRemoveC) {
		t.Fatalf("التحقق من D لازم يبقى قبل إزالة إعداد قرص النظام: verifyD@%d removeC@%d", iVerifyD, iRemoveC)
	}
}
