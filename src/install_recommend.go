package main

// 1.3.41: تقرير التوافق وترشيح النسخة — قراءة بس، مفيش أي تغيير في الجهاز.
//
// قواعد ثابتة في الملف ده:
//   - مفيش رقم إصدار ويندوز مكتوب في الكود. الإصدار المعلن بيتقرا من
//     Microsoft Release Health وقت التشغيل، ولو مش مقروء بنقول مش مقروء.
//   - سعة القرص والفاضي منه حاجتين منفصلتين، وبيتعرضوا كده.
//   - ٢٠ جيجا فاضي إرشاد، مش شرط. مابيقفلش أي حاجة.
//   - Secure Boot لو مقفول بيتقال صريح، ومفيش أي إجراء بيغيّره.
//   - الترقية العادية مسارها Windows Update.
//   - الترشيح بيطابق أحدث إصدار عام مدعوم مع قياسات الجهاز وأهلية المواصفات،
//     وبيتعرض بسبب رقمي.

import (
	"fmt"
	"strings"
	"time"
)

type instMeasurements struct {
	// الأقراص: السعة الكلية والفاضي منها — رقمين منفصلين.
	TotalC int64
	FreeC  int64
	TotalD int64
	FreeD  int64

	RAMBytes int64
	ISO      int64 // حجم ملف ويندوز الموجود (صفر = مش موجود)

	Programs      int // عدد البرامج المثبتة
	ProgramsSized int // منهم اللي كاتب حجمه

	BitLocker  string // off | on | unknown
	OEMKey     string // present | absent | unknown
	SecureBoot string // on | off | unknown
	TPM        string // ready | off | absent | unknown
	Firmware   string // uefi | legacy | unknown

	// أسباب «مش مقروء» — بتتعرض مع القيمة، مش بتتبلع.
	ProbeWhy      string
	TpmWhy        string
	SecureBootWhy string
	DiskWhy       string
	FreeWhy       string

	Build     int    // بناء ويندوز الحالي على الجهاز
	BuildName string // اسم النسخة الحالية كما هي على الجهاز
	IsWin11   bool   // الجهاز شغال ويندوز 11 فعلًا (من اسم النظام المقروء)

	// من Release Health وقت التشغيل. مفيش نسخة مكتوبة هنا.
	LatestOK       bool
	LatestName     string
	LatestBuild    int
	LatestServiced bool
	LatestEnd      string
	LatestSource   string

	BackupVerified bool
	BackupFiles    int
	BackupBytes    int64
	BackupDir      string
	BackupAt       time.Time
}

// مساحة إرشادية للترقية من ملف. مش شرط ولا بوابة.
const freeSpaceGuidance = 20 * 1_000_000_000

// الحد الأدنى الرسمي لمواصفات ويندوز 11 (مايكروسوفت): ٤ جيجا رام، ٦٤ جيجا تخزين.
const (
	minRAMBytes = 4 * 1024 * 1024 * 1024
	minDiskByte = 64 * 1_000_000_000
)

// gib: بالجيجا اللي ويندوز نفسه بيعرضها (١٠٢٤ ميجا)، عشان الرقم في التقرير
// يطابق اللي المستخدم شايفه في «هذا الكمبيوتر» ومدير المهام.
func gib(b int64) string {
	if b <= 0 {
		return "مش مقروء"
	}
	return fmt.Sprintf("%.1f جيجا", float64(b)/(1024*1024*1024))
}

type instAdvice struct {
	Path     string   `json:"path"` // windows-update | media | none | blocked
	Target   string   `json:"target"`
	PathWhy  string   `json:"path_why"`
	Lines    []string `json:"lines"`
	Ready    bool     `json:"ready"`
	Blockers []string `json:"blockers"`
	Notices  []string `json:"notices"`
}

