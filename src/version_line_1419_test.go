package main

// 1.4.19: رقم الإصدار في الشات لازم يكون إصدار البناء اللي شغال فعلًا،
// ومش بيتحسب في المتصفح من أي رد خارجي.

import (
	"strings"
	"testing"
)

func TestIndexHasBuildVersionPlaceholder(t *testing.T) {
	html := readFileT(t, "ui/index.html")
	if !strings.Contains(html, "{{VER}}") {
		t.Fatal("الصفحة مفيهاش مكان لرقم الإصدار")
	}
}

func TestServerFillsVersionInIndex(t *testing.T) {
	b, err := indexWithVersion()
	if err != nil {
		t.Fatalf("مش قادر أجهّز الصفحة: %v", err)
	}
	body := string(b)
	if strings.Contains(body, "{{VER}}") {
		t.Fatal("المكان اتحط من غير ما يتعوّض برقم الإصدار")
	}
	if !strings.Contains(body, version) {
		t.Fatalf("رد الصفحة مش فيه إصدار البناء %q", version)
	}
}
