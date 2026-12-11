package main

import (
	"strings"
	"testing"
)

func base() instMeasurements {
	return instMeasurements{
		TotalC: 500 * (1 << 30), FreeC: 180 * (1 << 30),
		TotalD: 1000 * (1 << 30), FreeD: 700 * (1 << 30),
		RAMBytes: 16 * 1024 * 1024 * 1024,
		ISO:      5_900_000_000, Programs: 142, ProgramsSized: 100,
		BitLocker: "off", OEMKey: "present", SecureBoot: "on", TPM: "ready", Firmware: "uefi",
		Build: 22631, BuildName: "23H2", IsWin11: true,
		LatestOK: true, LatestName: "99H9", LatestBuild: 99999, LatestServiced: true, LatestEnd: "2029-10-09",
		BackupVerified: true, BackupFiles: 12345, BackupBytes: 48_200_000_000, BackupDir: `D:\backup`,
	}
}

func line(a instAdvice, i int) string { return a.Lines[i] }

// ١) سعة القرص والفاضي رقمين منفصلين، ومش متلخبطين.
func TestQA1341DiskCapacitySeparateFromFree(t *testing.T) {
	m := base()
	m.TotalC = 500 * (1 << 30)
	m.FreeC = 15 * (1 << 30)
	a := buildAdvice(m)
	l := line(a, 1)
	if !strings.Contains(l, "السعة 500.0 جيجا") || !strings.Contains(l, "الفاضي 15.0 جيجا") {
		t.Fatalf("السعة والفاضي مش ظاهرين منفصلين: %q", l)
	}
	if strings.Contains(l, "السعة 15.0") {
		t.Fatalf("الفاضي اتحسب سعة: %q", l)
	}
}

// ٢) ٢٠ جيجا إرشاد مش شرط.
func TestQA1341LowSpaceIsGuidanceNotGate(t *testing.T) {
	m := base()
	m.FreeC = 5 * (1 << 30)
	a := buildAdvice(m)
	if !a.Ready || a.Path != "windows-update" {
		t.Fatalf("المساحة قفلت أو غيّرت المسار: %v %s", a.Blockers, a.Path)
	}
	if !strings.Contains(line(a, 1), "إرشاد مش شرط") {
		t.Fatalf("مش بيقول إنها إرشاد: %q", line(a, 1))
	}
	if strings.Contains(strings.Join(a.Blockers, " "), "مساحة") {
		t.Fatalf("المساحة بقت مانع: %v", a.Blockers)
	}
}

// ٣) Secure Boot مقفول: يتقال صريح، مش مانع، ومفيش تغيير.
func TestQA1341SecureBootOffReportedNotChanged(t *testing.T) {
	m := base()
	m.SecureBoot = "off"
	a := buildAdvice(m)
	if !strings.Contains(line(a, 2), "Secure Boot مقفول") || !strings.Contains(line(a, 2), "مش بنغيّره") {
		t.Fatalf("Secure Boot مقفول مش واضح: %q", line(a, 2))
	}
	if !a.Ready {
		t.Fatalf("Secure Boot قفل الزرار وهو مش شرط للترقية: %v", a.Blockers)
	}
	for _, b := range a.Blockers {
		if strings.Contains(b, "Secure Boot") {
			t.Fatalf("Secure Boot اتحول لمانع: %v", a.Blockers)
		}
	}
}

// ٤) النسخة المستهدفة بتيجي من القياس، وبتتعرض بسببها.
func TestQA1341TargetVersionComesFromMeasurement(t *testing.T) {
	a := buildAdvice(base())
	if a.Target != "99H9" {
		t.Fatalf("النسخة المستهدفة %q مش من القياس", a.Target)
	}
	if !strings.Contains(line(a, 0), "99H9") || !strings.Contains(line(a, 0), "99999") {
		t.Fatalf("السطر مش فيه النسخة المقروءة: %q", line(a, 0))
	}
	if !strings.Contains(a.PathWhy, "99H9") || !strings.Contains(a.PathWhy, "99999") {
		t.Fatalf("السبب مش فيه النسخة والبناء: %q", a.PathWhy)
	}
}

// ٥) Release Health مش مقروء: مفيش نسخة مخترعة، ومفيش ادّعاء تحديث.
func TestQA1341LatestUnknownStaysHonest(t *testing.T) {
	m := base()
	m.LatestOK, m.LatestBuild, m.LatestName = false, 0, ""
	a := buildAdvice(m)
	if !strings.Contains(line(a, 0), "مش قادر أقرا") {
		t.Fatalf("ادّعى معرفة أحدث إصدار: %q", line(a, 0))
	}
	if a.Target != "" {
		t.Fatalf("رشّح نسخة من غير قراءة: %q", a.Target)
	}
	if strings.Contains(line(a, 0), "إنت عليه") {
		t.Fatalf("قال محدّث من غير قراءة: %q", line(a, 0))
	}
	if a.Path != "windows-update" || !a.Ready {
		t.Fatalf("الترقية اتقفلت بسبب قراءة فاشلة: %v %s", a.Blockers, a.Path)
	}
}

// ٦) الترقية العادية Windows Update، والسبب فيه أرقام الأهلية.
func TestQA1341PrefersWindowsUpdateWithEligibilityFacts(t *testing.T) {
	a := buildAdvice(base())
	if a.Path != "windows-update" {
		t.Fatalf("المسار %q مش windows-update", a.Path)
	}
	for _, want := range []string{"Windows Update", "رام 16.0 جيجا", "قرص 500.0 جيجا", "TPM جاهز", "142 برنامج"} {
		if !strings.Contains(a.PathWhy, want) {
			t.Fatalf("السبب ناقص %q: %q", want, a.PathWhy)
		}
	}
	if !strings.Contains(line(a, 4), "Windows Update") {
		t.Fatalf("السطر الأخير مش بيقول الزرار: %q", line(a, 4))
	}
}