// buildAdvice: بيجهّز الخمس سطور وسطر المسار. مابيغيّرش أي حاجة في الجهاز.
func buildAdvice(m instMeasurements) instAdvice {
	a := instAdvice{}
	block := func(why string) { a.Blockers = append(a.Blockers, why) }
	notice := func(why string) { a.Notices = append(a.Notices, why) }

	// ١) النسخة: الحالي مقابل أحدث إصدار عام مدعوم من Release Health.
	var verLine string
	switch {
	case m.Build <= 0:
		verLine = "النسخة: مش قادر أقرا بناء ويندوز على الجهاز."
		if m.ProbeWhy != "" {
			verLine += " السبب: " + m.ProbeWhy + "."
		}
		block("بناء ويندوز على الجهاز مش مقروء" + withWhy(m.ProbeWhy))
	case !m.LatestOK || m.LatestBuild <= 0:
		verLine = fmt.Sprintf("النسخة: جهازك %s (بناء %d) · أحدث إصدار عام: مش قادر أقرا من Release Health.",
			nameOr(m.BuildName), m.Build)
		notice("أحدث إصدار عام مش مقروء من Release Health — مش بنقول إنك محدّث ولا لأ.")
	case m.LatestBuild > m.Build:
		verLine = fmt.Sprintf("النسخة: جهازك %s (بناء %d) · أحدث إصدار عام مدعوم %s (بناء %d).",
			nameOr(m.BuildName), m.Build, m.LatestName, m.LatestBuild)
	case m.LatestBuild == m.Build:
		verLine = fmt.Sprintf("النسخة: جهازك %s (بناء %d) · أحدث إصدار عام مدعوم %s (بناء %d) — إنت عليه.",
			nameOr(m.BuildName), m.Build, m.LatestName, m.LatestBuild)
	default:
		verLine = fmt.Sprintf("النسخة: جهازك %s (بناء %d) · أحدث إصدار عام مدعوم %s (بناء %d) — بناء جهازك أعلى.",
			nameOr(m.BuildName), m.Build, m.LatestName, m.LatestBuild)
	}
	if m.LatestOK && m.LatestServiced && m.LatestEnd != "" {
		verLine += " دعم " + m.LatestName + " لحد " + m.LatestEnd + "."
	} else if m.LatestOK {
		verLine += " دعم " + m.LatestName + " خلص."
		notice("أحدث إصدار عام معلن خلص دعمه في Release Health — الترشيح عليه مش آمن، ومحتاج قرار.")
	}

	// ٢) القرص: السعة والفاضي، منفصلين. ٢٠ جيجا إرشاد.
	diskLine := "قرص C: السعة " + sizeOrWhy(m.TotalC, m.DiskWhy) + " · الفاضي " + sizeOrWhy(m.FreeC, m.FreeWhy)
	if m.TotalD > 0 {
		diskLine += fmt.Sprintf(" · قرص D: السعة %s · الفاضي %s", gib(m.TotalD), gib(m.FreeD))
	}
	if m.FreeC > 0 && m.FreeC < freeSpaceGuidance {
		diskLine += fmt.Sprintf(" — الفاضي أقل من الإرشاد (%s)، وده إرشاد مش شرط.", gib(freeSpaceGuidance))
		notice("المساحة الفاضية أقل من الإرشاد — الترقية من Windows Update بتدبّر مساحتها بنفسها.")
	} else if m.FreeC <= 0 {
		notice("المساحة الفاضية مش مقروءة" + withWhy(m.FreeWhy) + ".")
	}
	if m.TotalC <= 0 {
		notice("سعة قرص C مش مقروءة" + withWhy(m.DiskWhy) + ".")
	}

	// ٣) الإقلاع والتشفير: عرض بس، من غير أي تغيير.
	fwLine := "الإقلاع: " + fwWord(m.Firmware) + " · Secure Boot " + sbWord(m.SecureBoot) + withWhy(m.SecureBootWhy) +
		" · TPM " + tpmWord(m.TPM) + withWhy(m.TpmWhy) +
		" · تشفير القرص " + diskCryptWord(m.BitLocker)
	if m.SecureBoot == "off" {
		fwLine += " — Secure Boot مقفول، ومش بنغيّره من هنا."
		notice("Secure Boot مقفول: الترقية من Windows Update مابتطلبوش، لكن التسطيب من فلاشة محتاجه مفعّل في الفيرموير.")
	}
	if m.TPM == "off" {
		notice("TPM موجود بس مش مفعّل/مش مُفعَّل بالكامل — لازم يتظبط من الفيرموير، ومش بنغيّره من هنا.")
	}
	if m.BitLocker == "on" {
		block("تشفير القرص مفعّل — لازم يتوقف أو يتعلق قبل التسطيب")
	} else if m.BitLocker == "unknown" || m.BitLocker == "" {
		notice("حالة تشفير القرص مش مقروءة من غير صلاحية مدير.")
	}
	if m.OEMKey == "absent" {
		block("مفيش مفتاح تفعيل في الفيرموير — ويندوز مش هيتفعّل بعد التسطيب")
	} else if m.OEMKey == "unknown" || m.OEMKey == "" {
		notice("مفتاح التفعيل من الفيرموير مش مقروء من غير صلاحية مدير.")
	}

	// ٤) الترشيح: النسخة + الأهلية + السبب.
	a.Path, a.Target, a.PathWhy = chooseInstallRoute(m)
	if a.Path == "blocked" && a.Target == "" && !strings.Contains(strings.Join(a.Blockers, " "), "مواصفات") &&
		!strings.Contains(strings.Join(a.Blockers, " "), "بناء ويندوز") {
		block(a.PathWhy)
	}

	// ٥) الحالة: الزرار بيتفتح بس لو مفيش مانع وفيه حاجة تتعمل.
	if !m.BackupVerified {
		block("مفيش نسخة احتياطية متحققة مسجّلة في التطبيق")
	} else if n := backupAgeNotice(m.BackupVerified, m.BackupAt); n != "" {
		notice(n)
	}
	var last string
	switch {
	case len(a.Blockers) > 0:
		last = "الزرار مقفول. الناقص: " + strings.Join(a.Blockers, " · ")
	case a.Path == "none":
		last = "مفيش زرار: إنت على أحدث إصدار عام مدعوم، ومفيش ملف ويندوز على الجهاز، فمفيش حاجة تتعمل."
	default:
		last = "الزرار: «افتح Windows Update» — الترقية الرسمية من هناك، من غير ملف ولا فلاشة."
		if a.Path == "media" {
			last = "الزرار: «سطّب من الملف الموجود» — لأنك على أحدث إصدار أصلًا."
		}
	}
	a.Ready = len(a.Blockers) == 0 && a.Path != "none"
	a.Lines = []string{verLine, diskLine, fwLine, "المسار: " + a.PathWhy, last}
	return a
}

