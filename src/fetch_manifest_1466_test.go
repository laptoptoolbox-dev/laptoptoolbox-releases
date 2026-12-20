package main

// 1.4.66 (ملاحظة الـQA): فحص https في fetchManifest كان من غير اختبار — السويت
// فضل أخضر لما اتشال. الاختبار ده بيفشل لو الفحص اتشال.

import (
	"strings"
	"testing"
)

func TestFetchManifestRejectsPlainHTTP(t *testing.T) {
	for _, u := range []string{
		"http://raw.githubusercontent.com/x/y/main/manifest.json",
		"http://127.0.0.1:8080/manifest.json",
		"ftp://example.com/manifest.json",
		"",
	} {
		if _, err := fetchManifest(u); err == nil {
			t.Fatalf("fetchManifest(%q) قبل عنوان مش https", u)
		} else if !strings.Contains(err.Error(), "https") {
			t.Fatalf("fetchManifest(%q) رجّع خطأ مش بيقول إن السبب https: %v", u, err)
		}
	}
}
