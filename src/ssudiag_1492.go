package main

// 1.4.92: تشخيص كود 50 تلقائيًا — قراءة فقط، بلا أي تغيير على الجهاز.
//
// لماذا: سبب كود 50 على جهاز المستخدم لا يُحسم من رنر محدّث. البرنامج هنا
// يفحص جهازه بنفسه عند كل إقلاع ويكتب النتيجة في السجل، فتُقرأ لاحقًا بلا أن
// يضغط المستخدم شيئًا وبلا أن يُنزَّل أو يُثبَّت أي تحديث.
//
// ما يقرؤه: نسخة Servicing Stack المثبتة، الحد الأدنى الذي تحتاجه الحزمة،
// وهل Windows Update يرى تحديث SSU معلّقًا. الحكم النهائي بالعربية، وكل رقم
// غير مقروء يُقال إنه غير مقروء.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type ssuDiagReport struct {
	At               string `json:"at"`
	Installed        string `json:"installed"`
	Measured         bool   `json:"measured"`
	Required         string `json:"required"`
	RequirementKnown bool   `json:"requirementKnown"`
	KB               string `json:"kb"`
	Sufficient       bool   `json:"sufficient"`
	SufficientKnown  bool   `json:"sufficientKnown"`
	PendingSSUKB     string `json:"pendingSsuKb"`
	PendingMeasured  bool   `json:"pendingMeasured"`
	PendingErr       string `json:"pendingErr,omitempty"`
	Verdict          string `json:"verdict"`
}

// buildSSUDiag: القراءة الكاملة. لا تنزيل ولا تثبيت ولا كتابة على النظام.
func buildSSUDiag() ssuDiagReport {
	kb := lcuDefaultKB
	r := ssuDiagReport{At: time.Now().UTC().Format(time.RFC3339), KB: kb}
	if v, ok := ssuCurrent(); ok {
		r.Installed, r.Measured = v, true
	}
	req, known := lcuSSURequirement[kb]
	r.Required, r.RequirementKnown = req, known
	if r.Measured && known {
		ok, why := ssuVerdictForKB(kb, r.Installed)
		r.Sufficient, r.SufficientKnown = ok, true
		if !ok {
			r.Verdict = ssuRequirementLine(kb, r.Installed, req) + " " + why
		}
	}
	if pkb, err := ssuPendingSSUKB(); err != nil {
		r.PendingErr = err.Error()
	} else {
		r.PendingSSUKB, r.PendingMeasured = pkb, true
	}
	if r.Verdict == "" {
		switch {
		case !r.Measured:
			r.Verdict = "نسخة Servicing Stack غير مقروءة على هذا النظام، فلا حكم."
		case !r.SufficientKnown:
			r.Verdict = "لا يوجد حد أدنى موثّق للـSSU لهذه الحزمة، فلا حكم."
		case r.Sufficient && r.PendingSSUKB == "":
			r.Verdict = "نسخة Servicing Stack كافية للحزمة، وWindows Update لا يرى أي تحديث SSU معلّق — فسبب الكود 50 ليس الـSSU."
		case r.Sufficient:
			r.Verdict = "نسخة Servicing Stack كافية للحزمة، لكن Windows Update يرى تحديث SSU معلّقًا (KB" + r.PendingSSUKB + ")."
		}
	}
	if !r.PendingMeasured && r.PendingErr != "" && r.Verdict != "" {
		r.Verdict += " تعذّر سؤال Windows Update: " + r.PendingErr
	}
	return r
}

// ssuDiagPath: مكان حفظ آخر نتيجة تشخيص، عشان تُقرأ عن بُعد حتى لو الجهاز
// سأل قبل ما الوكيل يرد.
func ssuDiagPath() string { return filepath.Join(dataDirPath(), "ssu-diag.json") }

// ssuDiagStartup: يُنفَّذ مرة عند الإقلاع — قراءة، وحفظ، وسطر في السجل.
func ssuDiagStartup() {
	r := buildSSUDiag()
	if b, err := json.Marshal(r); err == nil {
		_ = os.MkdirAll(dataDirPath(), 0o755)
		_ = os.WriteFile(ssuDiagPath(), b, 0o644)
	}
	logEv("ssu-diag", map[string]any{
		"installed": r.Installed, "measured": r.Measured, "required": r.Required,
		"sufficient": r.Sufficient, "pending": r.PendingSSUKB, "verdict": r.Verdict,
	})
}

// ssuDiagStored: آخر نتيجة محفوظة (أو قراءة جديدة لو مفيش).
func ssuDiagStored() ssuDiagReport {
	if b, err := os.ReadFile(ssuDiagPath()); err == nil {
		var r ssuDiagReport
		if json.Unmarshal(b, &r) == nil && r.At != "" {
			return r
		}
	}
	return buildSSUDiag()
}

// ssuDiagText: سطر واحد مقروء للمستخدم.
func ssuDiagText(r ssuDiagReport) string {
	parts := []string{"نسخة الـSSU: " + valueOrUnread(r.Installed, r.Measured)}
	if r.RequirementKnown {
		parts = append(parts, "المطلوب: "+r.Required)
	} else {
		parts = append(parts, "المطلوب: غير موثّق")
	}
	if r.PendingMeasured {
		if r.PendingSSUKB == "" {
			parts = append(parts, "SSU معلّق: لا")
		} else {
			parts = append(parts, "SSU معلّق: KB"+r.PendingSSUKB)
		}
	} else {
		parts = append(parts, "SSU معلّق: غير مقروء")
	}
	parts = append(parts, r.Verdict)
	return strings.Join(parts, " · ")
}

func valueOrUnread(v string, measured bool) string {
	if measured && strings.TrimSpace(v) != "" {
		return v
	}
	return "غير مقروء"
}
