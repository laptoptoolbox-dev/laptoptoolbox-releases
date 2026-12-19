package main

// اختبارات شبكة أمان الإقلاع (1.4.8).

import (
	"strings"
	"testing"
)

// أي خطأ داخلي وقت الإقلاع لازم يظهر للمستخدم بنص عربي فيه مكان السجل،
// مش يقفل البرنامج في صمت.
func TestStartupPanicMessageIsArabicAndPointsToLog(t *testing.T) {
	handoffDataDir(t)
	msg := startupPanicMessage("nil map write")
	if !strings.Contains(msg, "خطأ داخلي") {
		t.Fatalf("النص مش بيقول إنه خطأ داخلي: %q", msg)
	}
	if !strings.Contains(msg, "app.log") {
		t.Fatalf("النص مش بيدل على ملف السجل: %q", msg)
	}
	if !strings.Contains(msg, "nil map write") {
		t.Fatalf("سبب الخطأ مش مذكور: %q", msg)
	}
}

// main() بيمسك أي panic ويكتبه في السجل — مفيش موت في صمت.
func TestMainCatchesStartupPanic(t *testing.T) {
	src := readFileT(t, "main.go")
	if !strings.Contains(src, "defer func() {") || !strings.Contains(src, "recover()") {
		t.Fatal("main() مفيش فيه شبكة أمان تمسك الـpanic")
	}
	if !strings.Contains(src, "fatal-panic") {
		t.Fatal("الـpanic مش بيتسجل في السجل")
	}
	if !strings.Contains(src, "fatalBox(startupPanicMessage(r))") {
		t.Fatal("الـpanic مش بيظهر للمستخدم على الشاشة")
	}
}
