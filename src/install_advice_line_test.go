package main

// 1.4.24: سطر قراءة جهاز التسطيب — كل حقل مقروء بيظهر، والمش مقروء بيقولها.
// 1.4.25: الأحجام جيجا/ميجا مش صيغة علمية، اسم القرص مابيتطبعش، ونص خطأ
// ويندوز عربي ومنضّف.

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestInstallAdviceLineShowsMeasuredFields(t *testing.T) {
	d := map[string]any{
		"Caption": "Microsoft Windows 10 Pro", "Build": "19045", "Cpu": "Intel Core i5-8250U",
		"CpuCores": float64(4), "RAM": float64(3935000000), "Free": float64(16000000000), "Total": float64(77000000000),
		"Firmware": "UEFI", "SecureBoot": float64(1), "Tpm": "2.0", "TpmEnabled": true, "TpmActivated": true,
		"Disks": []any{map[string]any{"FriendlyName": "SAMSUNG MZVLW256", "BusType": "NVMe", "PartitionStyle": "GPT", "MediaType": "SSD"}},
	}
	line := installAdviceLine(d, "")
	for _, want := range []string{"Windows 10", "19045", "i5-8250U", "UEFI", "Secure Boot: مفعّل", "TPM: 2.0", "SSD", "GPT"} {
		if !strings.Contains(line, want) {
			t.Fatalf("السطر ناقص %q: %s", want, line)
		}
	}
}

func TestInstallAdviceLineSaysUnreadNotZero(t *testing.T) {
	line := installAdviceLine(map[string]any{"Caption": "Windows 10 Pro"}, "")
	if !strings.Contains(line, "TPM: مش مقروء") {
		t.Fatalf("TPM مش مقروء لازم تتقال صريح: %s", line)
	}
	if !strings.Contains(line, "Secure Boot: مش مقروء") {
		t.Fatalf("Secure Boot مش مقروء لازم تتقال صريح: %s", line)
	}
	if !strings.Contains(line, "الرام: مش مقروء") {
		t.Fatalf("الرام مش مقروء لازم تتقال صريح: %s", line)
	}
}

func TestInstallAdviceLineReportsProbeFailure(t *testing.T) {
	line := installAdviceLine(nil, "PowerShell مش بيرد")
	if !strings.Contains(line, "فشلت") || !strings.Contains(line, "PowerShell") {
		t.Fatalf("فشل القراءة لازم يبان بسببه: %s", line)
	}
}

// عيب 1.4.24: الأرقام كانت بتطلع 4.126466048e+09.
func TestInstallAdviceLineSizesAreReadableNotScientific(t *testing.T) {
	d := map[string]any{
		"Caption": "Microsoft Windows 10 Pro", "Build": "19045",
		"RAM": float64(4126466048), "Free": float64(16184188928), "Total": float64(77108547584),
	}
	line := installAdviceLine(d, "")
	if strings.Contains(line, "e+") || strings.Contains(line, "E+") {
		t.Fatalf("السطر فيه صيغة علمية: %s", line)
	}
	for _, want := range []string{"الرام: 3.8 جيجا", "C: فاضي 15.1 جيجا من 71.8 جيجا"} {
		if !strings.Contains(line, want) {
			t.Fatalf("السطر ناقص %q: %s", want, line)
		}
	}
}

// 1.4.25: اسم القرص بصمة جهاز — مابيتطبعش، حتى لو موجود في القراءة.
func TestInstallAdviceLineHidesDiskName(t *testing.T) {
	d := map[string]any{
		"Caption": "Microsoft Windows 10 Pro",
		"Disks": []any{map[string]any{
			"FriendlyName": "ST500LT012-1DG142", "BusType": "SATA",
			"PartitionStyle": "GPT", "MediaType": "HDD",
		}},
	}
	line := installAdviceLine(d, "")
	if strings.Contains(line, "ST500LT012") {
		t.Fatalf("اسم القرص ظهر في السطر: %s", line)
	}
	if !strings.Contains(line, "HDD") || !strings.Contains(line, "GPT") {
		t.Fatalf("نوع القرص ونظام التقسيم لازم يظهروا: %s", line)
	}
}

