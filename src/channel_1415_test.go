package main

// 1.4.15: سطر نتيجة iso-progress كان بيطلع «نُفِّذ الأمر» من غير رقم،
// فالمستخدم كان بيقرا إن حاجة حصلت من غير ما يعرف النسبة ولا الحجم.

import (
	"strings"
	"testing"
)

func TestIsoProgressSummaryCarriesPercent(t *testing.T) {
	sum := map[string]any{
		"ok": true, "percent": 38, "downloaded": int64(2200 * 1024 * 1024),
		"total": int64(5900 * 1024 * 1024), "done": false, "active": true,
	}
	s := summaryText(&command{Cmd: "iso-progress"}, sum, true, "")
	if !strings.Contains(s, "38%") {
		t.Fatalf("النسبة مش في السطر: %q", s)
	}
	if !strings.Contains(s, "جيجابايت") {
		t.Fatalf("الحجم مش في السطر: %q", s)
	}
	if strings.Contains(s, "نُفِّذ الأمر") {
		t.Fatalf("رجع للسطر العام من غير رقم: %q", s)
	}
}

func TestIsoProgressSummaryHonestStates(t *testing.T) {
	idle := summaryText(&command{Cmd: "iso-progress"}, map[string]any{"ok": true, "active": false, "done": false}, true, "")
	if !strings.Contains(idle, "مفيش تنزيل") {
		t.Fatalf("حالة «مفيش تنزيل» مش واضحة: %q", idle)
	}
	failed := summaryText(&command{Cmd: "iso-progress"}, map[string]any{"ok": true, "active": true, "why": "الاتصال انقطع"}, true, "")
	if !strings.Contains(failed, "الاتصال انقطع") {
		t.Fatalf("سبب التوقف مش في السطر: %q", failed)
	}
	done := summaryText(&command{Cmd: "iso-progress"}, map[string]any{"ok": true, "done": true, "total": int64(5900 * 1024 * 1024)}, true, "")
	if !strings.Contains(done, "100%") {
		t.Fatalf("حالة الخلاص مش واضحة: %q", done)
	}
}

func TestIsoStartSummaryShowsRejectReason(t *testing.T) {
	s := summaryText(&command{Cmd: "iso-start"}, map[string]any{"ok": false, "why": "مايكروسوفت رفضت الطلب (403)"}, true, "")
	if !strings.Contains(s, "403") {
		t.Fatalf("سبب الرفض مش في السطر: %q", s)
	}
}
