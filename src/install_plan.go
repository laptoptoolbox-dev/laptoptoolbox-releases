package main

// خطة التسطيب: كل البوابات اللي لازم تعدّي قبل أي خطوة تمسح القرص.
// المنطق هنا نقي (مفيش أي تنفيذ ولا قراءة من النظام)، عشان يتختبر بالكامل
// على أي جهاز، والقرار يبقى واحد في مكان واحد.
//
// قرار المستخدم (٨ ديسمبر): مفيش فلاشة، فالمسار الوحيد هو «إعادة الضبط من داخل ويندوز».
// فرع الفلاشة متساب في الكود للاستخدام بعدين، ومش بيدخل الاختيار التلقائي.

import "fmt"

// InstInput كل الحقائق اللي الخطة بتتبني عليها. كلها بتيجي من الفحص أو من المستخدم.
type InstInput struct {
	Backup        *BackupReport // نتيجة النسخة الاحتياطية (nil = لسه ما اتعملتش)
	BackupPlace   string        // المسار اللي اتعرض على المستخدم
	OEMKey        string        // "present" | "absent" | "unknown"
	OEMWhy        string        // سبب عدم المعرفة
	BitLocker     string        // "off" | "on" | "unknown"
	DiskConfirmed bool          // المستخدم أكّد القرص بمعرّفه في اللحظة
	DiskID        string        // معرّف القرص (مش حرف)
	USBReady      bool          // فلاشة صالحة متصلة (مسار بديل، مش مستخدم افتراضيًا)
	WindowsBuild  int           // بناء ويندوز المقروء، صفر = مش معروف
}

// InstGate بوابة واحدة في القايمة.
type InstGate struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"` // ok | blocked | unknown
	Why   string `json:"why"`
}

// InstPlan الخطة كاملة زي ما بتتعرض على المستخدم.
type InstPlan struct {
	Path     string     `json:"path"` // reset
	PathWhy  string     `json:"pathWhy"`
	Gates    []InstGate `json:"gates"`
	Ready    bool       `json:"ready"`
	Blockers int        `json:"blockers"`
	Unknowns int        `json:"unknowns"`
	WipeNote string     `json:"wipeNote"`
}

func gate(id, title, state, why string) InstGate {
	return InstGate{ID: id, Title: title, State: state, Why: why}
}

// chooseInstallPath بيقول المسار وليه. الفلاشة مش بتختار نفسها تلقائيًا
// بعد قرار المستخدم، فالمسار الافتراضي والوحيد دلوقتي هو إعادة الضبط.
func chooseInstallPath(in InstInput) (string, string) {
	why := "إعادة الضبط من داخل ويندوز هي المسار الوحيد المتاح الآن، ولا تحتاج فلاشة ولا تغيير ترتيب الإقلاع."
	if in.USBReady {
		why += " فيه فلاشة صالحة متصلة، ولو حبيت مسار الفلاشة فهو متاح لكنه مش مختار تلقائيًا."
	}
	return "reset", why
}

