package main

// 1.4.12 (ملاحظة البوابة): اختبار البوابة القديم كان بيعرّف قايمة القراءة
// جوه الاختبار، وmutating مشتقة منها، فكان بيمرّ مهما حصل. هنا القايمة
// مثبّتة بالاسم: أي أمر جديد لازم يتضاف هنا وفي القايمة المناسبة في الكود،
// وإلا الاختبار بيفشل ويبان السبب.

import (
	"sort"
	"strings"
	"testing"
)

// القايمة المثبّتة بالاسم — قراءة فقط، مابتغيّرش أي حاجة على الجهاز.
var pinnedReadOnly = []string{
	"ping", "scan", "scan-detail", "log", "diag", "detail",
	"speed-list", "clean-list", "clean-last", "recycle-probe",
	"space-top", "facts", "repair-list", "iso-progress",
	// 1.4.79: قياس المساحة الكامل في رد واحد — قراءة بس.
	"space",
	// 1.4.81: قايمة خطوات التفضية — قراءة بس.
	"reclaim-list",
	// 1.4.91: سطر تحقق إعدادات ملف الترحيل — قراءة بس.
	"reclaim-verify",
	// 1.4.92: تشخيص كود 50 (نسخة SSU + المطلوب + SSU معلّق) — قراءة بس.
	"ssu-diag",
	// 1.4.22: آخر نتيجة فحص ذاتي — قراءة نص من الذاكرة، مابيغيّرش حاجة.
	"selftest",
	// 1.4.23: حالة القناة — حساب محلي من آخر نبضة، مابيغيّرش حاجة.
	"channel-state",
	// 1.4.24: قراءة جهاز التسطيب — قراءة بس، مابيغيّرش حاجة.
	"install-advice",
	// 1.4.26: نتيجة آخر نسخة احتياطية — قراءة من الحالة المحفوظة، مابيغيّرش حاجة.
	"backup-progress",
	// 1.4.28: حالة تحديث ويندوز — قراءة حالة بس.
	"lcu-progress",
	// 1.4.32: فتح اللوحة على الشاشة — مابيغيّرش حاجة على الجهاز.
	"panel",
	// 1.4.41: حالة نقطة الاستعادة وتشخيص رفض التحديث — قراءة بس.
	"restore-progress", "update-diag",
	// 1.4.48: حالة إصلاح مكوّنات ويندوز — قراءة حالة بس.
	"dism-repair-progress",
	// 1.4.51: حالة مسار الإصلاح — قراءة حالة بس.
	"repair-flow-progress",
	// 1.4.54: نتيجة آخر إصلاح من السجل — قراءة بس.
	"repair-last",
	// 1.4.60: قايمة الملفات المتخطاة في آخر تنظيف — قراءة من الملف المحفوظ بس.
	"clean-skips",
}

// القايمة المثبّتة بالاسم — بتغيّر حاجة، ولازم تقف على موافقة على الشاشة.
var pinnedApproval = []string{
	"restart", "speed-apply", "clean-apply", "update", "repair-apply", "iso-start",
	// 1.4.26: النسخة الاحتياطية بتكتب ملفات — موافقة على الشاشة إلزامية.
	"backup-start",
	// 1.4.28: تثبيت تحديث ويندوز بيغيّر النظام — موافقة على الشاشة إلزامية.
	"lcu-start",
	// 1.4.41: نقطة الاستعادة بتغيّر حالة النظام — موافقة على الشاشة إلزامية.
	"restore-point",
	// 1.4.44: تفعيل حماية النظام بيغيّر إعداد في ويندوز — موافقة على الشاشة إلزامية.
	"restore-enable",
	// 1.4.48: إصلاح مكوّنات ويندوز بيغيّر ملفات النظام — موافقة على الشاشة إلزامية.
	"dism-repair",
	// 1.4.51: مسار الإصلاح بيغيّر ملفات النظام — موافقة على الشاشة إلزامية.
	"repair-flow",
	// 1.4.61: أخذ ملكية وحذف جوه المؤقتات — موافقة على الشاشة إلزامية.
	"clean-own",
	// 1.4.81: خطوات التفضية الكبيرة بتغيّر النظام/بتكتب على D — موافقة إلزامية.
	"reclaim-apply",
}

func TestChannelCommandListsArePinned(t *testing.T) {
	gotRO := make([]string, 0, len(readOnly))
	for k := range readOnly {
		gotRO = append(gotRO, k)
	}
	sort.Strings(gotRO)
	wantRO := append([]string{}, pinnedReadOnly...)
	sort.Strings(wantRO)
	if strings.Join(gotRO, ",") != strings.Join(wantRO, ",") {
		t.Fatalf("قايمة أوامر القراءة اتغيّرت.\nعندنا: %v\nالمثبّت: %v", gotRO, wantRO)
	}

	gotAP := make([]string, 0, len(approvalCmds))
	for k := range approvalCmds {
		gotAP = append(gotAP, k)
	}
	sort.Strings(gotAP)
	wantAP := append([]string{}, pinnedApproval...)
	sort.Strings(wantAP)
	if strings.Join(gotAP, ",") != strings.Join(wantAP, ",") {
		t.Fatalf("قايمة أوامر الموافقة اتغيّرت.\nعندنا: %v\nالمثبّت: %v", gotAP, wantAP)
	}
}

// كل أمر مسموح على القناة لازم يكون في واحدة من القايمتين، ومش في الاتنين.
func TestEveryChannelCommandIsClassified(t *testing.T) {
	for cmd := range allowedCmds {
		ro, ap := readOnly[cmd], approvalCmds[cmd]
		if !ro && !ap {
			t.Errorf("أمر %q مسموح ومش مصنّف: مش قراءة ومش موافقة", cmd)
		}
		if ro && ap {
			t.Errorf("أمر %q في القايمتين مع بعض", cmd)
		}
	}
	// وكل أمر في readOnly لازم يكون مسموح فعلاً.
	for cmd := range readOnly {
		if _, ok := allowedCmds[cmd]; !ok {
			t.Errorf("أمر %q في قايمة القراءة ومش في الأوامر المسموحة", cmd)
		}
	}
}
