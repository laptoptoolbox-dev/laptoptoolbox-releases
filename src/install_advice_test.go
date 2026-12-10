package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// probeJSON: خريطة زي اللي بترجع من الفحص فعلًا (أرقام float64 بعد فك JSON).
func probeJSON(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("مش قادر أفك الفحص: %v", err)
	}
	return m
}

func goodProbe(t *testing.T) map[string]any {
	return probeJSON(t, `{"Caption":"Microsoft Windows 11 Pro","Build":"22631","Arch":"64-bit","RAM":17179869184,"Free":193273528320,"Total":536870912000,"DisplayVersion":"23H2","Firmware":"UEFI","SecureBoot":1,"Tpm":"2.0","TpmErr":"","Apps":142,"Sized":100}`)
}

func goodSources(t *testing.T) adviceSources {
	rows := loadFixture(t)
	return adviceSources{
		Probe:       goodProbe(t),
		BitLocker:   "off",
		OEMKey:      "present",
		ISO:         5_900_000_000,
		BackupKnown: true, BackupVerified: true, BackupFiles: 12345,
		BackupBytes: 48_200_000_000, BackupDir: `D:\backup`,
		RH: rhSummary{FetchedAt: time.Now(), Source: releaseHealthURL, Rows: rows},
	}
}

// ١) خريطة فحص حقيقية بتتحول لقياسات كاملة، والترشيح بيسمّي نسخة من الجدول الحقيقي.
func TestQA1341MeasurementsFromRealProbe(t *testing.T) {
	m := measurementsFrom(goodSources(t))
	if !m.IsWin11 || m.Build != 22631 || m.BuildName != "23H2" {
		t.Fatalf("النظام اتقرا غلط: %+v", m)
	}
	if m.RAMBytes != 17179869184 || m.TotalC != 536870912000 || m.FreeC != 193273528320 {
		t.Fatalf("الأرقام اتقرأت غلط: %+v", m)
	}
	if m.SecureBoot != "on" || m.Firmware != "uefi" || m.TPM != "ready" {
		t.Fatalf("الإقلاع اتقرا غلط: %+v", m)
	}
	if m.Programs != 142 || m.ProgramsSized != 100 {
		t.Fatalf("البرامج اتقرأت غلط: %+v", m)
	}
	if !m.LatestOK || m.LatestName != "26H2" || m.LatestBuild != 26300 || !m.LatestServiced {
		t.Fatalf("Release Health ماوصلش صح: %+v", m)
	}
	a := buildAdvice(m)
	if a.Target != "26H2" {
		t.Fatalf("النسخة المرشّحة %q مش من الجدول", a.Target)
	}
	if a.Path != "windows-update" || !a.Ready {
		t.Fatalf("المسار %s ready=%v blockers=%v", a.Path, a.Ready, a.Blockers)
	}
}

// ٢) مفاتيح ناقصة = مش مقروء، مش صفر مخترع ولا ادّعاء «مقفول».
func TestQA1341MissingKeysStayUnknown(t *testing.T) {
	m := measurementsFrom(adviceSources{Probe: map[string]any{}})
	if m.SecureBoot != "unknown" || m.Firmware != "unknown" || m.TPM != "unknown" {
		t.Fatalf("اخترع حالة إقلاع: %+v", m)
	}
	if m.Build != 0 || m.RAMBytes != 0 || m.TotalC != 0 {
		t.Fatalf("اخترع أرقام: %+v", m)
	}
	a := buildAdvice(m)
	if a.Ready {
		t.Fatal("قال جاهز من غير أي قياس")
	}
	if strings.Contains(line(a, 2), "مقفول") {
		t.Fatalf("ادّعى إن Secure Boot مقفول من غير قراءة: %q", line(a, 2))
	}
}

// ٣) خطأ TPM ≠ «مش موجود»: من غير قراءة بنقول مش مقروء.
func TestQA1341TpmErrorIsUnknownNotAbsent(t *testing.T) {
	m := measurementsFrom(adviceSources{Probe: probeJSON(t, `{"Caption":"Microsoft Windows 11 Pro","Build":"22631","Tpm":"","TpmErr":"Access denied","SecureBoot":null}`)})
	if m.TPM != "unknown" {
		t.Fatalf("TPM اتقرأ %q ولازم unknown", m.TPM)
	}
	if m.SecureBoot != "unknown" {
		t.Fatalf("SecureBoot اتقرأ %q ولازم unknown", m.SecureBoot)
	}
}

// ٤) ويندوز 10 على نفس الجهاز: الأهلية بتتفحص بالحدود الرسمية.
func TestQA1341Windows10ChecksEligibility(t *testing.T) {
	src := goodSources(t)
	src.Probe["Caption"] = "Microsoft Windows 10 Pro"
	m := measurementsFrom(src)
	if m.IsWin11 {
		t.Fatal("اتقرأ ويندوز 11 وهو 10")
	}
	a := buildAdvice(m)
	if !a.Ready {
		t.Fatalf("جهاز مطابق بالحدود الرسمية اتقفل: %v", a.Blockers)
	}
	// رام ٢ جيجا = أقل من الحد الأدنى الرسمي.
	src.Probe["RAM"] = float64(2 << 30)
	a = buildAdvice(measurementsFrom(src))
	if a.Ready || !strings.Contains(strings.Join(a.Blockers, " "), "مواصفات") {
		t.Fatalf("جهاز تحت الحد الأدنى عدّى: %v", a.Blockers)
	}
}

// ٥) مفيش سجل نسخة احتياطية: بنقول «مش مسجّلة»، مش «مفيش نسخة».
func TestQA1341BackupUnknownWording(t *testing.T) {
	src := goodSources(t)
	src.BackupKnown, src.BackupVerified = false, false
	a := buildAdvice(measurementsFrom(src))
	if a.Ready {
		t.Fatal("عدّى من غير نسخة متحققة")
	}
	j := strings.Join(a.Blockers, " · ")
	if !strings.Contains(j, "مسجّلة") {
		t.Fatalf("الصياغة بتدّعي إن مفيش نسخة أصلًا: %q", j)
	}
}