// ٧) الأهلية: جهاز مش ويندوز 11 وناقص TPM = مانع بسبب مواصفات.
// وجهاز شغال ويندوز 11 بTPM مش مقروء = مش مانع (الأهلية مؤكدة بالواقع).
func TestQA1341EligibilityRules(t *testing.T) {
	m := base()
	m.IsWin11 = false
	m.TPM = "absent"
	a := buildAdvice(m)
	if a.Path != "blocked" || a.Ready {
		t.Fatalf("جهاز غير مطابق عدّى: %s %v", a.Path, a.Blockers)
	}
	if !strings.Contains(strings.Join(a.Blockers, " "), "مواصفات") {
		t.Fatalf("السبب مش بيقول مواصفات: %v", a.Blockers)
	}

	m = base()
	m.TPM = "unknown"
	a = buildAdvice(m)
	if !a.Ready || a.Path != "windows-update" {
		t.Fatalf("جهاز شغال ويندوز 11 اتقفل بسبب TPM مش مقروء: %v %s", a.Blockers, a.Path)
	}
}

// ٨) كل مانع حقيقي بيقفل الزرار ويظهر بالاسم.
func TestQA1341BlockersCloseTheButton(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*instMeasurements)
		want   string
	}{
		{"بدون نسخة", func(m *instMeasurements) { m.BackupVerified = false }, "نسخة احتياطية"},
		{"تشفير مفعّل", func(m *instMeasurements) { m.BitLocker = "on" }, "تشفير القرص"},
		{"بدون مفتاح", func(m *instMeasurements) { m.OEMKey = "absent" }, "مفتاح تفعيل"},
		{"بناء مش مقروء", func(m *instMeasurements) { m.Build = 0 }, "بناء ويندوز"},
	}
	for _, c := range cases {
		m := base()
		c.mutate(&m)
		a := buildAdvice(m)
		if a.Ready {
			t.Fatalf("%s: اتقال جاهز وهو ناقص", c.name)
		}
		if !strings.Contains(strings.Join(a.Blockers, " · "), c.want) {
			t.Fatalf("%s: الناقص مش مذكور: %v", c.name, a.Blockers)
		}
		if !strings.Contains(line(a, 4), "مقفول") {
			t.Fatalf("%s: السطر الأخير مش بيقول مقفول: %q", c.name, line(a, 4))
		}
	}
}

// ٩) على أحدث إصدار: ملف موجود = تسطيب، ملف ناقص = مفيش حاجة تتعمل.
func TestQA1341OnLatestBuild(t *testing.T) {
	m := base()
	m.Build = m.LatestBuild
	a := buildAdvice(m)
	if a.Path != "media" || !a.Ready {
		t.Fatalf("مع ملف موجود: %s ready=%v", a.Path, a.Ready)
	}
	m.ISO = 0
	a = buildAdvice(m)
	if a.Path != "none" || a.Ready {
		t.Fatalf("مع ملف ناقص: %s ready=%v", a.Path, a.Ready)
	}
	if !strings.Contains(line(a, 4), "مفيش زرار") {
		t.Fatalf("السطر الأخير مش بيقول مفيش زرار: %q", line(a, 4))
	}
}

// ١٠) جهاز ببناء أعلى من الإصدار العام: مفيش ترقية، ومفيش ترشيح نزول.
func TestQA1341NewerThanGeneralRelease(t *testing.T) {
	m := base()
	m.Build = m.LatestBuild + 5000
	m.ISO = 0
	a := buildAdvice(m)
	if a.Path != "none" {
		t.Fatalf("المسار %q ولازم none", a.Path)
	}
	if strings.Contains(a.PathWhy, "الترقية إلى") {
		t.Fatalf("رشّح ترقية لجهاز أحدث: %q", a.PathWhy)
	}
}

// ١١) قياسات فاضية: ممنوع «جاهز» أو ادّعاء حاجة.
func TestQA1341EmptyMeasurementsNeverReady(t *testing.T) {
	a := buildAdvice(instMeasurements{})
	if a.Ready {
		t.Fatal("قال جاهز من غير أي قياس")
	}
	if a.Path != "blocked" || a.Target != "" {
		t.Fatalf("المسار %q والهدف %q", a.Path, a.Target)
	}
	if strings.Contains(line(a, 0), "إنت عليه") {
		t.Fatalf("ادّعى حاجة من غير قياس: %q", line(a, 0))
	}
	if len(a.Lines) != 5 {
		t.Fatalf("عدد السطور %d مش ٥", len(a.Lines))
	}
}

// ١٢) الدعم: إصدار مدعوم بيتقال لحد إمتى، وإصدار خلص دعمه بيتقال صريح + تنبيه.
func TestQA1341ServicingLine(t *testing.T) {
	m := base()
	a := buildAdvice(m)
	if !strings.Contains(line(a, 0), "دعم 99H9 لحد 2029-10-09") {
		t.Fatalf("مش بيقول لحد إمتى الدعم: %q", line(a, 0))
	}
	m.LatestServiced = false
	a = buildAdvice(m)
	if !strings.Contains(line(a, 0), "خلص") {
		t.Fatalf("مش بيقول إن الدعم خلص: %q", line(a, 0))
	}
	if !strings.Contains(strings.Join(a.Notices, " "), "خلص دعمه") {
		t.Fatalf("مفيش تنبيه بالدعم المنتهي: %v", a.Notices)
	}
}