// نوع القرص مش مقروء = تتقال، مش يتخمّن من الاسم.
func TestInstallAdviceLineDiskTypeUnreadable(t *testing.T) {
	d := map[string]any{
		"Caption": "Microsoft Windows 10 Pro",
		"Disks":   []any{map[string]any{"FriendlyName": "SomeDisk", "PartitionStyle": "MBR", "MediaType": "Unspecified"}},
	}
	line := installAdviceLine(d, "")
	if !strings.Contains(line, "النوع مش مقروء") {
		t.Fatalf("نوع القرص المش مقروء لازم يتقال: %s", line)
	}
	if !strings.Contains(line, "MBR") {
		t.Fatalf("نظام التقسيم ضاع: %s", line)
	}
}

// عيب 1.4.24: نص خطأ TPM كان إنجليزي ومشفّر. دلوقتي عربي بكوده.
func TestInstallAdviceLineTpmErrorArabicWithCode(t *testing.T) {
	d := map[string]any{"Caption": "Microsoft Windows 10 Pro", "TpmErr": "Access is denied. (0x80070005)"}
	line := installAdviceLine(d, "")
	if !strings.Contains(line, "النظام رفض الصلاحية") {
		t.Fatalf("سبب TPM لازم يتحوّل لعربي: %s", line)
	}
	if !strings.Contains(line, "0x80070005") {
		t.Fatalf("كود الخطأ ضاع: %s", line)
	}
	for _, bad := range []string{"Access", "denied"} {
		if strings.Contains(line, bad) {
			t.Fatalf("السطر فيه إنجليزي خام %q: %s", bad, line)
		}
	}
}

// بايتات مش UTF-8 جوه قراءة ويندوز ممنوع توصل للمستخدم.
func TestInstallAdviceLineScrubsBadBytes(t *testing.T) {
	d := map[string]any{
		"Caption": "Windows 10 Pro \xff\xfe\x80 Edition",
		"Cpu":     "Intel\xff Celeron",
	}
	line := installAdviceLine(d, "")
	if !utf8.ValidString(line) {
		t.Fatalf("السطر مش UTF-8 صالح: %q", line)
	}
	if strings.Contains(line, "\ufffd") {
		t.Fatalf("السطر فيه حرف بديل: %q", line)
	}
	if strings.Contains(line, "Windows 10 Pro") == false {
		t.Fatalf("النص الصالح ضاع: %q", line)
	}
}

func TestInstallAdviceLineBooleansAreArabic(t *testing.T) {
	d := map[string]any{"Caption": "Windows 10 Pro", "Tpm": "1.2", "TpmEnabled": true, "TpmActivated": false}
	line := installAdviceLine(d, "")
	if !strings.Contains(line, "مفعّل=نعم") || !strings.Contains(line, "مُفعَّل بالكامل=لأ") {
		t.Fatalf("حالة التفعيل لازم تكون عربي: %s", line)
	}
}

func TestAdvBytesUnits(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{4126466048, "3.8 جيجا"},
		{16184188928, "15.1 جيجا"},
		{512 * 1024 * 1024, "512 ميجا"},
		{8 * 1024, "8 كيلو"},
	}
	for _, c := range cases {
		if got := advBytes(c.in); got != c.want {
			t.Errorf("advBytes(%d) = %q، المتوقع %q", c.in, got, c.want)
		}
	}
}

// القص بالبايت كان ممكن يقسم حرف عربي فيطلع نص مشفّر.
func TestFirstNIsRuneSafe(t *testing.T) {
	s := "القرص مش مقروء"
	got := firstN(s, 5)
	if !utf8.ValidString(got) {
		t.Fatalf("firstN رجّع نص مش UTF-8: %q", got)
	}
	if n := utf8.RuneCountInString(strings.TrimSuffix(got, "…")); n != 5 {
		t.Fatalf("firstN قص %d حرف بدل 5: %q", n, got)
	}
	if got := firstN("abc", 5); got != "abc" {
		t.Fatalf("firstN قص نص أقصر من الحد: %q", got)
	}
	for _, r := range got {
		if unicode.Is(unicode.Cf, r) {
			t.Fatalf("firstN ساب حرف تحكم: %q", got)
		}
	}
}