// eligibility: هل الجهاز مطابق لمواصفات ويندوز 11؟ لو شغال ويندوز 11 أصلًا،
// الأهلية مؤكدة بالواقع ومحتاجين نعيد فحص الحدود الدنيا.
func eligibility(m instMeasurements) (bool, []string) {
	if m.IsWin11 {
		return true, nil
	}
	var why []string
	if m.TPM != "ready" {
		why = append(why, "TPM 2.0 "+tpmWord(m.TPM))
	}
	if m.Firmware != "uefi" {
		why = append(why, "الإقلاع "+fwWord(m.Firmware))
	}
	if m.RAMBytes > 0 && m.RAMBytes < minRAMBytes {
		why = append(why, "الرام "+gib(m.RAMBytes)+" أقل من "+gib(minRAMBytes))
	}
	if m.TotalC > 0 && m.TotalC < minDiskByte {
		why = append(why, "قرص النظام "+gib(m.TotalC)+" أصغر من "+gib(minDiskByte))
	}
	return len(why) == 0, why
}

// chooseInstallRoute: بيطابق أحدث إصدار عام مدعوم مع أهلية الجهاز، ويرجّع
// المسار + النسخة المستهدفة + السبب. كل رقم في السبب جاي من القياس.
func chooseInstallRoute(m instMeasurements) (path, target, why string) {
	if m.Build <= 0 {
		return "blocked", "", "بناء ويندوز مش مقروء، فمش بنرشّح نسخة."
	}
	ok, gaps := eligibility(m)
	if !ok {
		return "blocked", "", "الجهاز مش مطابق لمواصفات ويندوز 11: " + strings.Join(gaps, " · ")
	}

	if !m.LatestOK || m.LatestBuild <= 0 {
		return "windows-update", "", "Windows Update — Release Health مش مقروء، فالإصدار بيتحدد من Windows Update نفسه، من غير ملف ولا فلاشة."
	}

	switch {
	case m.LatestBuild > m.Build:
		why := fmt.Sprintf("الترقية إلى %s (بناء %d) من Windows Update — لأنه أحدث إصدار عام مدعوم، وجهازك مطابق: ",
			m.LatestName, m.LatestBuild)
		var facts []string
		if m.IsWin11 {
			facts = append(facts, "شغال ويندوز 11 أصلًا")
		}
		if m.RAMBytes > 0 {
			facts = append(facts, "رام "+gib(m.RAMBytes))
		}
		if m.TotalC > 0 {
			facts = append(facts, "قرص "+gib(m.TotalC))
		}
		facts = append(facts, "TPM "+tpmWord(m.TPM), "إقلاع "+fwWord(m.Firmware))
		why += strings.Join(facts, " · ")
		if m.Programs > 0 {
			why += fmt.Sprintf("، والترقية بتحتفظ بـ%d برنامج مثبت", m.Programs)
			if m.ProgramsSized > 0 && m.ProgramsSized < m.Programs {
				why += fmt.Sprintf(" (الحجم مقروء لـ%d منهم بس)", m.ProgramsSized)
			}
		}
		return "windows-update", m.LatestName, why + "."

	case m.LatestBuild == m.Build:
		if m.ISO > 0 {
			return "media", m.LatestName, fmt.Sprintf("إنت على أحدث إصدار عام مدعوم (%s)، فمفيش ترقية. لو عايز تسطيب من الأول، الملف الموجود (%s) ينفع.", m.LatestName, gib(m.ISO))
		}
		return "none", m.LatestName, fmt.Sprintf("إنت على أحدث إصدار عام مدعوم (%s)، ومفيش ملف ويندوز على الجهاز.", m.LatestName)

	default:
		if m.ISO > 0 {
			return "media", m.LatestName, fmt.Sprintf("بناء جهازك أعلى من أحدث إصدار عام مدعوم (%s)، فمفيش ترقية. لو عايز تسطيب من الأول، الملف الموجود (%s) ينفع.", m.LatestName, gib(m.ISO))
		}
		return "none", m.LatestName, fmt.Sprintf("بناء جهازك أعلى من أحدث إصدار عام مدعوم (%s)، ومفيش ترقية أعلى منه.", m.LatestName)
	}
}

