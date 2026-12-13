package main

// 1.4.21: الفحص الذاتي لازم يشتغل، يقول الحقيقة، ويكتب سطرًا واحدًا مقروءًا.

import (
	"strings"
	"testing"
	"time"
)

func TestSelfTestRunsAndReports(t *testing.T) {
	withDataDir(t)
	res := runSelfTest(time.Now())
	if res.Total < 10 {
		t.Fatalf("عدد الفحوص %d — قليل جدًا", res.Total)
	}
	if res.Passed < 0 || res.Passed > res.Total {
		t.Fatalf("عدد الناجح %d من %d غير منطقي", res.Passed, res.Total)
	}
	if !strings.HasPrefix(res.Line, "فحص ذاتي: ") {
		t.Fatalf("سطر الشات مش بالشكل المطلوب: %q", res.Line)
	}
	if !strings.HasPrefix(res.Log, "selftest: ") {
		t.Fatalf("سطر السجل مش بالشكل المطلوب: %q", res.Log)
	}
	// كل فحص فاشل لازم يكون له سبب مكتوب
	for _, it := range res.Items {
		if !it.OK && strings.TrimSpace(it.Why) == "" {
			t.Fatalf("الفحص %q فشل من غير سبب", it.ID)
		}
	}
}

func TestSelfTestFailsLoudlyWhenSomethingIsMissing(t *testing.T) {
	withDataDir(t)
	old := defaultUpdateManifest
	defaultUpdateManifest = ""
	t.Cleanup(func() { defaultUpdateManifest = old })
	res := runSelfTest(time.Now())
	found := false
	for _, it := range res.Items {
		if it.ID == "update-url" {
			found = true
			if it.OK {
				t.Fatal("عنوان التحديث فاضي والمفروض الفحص يفشل")
			}
			if !strings.Contains(res.Log, "update-url") {
				t.Fatalf("السجل مش فيه معرّف الفحص الفاشل: %q", res.Log)
			}
		}
	}
	if !found {
		t.Fatal("فحص عنوان التحديث مش موجود")
	}
}
