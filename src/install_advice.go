package main

// 1.3.41: تحويل اللي اتقاس فعلًا إلى قياسات الترشيح. المنطق هنا نقي عشان
// يتختبر على أي جهاز: بياخد خريطة الفحص (زي ما بترجع من Windows) ويطلّع
// instMeasurements. أي مفتاح ناقص = «مش مقروء»، مش صفر مخترع.

import (
	"strconv"
	"strings"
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

	// Secure Boot: 1 مفعّل، 0 مقفول، وأي حاجة تانية مش مقروء.
	if v, ok := s.Probe["SecureBoot"]; ok && v != nil {
		switch numOf(s.Probe, "SecureBoot") {
		case 1:
			m.SecureBoot = "on"
		case 0:
			m.SecureBoot = "off"
		default:
			m.SecureBoot = "unknown"
		}
	} else {
		m.SecureBoot = "unknown"
	}

	// TPM: نسخة مقروءة = جاهز. خطأ صريح أو فاضي = مش مقروء (مش «مش موجود»
	// من غير دليل).
	if strOf(s.Probe, "Tpm") != "" {
		m.TPM = "ready"
	} else {
		m.TPM = "unknown"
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

func orUnknown(v string) string {
	switch v {
	case "on", "off", "present", "absent":
		return v
	}
	return "unknown"
}
