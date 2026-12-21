package main

import "strconv"

// قرار بدء التشغيل، منفصل عن أي أثر جانبي عشان يتختبر من غير ما نشغّل نسخ
// ولا نفتح بورتات. ده اللي بيمنع الحالة اللي حصلت: نسختين بيخدموا في نفس الوقت.

type startAction int

const (
	// actServe: إحنا النسخة الوحيدة، نفتح اللوحة.
	actServe startAction = iota
	// actExitFocused: فيه نسخة شغالة وردّت وفتحت تابها — نقفل إحنا.
	actExitFocused
	// actExitOtherRunning: فيه نسخة ماسكة القفل بس مش بترد — نقفل ونقول السبب على الشاشة.
	actExitOtherRunning
	// actTakeOver: إحنا مرفوعين وفيه نسخة تانية ماسكة القفل — بنستلم منها اللوحة
	// (طلب خروج، ٥ ثواني، وإن لزم ننهيها) وبعدها بنخدم. مش بنقفل إحنا.
	actTakeOver
)

// planStartup: القرار كله من غير أي أثر جانبي، عشان يتختبر لوحده.
// planStartup: 1.4.32 — نسخة واحدة بس، وبهدوء.
//
// القاعدة الجديدة: لو فيه نسخة شغالة من البرنامج وبترد، النسخة الجديدة بتفتح
// لوحتها وتقفل نفسها من غير أي رسالة خطأ. ده بيغطي كل الحالات القديمة اللي كانت
// بتطلّع ديالوجات: اختلاف إصدار، اختلاف صلاحية، نسخة قديمة ماسكة اللوحة.
// لو مفيش رد خالص، المرفوعة بتحاول تستلم، وغير المرفوعة بتقول السبب.
func planStartup(gotLock bool, reopen func() (bool, string, bool), weElevated func() bool) startAction {
	if gotLock {
		return actServe
	}
	if ok, _, _ := reopen(); ok {
		return actExitFocused
	}
	// 1.4.43: النسخة اللي مش بترد مش بتسيب المستخدم واقف. أي نسخة جديدة بتحاول
	// تستلم: طلب خروج مهذّب، وبعد مهلة إنهاء، وبعدها التأكد إنها قفلت فعلًا.
	// لو الإنهاء فشل (نسخة مرفوعة والجديدة عادية)، الرسالة بتقول الأمر اليدوي.
	return actTakeOver
}

// planStartupForUpdate: 1.4.65 (رفض الجودة) — بداية التحديث مابتسلّمش اللوحة.
//
// القديم كان بيسلّم اللوحة لأي نسخة قديمة بترد، وده صح لتشغيل عادي (المستخدم
// دقّ على الأيقونة والبرنامج شغال) لكنه غلط تمامًا لبداية تحديث: النسخة
// الجديدة كانت بتفتح لوحة القديمة وتنسحب، فالعلامة ما بتتكتبش والمساعد يرجّع
// القديمة بعد ٣٠ ثانية — يعني التحديث مستحيل على أي جهاز فيه متصفح.
// القاعدة: لو إحنا بداية تحديث (فيه خطة نسختها = نسختنا) بنستلم، مش بنسلّم.
// otherAlive: فيه نسخة تانية حيّة دلوقتي؟ بداية التحديث اللي مفيش حد قدامها
// بتخدم على طول — مش بتحاول تستلم من عملية ميتة وتقف على رسالة.
func planStartupForUpdate(updateStart, gotLock, otherAlive bool, reopen func() (bool, string, bool), weElevated func() bool) startAction {
	if updateStart && !gotLock {
		if otherAlive {
			return actTakeOver
		}
		return actServe
	}
	return planStartup(gotLock, reopen, weElevated)
}

// openPanel: نقطة الاستبدال في الاختبار — الفتح الحقيقي هو openWindow.
var openPanel = openWindow

// panelOpenFailureMsg: لما المتصفح نفسه مابيفتحش، الرابط هو الحل الوحيد،
// وبيتقول صريح بدل ما البرنامج يفضل شغال من غير لوحة.
func panelOpenFailureMsg(port int) string {
	return "البرنامج شغال، بس مش قادر يفتح نافذة المتصفح تلقائيًا.\n\n" +
		"افتح المتصفح والصق العنوان ده:\nhttp://127.0.0.1:" + strconv.Itoa(port) + "/\n\n" +
		"ولو حصل تاني، شغّل البرنامج من جديد — هو بيولّد رابط دخول جديد كل مرة."
}

// elevState: نقطة الاستبدال الوحيدة لحالة الصلاحية في أي رد بيطلع للمستخدم
// أو للقناة. الاختبار بيحقنها عشان يقيس «مجهول» مش «false».
var elevState = elevationReport

func elevBool() bool  { b, _, _ := elevState(); return b }
func elevKnown() bool { _, k, _ := elevState(); return k }

// adminRefuseUnknown: بند محتاج مدير + صلاحيتنا مجهولة = رفض، مش تجربة على أمل.
func adminRefuseUnknown() bool {
	_, known, _ := elevState()
	return !known
}

// reportNotReadyMsg: بدل صفحة 404 خام لما المستخدم يضغط «احفظ التقرير» قبل أول فحص.
func reportNotReadyMsg() string {
	return "مفيش تقرير لسه، لأن مفيش فحص اتعمل من أول ما البرنامج فتح.\n\n" +
		"افتح اللوحة، اضغط «افحص الجهاز»، ولما الفحص يخلص اضغط «احفظ التقرير» تاني.\n"
}

// otherCopySilentMsg: نسخة تانية ماسكة القفل ومش بترد. مفيش بورت في الرسالة —
// البورت بقى ديناميكي، والمشكلة هنا القفل مش البورت.
func otherCopySilentMsg(pid int) string {
	who := "نسخة تانية من LaptopToolbox"
	if pid > 0 {
		who = "نسخة تانية من LaptopToolbox (رقم العملية " + strconv.Itoa(pid) + ")"
	}
	return who + " شغالة بس مش بترد على طلب فتح اللوحة.\n\n" +
		"الحل: البرنامج بيطلب من النسخة دي إنها تخرج بنفسها. لو ما خرجتش، اعمل ريستارت للجهاز وشغّل البرنامج تاني."
}