// buildInstallPlan بتجمع البوابات وبتقول جاهز ولا لأ.
func buildInstallPlan(in InstInput) *InstPlan {
	path, pathWhy := chooseInstallPath(in)
	p := &InstPlan{Path: path, PathWhy: pathWhy}

	// ١) النسخة الاحتياطية: لازم متحققة، ومكانها مش نفس قرص النظام.
	switch {
	case in.Backup == nil:
		p.Gates = append(p.Gates, gate("backup", "نسخة احتياطية متحققة",
			"blocked", "ما اتعملتش نسخة احتياطية بعد. مفيش أي خطوة تمسح قبلها."))
	case !in.Backup.Verified:
		p.Gates = append(p.Gates, gate("backup", "نسخة احتياطية متحققة",
			"blocked", "النسخة اتعملت لكن مش متحققة: "+in.Backup.Reason))
	case in.Backup.SameVolume:
		p.Gates = append(p.Gates, gate("backup", "نسخة احتياطية متحققة",
			"blocked", fmt.Sprintf("النسخة (%s) على نفس قرص النظام، وإعادة الضبط هتمسحها معاه. لازم قرص تاني أو بارتشن تاني.", in.Backup.DstDir)))
	default:
		p.Gates = append(p.Gates, gate("backup", "نسخة احتياطية متحققة",
			"ok", fmt.Sprintf("%d ملف، %s، في %s، والبصمات مطابقة.", in.Backup.Files, humanBytes(in.Backup.Bytes), in.Backup.DstDir)))
	}

	// ٢) مفتاح التفعيل من الفيرموير: لو مش موجود، نقف ونقول (قرار صريح من المالك).
	switch in.OEMKey {
	case "present":
		p.Gates = append(p.Gates, gate("oem", "مفتاح التفعيل في الفيرموير", "ok",
			"المفتاح موجود ومقروء، وويندوز هيتفعّل تلقائيًا بعد التسطيب."))
	case "absent":
		p.Gates = append(p.Gates, gate("oem", "مفتاح التفعيل في الفيرموير", "blocked",
			"مفيش مفتاح تفعيل في الفيرموير. مش هنكمل: بعد التسطيب هتحتاج مفتاح ترخيص، ومفيش طريقة آمنة أخمّنها."))
	default:
		p.Gates = append(p.Gates, gate("oem", "مفتاح التفعيل في الفيرموير", "unknown",
			"مش قادر أقرا مفتاح التفعيل. السبب: "+orDash(in.OEMWhy)))
	}

	// ٣) تشفير القرص: لازم متوقف أو معلّق قبل التسطيب.
	switch in.BitLocker {
	case "off":
		p.Gates = append(p.Gates, gate("bitlocker", "تشفير القرص (BitLocker)", "ok", "التشفير مش مفعّل، فمفيش خطر فقدان مفتاح الاسترجاع."))
	case "on":
		p.Gates = append(p.Gates, gate("bitlocker", "تشفير القرص (BitLocker)", "blocked",
			"التشفير مفعّل. لازم يتوقف أو يتعلّق قبل التسطيب، وتتحفظ نسخة من مفتاح الاسترجاع، وإلا البيانات بتضيع."))
	default:
		p.Gates = append(p.Gates, gate("bitlocker", "تشفير القرص (BitLocker)", "unknown",
			"مش قادر أقرا حالة التشفير. لو كان مفعّل ومش عارف، متكملش."))
	}

	// ٤) تأكيد القرص بمعرّفه في اللحظة.
	if in.DiskConfirmed && in.DiskID != "" {
		p.Gates = append(p.Gates, gate("disk", "تأكيد القرص", "ok",
			"أكّدت القرص بمعرّفه: "+in.DiskID))
	} else {
		p.Gates = append(p.Gates, gate("disk", "تأكيد القرص", "blocked",
			"القرص اللي هيتأثر لازم تأكّده بمعرّفه (مش بحرفه) في اللحظة قبل البدء."))
	}

	// ٥) إصدار ويندوز مقروء.
	if in.WindowsBuild > 0 {
		p.Gates = append(p.Gates, gate("win", "إصدار ويندوز", "ok",
			fmt.Sprintf("البناء المقروء: %d.", in.WindowsBuild)))
	} else {
		p.Gates = append(p.Gates, gate("win", "إصدار ويندوز", "unknown",
			"مش قادر أقرا بناء ويندوز، وماينفعش أقول «متوافق» على رقم ناقص."))
	}

	for _, g := range p.Gates {
		switch g.State {
		case "blocked":
			p.Blockers++
		case "unknown":
			p.Unknowns++
		}
	}
	p.Ready = p.Blockers == 0 && p.Unknowns == 0
	p.WipeNote = "إعادة الضبط من داخل ويندوز ستحذف البرامج والإعدادات على قرص النظام وتُرجع ويندوز جديدًا. " +
		"ملفاتك الشخصية في النسخة الاحتياطية هي اللي هترجع بعدها. مفيش خطوة بتمسح أي حاجة قبل ضغطتك أنت، وقبل ما كل البوابات فوق تبقى تمام."
	return p
}
