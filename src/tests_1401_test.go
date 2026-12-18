package main

// 1.4.1: عيوب فحص 1.4.0 — مساحة مش مقروءة متتطبعش كصفر، ومفيش مزاحمة
// لفحص شغال، وعنوان تاب التحديث.

import (
	"strings"
	"testing"
)

func TestUnreadableFreeSpaceIsNotZero(t *testing.T) {
	js := readFileT(t, "ui/app.js")
	if !strings.Contains(js, "r.free_ok === false") {
		t.Fatal("الواجهة مش بتفحص free_ok قبل ما تطبع المساحة")
	}
	if !strings.Contains(js, "مش مقروءة") {
		t.Fatal("مفيش نص يقول إن المساحة مش مقروءة")
	}
	// ممنوع تطبع صفر على إنه قياس لما القراءة فشلت.
	i := strings.Index(js, "const spaceLine")
	if i < 0 {
		t.Fatal("مفيش سطر بيبني رسالة المساحة")
	}
	block := js[i:]
	if j := strings.Index(block, "head.appendChild"); j > 0 {
		block = block[:j]
	}
	if !strings.Contains(block, "free_ok") {
		t.Fatal("سطر المساحة مش متفرّع على free_ok")
	}
}

func TestSpaceTopRefusesWhileScanning(t *testing.T) {
	sp := readFileT(t, "space.go")
	if !strings.Contains(sp, "busy := len(scanRunning) > 0") {
		t.Fatal("مفيش منع للمزاحمة مع فحص شغال")
	}
	if !strings.Contains(sp, `"busy": true`) {
		t.Fatal("الرد مش بيقول إن فيه فحص شغال")
	}
	js := readFileT(t, "ui/app.js")
	if !strings.Contains(js, "r.busy") {
		t.Fatal("الواجهة مش بتفهم رد الانشغال")
	}
	if !strings.Contains(js, "bspTop.disabled = true") {
		t.Fatal("الزر مش بيتقفل وقت التشغيل، فممكن يتضغط مرتين")
	}
}

func TestUpdateTabHasItsOwnTitle(t *testing.T) {
	js := readFileT(t, "ui/app.js")
	i := strings.Index(js, "const MIH = {")
	if i < 0 {
		t.Fatal("مفيش جدول عناوين")
	}
	block := js[i:]
	if j := strings.Index(block, "};"); j > 0 {
		block = block[:j]
	}
	if !strings.Contains(block, "update: {") {
		t.Fatal("تاب التحديث مش في جدول العناوين، فبيفضل عنوانه صحة الجهاز")
	}
	if !strings.Contains(block, "'تحديث البرنامج'") {
		t.Fatal("عنوان تاب التحديث مش مكتوب")
	}
}