// withWhy: بيلزق سبب «مش مقروء» جنب القيمة. مفيش سبب = مفيش لزقة.
// sizeOrWhy: الرقم لو مقروء، وإلا «مش مقروء» بسببه — لكل قيمة سببها.
func sizeOrWhy(v int64, why string) string {
	if v > 0 {
		return gib(v)
	}
	return "مش مقروء" + withWhy(why)
}

func withWhy(why string) string {
	why = strings.TrimSpace(why)
	if why == "" {
		return ""
	}
	return " (السبب: " + why + ")"
}

func nameOr(s string) string {
	if s == "" {
		return "نسخة غير معروفة الاسم"
	}
	return s
}

func fwWord(v string) string {
	switch v {
	case "uefi":
		return "UEFI"
	case "legacy":
		return "Legacy (مش UEFI)"
	default:
		return "مش مقروء"
	}
}

func sbWord(v string) string {
	switch v {
	case "on":
		return "مفعّل"
	case "off":
		return "مقفول"
	default:
		return "مش مقروء"
	}
}

func tpmWord(v string) string {
	switch v {
	case "ready":
		return "جاهز"
	case "off":
		return "موجود بس مش مفعّل"
	case "absent":
		return "مش موجود"
	default:
		return "مش مقروء"
	}
}

func diskCryptWord(v string) string {
	switch v {
	case "on":
		return "مفعّل"
	case "off":
		return "مقفول"
	default:
		return "مش مقروء"
	}
}
