package main

// 1.3.41: تحويل اللي اتقاس فعلًا إلى قياسات الترشيح. المنطق هنا نقي عشان
// يتختبر على أي جهاز: بياخد خريطة الفحص (زي ما بترجع من Windows) ويطلّع
// instMeasurements. أي مفتاح ناقص = «مش مقروء»، مش صفر مخترع.

import (
	"strconv"
	"strings"
	"time"
)

// adviceSources: كل المصادر اللي بتيجي من الفحص والملفات.
type adviceSources struct {
	Probe    map[string]any
	ProbeErr string

	BitLocker string // off | on | unknown
	OEMKey    string // present | absent | unknown
	ISO       int64

	BackupKnown    bool
	BackupVerified bool
	BackupFiles    int
	BackupBytes    int64
	BackupDir      string
	BackupAt       time.Time

	RH    rhSummary
	RHErr error
}

func numOf(m map[string]any, k string) int64 {
	if m == nil {
		return 0
	}
	switch v := m[k].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return 0
		}
		return n
	}
	return 0
}

func strOf(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[k].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// measurementsFrom: بيبني القياسات من المصادر. مفيش قيمة بتتخترع.
func measurementsFrom(s adviceSources) instMeasurements {
	m := instMeasurements{
		TotalC:         numOf(s.Probe, "Total"),
		FreeC:          numOf(s.Probe, "Free"),
		RAMBytes:       numOf(s.Probe, "RAM"),
		ISO:            s.ISO,
		Programs:       int(numOf(s.Probe, "Apps")),
		ProgramsSized:  int(numOf(s.Probe, "Sized")),
		BitLocker:      orUnknown(s.BitLocker),
		OEMKey:         orUnknown(s.OEMKey),
		Build:          int(numOf(s.Probe, "Build")),
		BuildName:      strOf(s.Probe, "DisplayVersion"),
		IsWin11:        strings.Contains(strings.ToLower(strOf(s.Probe, "Caption")), "windows 11"),
		BackupVerified: s.BackupKnown && s.BackupVerified,
		BackupFiles:    s.BackupFiles,
		BackupBytes:    s.BackupBytes,
		BackupDir:      s.BackupDir,
		BackupAt:       s.BackupAt,
	}

	// الإقلاع: من الريجستري (١ = UEFI، ٠ = BIOS).
	switch strings.ToUpper(strOf(s.Probe, "Firmware")) {
	case "UEFI":
		m.Firmware = "uefi"
	case "BIOS":
		m.Firmware = "legacy"
	default:
		m.Firmware = "unknown"
	}

	// Secure Boot: 1 مفعّل، 0 مقفول بس لما تكون القيمة رقم حقيقي. أي حاجة
	// تانية (نص غير رقمي، null، قيمة غريبة) = مش مقروء بسببها — ممنوع تتحول
	// «مقفول» من غير قراءة.
	m.SecureBoot, m.SecureBootWhy = sbFrom(s.Probe["SecureBoot"])

	// TPM: «جاهز» بس لو نسخة مقروءة ومفعّل ومُفعَّل. خطأ صريح أو فاضي =
	// مش مقروء بسببه، مش «مش موجود» من غير دليل.
	m.TPM, m.TpmWhy = tpmFrom(s.Probe)

	m.ProbeWhy = s.ProbeErr
	if m.TotalC <= 0 {
		m.DiskWhy = s.ProbeErr
		if strings.TrimSpace(m.DiskWhy) == "" {
			m.DiskWhy = "سعة قرص C مش مقروءة في الفحص"
		}
	}
	if m.FreeC <= 0 {
		m.FreeWhy = s.ProbeErr
		if strings.TrimSpace(m.FreeWhy) == "" {
			m.FreeWhy = "المساحة الفاضية مش مقروءة في الفحص"
		}
	}

	// Release Health: أحدث إصدار عام + صف نسخة الجهاز.
	if s.RHErr == nil && len(s.RH.Rows) > 0 {
		if newest, ok := newestGA(s.RH.Rows); ok {
			m.LatestOK = true
			m.LatestName = newest.Version
			m.LatestBuild = newest.LatestBuild
			m.LatestServiced = newest.Serviced()
			m.LatestEnd = newest.EndHomePro
			m.LatestSource = s.RH.Source
		}
	}
	return m
}

// sbFrom: بيفرّق بين «مقفول فعلًا» و«مش عارف».
func sbFrom(v any) (state, why string) {
	switch x := v.(type) {
	case float64:
		switch x {
		case 1:
			return "on", ""
		case 0:
			return "off", ""
		}
		return "unknown", "القيمة المقروءة مش 0 ولا 1"
	case int:
		switch x {
		case 1:
			return "on", ""
		case 0:
			return "off", ""
		}
		return "unknown", "القيمة المقروءة مش 0 ولا 1"
	case string:
		switch strings.TrimSpace(x) {
		case "1":
			return "on", ""
		case "0":
			return "off", ""
		}
		return "unknown", "القيمة المقروءة مش رقم"
	case nil:
		return "unknown", "مفيش قيمة مقروءة"
	}
	return "unknown", "نوع قيمة غير متوقع"
}

// tpmFrom: TPM جاهز = نسخة مقروءة + مفعّل + مُفعَّل.
func tpmFrom(m map[string]any) (state, why string) {
	spec := strOf(m, "Tpm")
	errText := strOf(m, "TpmErr")
	if spec == "" {
		if errText != "" {
			return "unknown", errText
		}
		return "unknown", "مفيش قراءة للـTPM"
	}
	enabled := boolOf(m, "TpmEnabled")
	activated := boolOf(m, "TpmActivated")
	if enabled != nil && !*enabled {
		return "off", "TPM متعطّل"
	}
	if activated != nil && !*activated {
		return "off", "TPM متعطّل"
	}
	if enabled == nil || activated == nil {
		return "unknown", "حالة تفعيل الـTPM مش مقروءة"
	}
	return "ready", ""
}

func boolOf(m map[string]any, k string) *bool {
	v, ok := m[k]
	if !ok || v == nil {
		return nil
	}
	var b bool
	switch x := v.(type) {
	case bool:
		b = x
	case float64:
		b = x != 0
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "1":
			b = true
		case "false", "0":
			b = false
		default:
			return nil
		}
	default:
		return nil
	}
	return &b
}

func orUnknown(v string) string {
	switch v {
	case "on", "off", "present", "absent":
		return v
	}
	return "unknown"
}
