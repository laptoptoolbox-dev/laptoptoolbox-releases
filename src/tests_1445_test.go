package main

// 1.4.45: تلات إصلاحات من الفحص — تأكيد على C: بس، رسالة استلام صادقة،
// وأمر إغلاق يدوي كامل من غير سطر فاضي.

import (
	"strings"
	"testing"
)

// ١) السكربت بيفلتر على فوليوم C: بالـGUID — مش أكبر رقم من كل الأقراص.
func Test1445VerifyScriptFiltersCVolume(t *testing.T) {
	s := enableScript
	for _, want := range []string{"Win32_Volume", "DriveLetter='C:'", "cguid", "-notlike"} {
		if !strings.Contains(s, want) {
			t.Fatalf("السكربت مش بيفلتر على C: — ناقص %q", want)
		}
	}
	// الفلترة جوه الحلقة: أي نتيجة مش على C: بتتخطى قبل ما تتقرا أرقامها.
	if !strings.Contains(s, "if($vp -notlike ('*'+$cguid+'*')){ continue }") {
		t.Fatal("مفيش تخطي لنتايج الأقراص التانية — التأكيد مش مربوط بـC:")
	}
}

// ٢) جملة «شغّلت البرنامج كمسؤول» بتظهر بس لما نكون مرفوعين فعلًا.
func Test1445FailMessageOnlySaysElevatedWhenElevated(t *testing.T) {
	notElev := takeOverFailedMsg("سبب", 4242, false)
	if strings.Contains(notElev, "كمسؤول") {
		t.Fatalf("بيقول شغّلت كمسؤول وإحنا مش مرفوعين:\n%s", notElev)
	}
	elev := takeOverFailedMsg("سبب", 4242, true)
	if !strings.Contains(elev, "كمسؤول") {
		t.Fatalf("المفروض يقول شغّلت كمسؤول لما نكون مرفوعين:\n%s", elev)
	}
}

// ٣) أمر الإغلاق اليدوي كامل: مفيش «افتح Run واكتب:» وبعده فراغ، والـPID بيتبعت.
func Test1445ManualHintNeverDangling(t *testing.T) {
	withPID := manualKillHint(4242)
	if !strings.Contains(withPID, "taskkill /F /PID 4242") {
		t.Fatalf("الـPID مش في الأمر:\n%s", withPID)
	}
	if !strings.Contains(withPID, "taskkill /F /IM LaptopToolbox.exe") {
		t.Fatalf("الأمر العام ناقص:\n%s", withPID)
	}
	noPID := manualKillHint(0)
	if !strings.Contains(noPID, "taskkill /F /IM LaptopToolbox.exe") {
		t.Fatalf("من غير PID لازم يبقى فيه الأمر العام:\n%s", noPID)
	}
	if strings.Contains(noPID, "/PID 0") {
		t.Fatalf("ممنوع PID صفر:\n%s", noPID)
	}
	for _, m := range []string{withPID, noPID, takeOverFailedMsg("سبب", 0, false)} {
		lines := strings.Split(m, "\n")
		for i, ln := range lines {
			if strings.Contains(ln, "اكتب:") {
				if i+1 >= len(lines) || strings.TrimSpace(lines[i+1]) == "" {
					t.Fatalf("تعليمة مقطوعة بعد «اكتب:»:\n%s", m)
				}
				if !strings.Contains(lines[i+1], "taskkill") {
					t.Fatalf("اللي بعد «اكتب:» مش أمر:\n%s", m)
				}
			}
		}
	}
}

// اللي عدّى قبل كده يفضل شغال: منطق السياسة وصفر=فشل ووقف لو C: مش مقروء.
func Test1445PolicyAndZeroStillHold(t *testing.T) {
	if !policyBlocked("1", "غير موجود") || policyBlocked("0", "0") {
		t.Fatal("منطق سياسة المجموعة اتغيّر")
	}
	if !strings.Contains(enableScript, "cguid -ne ''") {
		t.Fatal("لازم يوقف لو قرص C مش مقروء")
	}
}
