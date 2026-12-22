package main

// 1.4.46: تأكيد تفعيل حماية النظام على أقصى مساحة ظل (مش المستخدمة)،
// وسطور نتايج أوامر الاستعادة في القناة بالأرقام.

import (
	"strconv"
	"strings"
	"testing"
)

// ١) السكربت بيحجز مساحة الظل بنفسه بعد التفعيل — ويندوز مابيعملهاش لوحده
// إلا لما أول نقطة تتعمل.
func Test1446ScriptReservesShadowStorage(t *testing.T) {
	s := enableScript
	for _, want := range []string{
		"vssadmin.exe resize shadowstorage /for=C: /on=C:",
		"/maxsize=$pct%",
		"$env:LTB_RP_MAX",
		"Win32_ShadowStorage",
		"MaxSpace",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("السكربت ناقص %q", want)
		}
	}
	if strings.Contains(s, "if([int64]$s.AllocatedSpace -gt $alloc)") {
		t.Fatal("لسه بيختار الظل بالمساحة المستخدمة — المفروض بالأقصى")
	}
}

// ٢) النسبة اللي بتتبعت للسكربت واحدة ومحدودة.
func Test1446MaxSizePctSane(t *testing.T) {
	if restoreMaxSizePct < 1 || restoreMaxSizePct > 20 {
		t.Fatalf("نسبة مساحة الظل غير معقولة: %d", restoreMaxSizePct)
	}
	if restoreMaxSizeEnv() != strconv.Itoa(restoreMaxSizePct) {
		t.Fatalf("النسبة اللي بتتبعت مش مطابقة: %q", restoreMaxSizeEnv())
	}
}

// ٣) القرار على MaxSpace: مستخدمة صفر + أقصى أكبر من صفر = اتفعّلت.
func Test1446VerdictUsesMaxNotAllocated(t *testing.T) {
	ok, why := restoreEnabledVerdict(true, 0, 3_600*1024*1024)
	if !ok {
		t.Fatalf("مستخدمة صفر وأقصى ٣٫٦ جيجا لازم يبقى نجاح، رجع فشل: %s", why)
	}
	if ok, _ := restoreEnabledVerdict(true, 0, 0); ok {
		t.Fatal("أقصى مساحة صفر ماينفعش يبقى نجاح")
	}
	if ok, why := restoreEnabledVerdict(false, 0, 0); ok || why == "" {
		t.Fatal("مفيش ظل على C: لازم يبقى فشل بسببه")
	}
}

// ٤) سطر القناة بعد التفعيل فيه الرقمين، مش كلمة «نجح».
func Test1446EnableSummaryHasNumbers(t *testing.T) {
	s := summaryText(&command{Cmd: "restore-enable"},
		map[string]any{"ok": true, "enabled": true, "allocMB": int64(0), "maxMB": int64(3612)}, true, "")
	if !strings.Contains(s, "3612") {
		t.Fatalf("الأقصى مش في السطر: %s", s)
	}
	if !strings.Contains(s, "حماية النظام اتفعّلت") {
		t.Fatalf("السطر مش واضح: %s", s)
	}
	if strings.Contains(s, "نُفِّذ الأمر") {
		t.Fatalf("السطر رجع للعام: %s", s)
	}
}

// ٥) سطر النقطة فيه الاسم والوقت والتسلسل.
func Test1446RestorePointSummaryHasNameAndSeq(t *testing.T) {
	s := summaryText(&command{Cmd: "restore-point"},
		map[string]any{"ok": true, "name": "LaptopToolbox 1.4.46 — 2026-12-16 21:40",
			"when": "2026-12-16 21:41", "seq": int64(7)}, true, "")
	for _, want := range []string{"LaptopToolbox 1.4.46", "2026-12-16 21:41", "تسلسل 7"} {
		if !strings.Contains(s, want) {
			t.Fatalf("السطر ناقص %q: %s", want, s)
		}
	}
}

// ٦) قراءة الحالة بترجع سطر الحالة نفسه، مش العام.
func Test1446RestoreProgressUsesStateLine(t *testing.T) {
	s := summaryText(&command{Cmd: "restore-progress"},
		map[string]any{"ok": true, "line": "نقطة الاستعادة اتعملت: LaptopToolbox 1.4.46 — 2026-12-16 21:41"}, true, "")
	if !strings.Contains(s, "نقطة الاستعادة اتعملت") {
		t.Fatalf("سطر الحالة مش مستخدم: %s", s)
	}
}

// ٧) سبب الرفض من سجل CBS بيوصل في سطر القناة، مش على الشاشة بس.
func Test1446UpdateDiagSummaryCarriesCBSTail(t *testing.T) {
	s := summaryText(&command{Cmd: "update-diag"},
		map[string]any{"ok": false, "failCode": 50, "packages": int(64),
			"cbs": []string{"2026-12-15 20:43:00, Error CBS Exec: Failed to pin deployment"}}, true, "")
	if !strings.Contains(s, "CBS: ") || !strings.Contains(s, "Failed to pin deployment") {
		t.Fatalf("سطر CBS مش في الملخص: %s", s)
	}
	if !strings.Contains(s, "كود dism 50") {
		t.Fatalf("كود dism مش في الملخص: %s", s)
	}
}
