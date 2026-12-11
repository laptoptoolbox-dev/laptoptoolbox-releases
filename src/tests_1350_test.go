package main

// 1.3.50: تاب «تحديث البرنامج» بقى تاب مستقل ظاهر في الشريط، وزرار التثبيت
// ظاهر دايمًا (مقفول) بدل ما يختفي لحد ما الفحص يلاقي تحديث.

import (
	"os"
	"strings"
	"testing"
)

func readUIFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("ui/" + name)
	if err != nil {
		t.Fatalf("مش قادر أقرا %s: %v", name, err)
	}
	return string(b)
}

// التاب موجود في الشريط، وليه قسم، والقسم فيه زرار البحث والتثبيت.
func TestUpdateTabExistsInNavAndSections(t *testing.T) {
	html := readUIFile(t, "index.html")
	if !strings.Contains(html, `data-tab="update"`) {
		t.Fatal("تاب «تحديث البرنامج» مش في شريط التابات")
	}
	if !strings.Contains(html, `<section id="update"`) {
		t.Fatal("مفيش قسم للتاب update")
	}
	iSec := strings.Index(html, `<section id="update"`)
	iChk := strings.Index(html, `id="bupdchk"`)
	iGo := strings.Index(html, `id="bupdgo"`)
	if iChk < iSec || iGo < iSec {
		t.Fatal("أزرار التحديث مش جوه تاب التحديث")
	}
}

// قسم التحديث اتشال من تاب «التحديثات والفحص» عشان مايبقاش مدفون تحت إعدادات تانية.
func TestUpdateSectionMovedOutOfToolsTab(t *testing.T) {
	html := readUIFile(t, "index.html")
	iTools := strings.Index(html, `<section id="tools"`)
	iUpdate := strings.Index(html, `<section id="update"`)
	iInstall := strings.Index(html, `<section id="install"`)
	if !(iTools < iUpdate && iUpdate < iInstall) {
		t.Fatal("تاب التحديث مش بين «التحديثات والفحص» و«تثبيت ويندوز»")
	}
	inside := html[iTools:iUpdate]
	if strings.Contains(inside, `id="bupdchk"`) || strings.Contains(inside, `id="bupdgo"`) {
		t.Fatal("أزرار تحديث البرنامج لسه جوه تاب التحديثات والفحص")
	}
}

// زرار التثبيت ظاهر دايمًا: مقفول، مش مخفي.
func TestInstallButtonAlwaysPresentAndDisabled(t *testing.T) {
	html := readUIFile(t, "index.html")
	i := strings.Index(html, `id="bupdgo"`)
	if i < 0 {
		t.Fatal("زرار التثبيت مش موجود")
	}
	tag := html[i-200 : i+200]
	if strings.Contains(tag, `hidden`) && strings.Contains(html[i-60:i+60], "hidden") {
		t.Fatal("زرار التثبيت لسه مخفي في الماركب")
	}
	if !strings.Contains(tag, "disabled") {
		t.Fatal("زرار التثبيت مش مقفول من الأول")
	}
	js := readUIFile(t, "app.js")
	if strings.Contains(js, "$('#bupdgo').hidden") {
		t.Fatal("الجافاسكريبت لسه بيخفي زرار التثبيت")
	}
	if !strings.Contains(js, "setUpdInstallReady") {
		t.Fatal("مفيش دالة بتفتح/تقفل زرار التثبيت")
	}
}

// التاب داخل في قايمة التابات اللي بتتبدّل، وإلا مش هيتفتح.
func TestUpdateTabIsInSwitchList(t *testing.T) {
	js := readUIFile(t, "app.js")
	if !strings.Contains(js, "'update'") {
		t.Fatal("تاب update مش في قايمة تبديل التابات")
	}
}
