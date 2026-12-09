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
	// actExitOlderRunning: فيه نسخة شغالة بس أقدم مننا — مالناش حق نسيبها تخدم في صمت.
	actExitOlderRunning
	// actExitPrivMismatch: النسخة الشغالة بصلاحية مختلفة عن اللي شغّلناها دلوقتي.
	actExitPrivMismatch
)

// planStartup: القرار كله من غير أي أثر جانبي، عشان يتختبر لوحده.
func planStartup(gotLock bool, reopen func() (bool, string, bool), weElevated func() bool) startAction {
	if gotLock {
		return actServe
	}
	ok, ver, theirElev := reopen()
	if !ok {
		return actExitOtherRunning
	}
	if ver == "" {
		return actExitOlderRunning
	}
	// الصلاحية لو «مجهولة» مالناش حق نقول إن فيه اختلاف — بنسكت عن المقارنة
	// بدل ما نطلع رسالة اتهام غلط.
	if elevKnownFn() && weElevated() != theirElev {
		return actExitPrivMismatch
	}
	return actExitFocused
}

// olderLabel: وصف النسخة اللي بترد، من غير ما ندّعي رقم مش عارفينه.
func olderLabel(ver string) string {
	if ver == "" {
		return "أقدم (مش بتقول رقمها)"
	}
	return ver
}

// privMismatchMsg: نص واضح لحالة اختلاف الصلاحية بين النسختين.
func privMismatchMsg(weElevated bool) string {
	if weElevated {
		return "شغّلت النسخة كمسؤول، بس فيه نسخة تانية شغالة بالفعل من غير صلاحية مدير وهي اللي ماسكة اللوحة، " +
			"فالنسخة الجديدة قفلت نفسها من غير ما تعمل حاجة.\n\n" +
			"الحل: البرنامج بيقفل النسخة القديمة بنفسه في العادي. لو ظهرت تاني، اعمل ريستارت للجهاز ثم افتح البرنامج واضغط «شغّلني كمسؤول»."
	}
	return "فيه نسخة شغالة كمسؤول وهي اللي بتخدم اللوحة، والنسخة اللي فتحتها دلوقتي من غير صلاحية مدير فقفلت نفسها.\n\n" +
		"الحل: البرنامج بيقفل النسخة القديمة بنفسه في العادي. لو ظهرت تاني، اعمل ريستارت للجهاز ثم افتح البرنامج واضغط «شغّلني كمسؤول»."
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

// elevKnownFn: هل صلاحيتنا معروفة؟ منفصلة عن elevState عشان planStartup يفضل
// بلا أثر جانبي ويتختبر بحقن.
var elevKnownFn = func() bool { _, k, _ := elevState(); return k }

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

// portBusyMsg: بدل «فيه حاجة ماسكة البرنامج»، الرسالة بتقول مين ماسك بأي رقم عملية.
func portBusyMsg(pid int, port int) string {
	who := "نسخة تانية من LaptopToolbox"
	if pid > 0 {
		who = "نسخة تانية من LaptopToolbox (رقم العملية " + strconv.Itoa(pid) + ")"
	}
	return who + " ماسكة البورت " + strconv.Itoa(port) + " ومش بترد على طلب فتح اللوحة.\n\n" +
		"الحل: البرنامج بيطلب من النسخة دي إنها تخرج بنفسها. لو ما خرجتش، اعمل ريستارت للجهاز وشغّل البرنامج تاني."
}
