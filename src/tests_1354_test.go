package main

// 1.3.54: الشريط الجانبي ما يخبّيش تابات من غير ما يقول إن فيه المزيد.

import (
	"os"
	"strings"
	"testing"
)

func TestRailFitsShortWindows(t *testing.T) {
	b, err := os.ReadFile("ui/mihrab.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	for _, must := range []string{"@media (max-height:960px)", "@media (max-height:800px)"} {
		if !strings.Contains(css, must) {
			t.Fatalf("مفيش وضع مضغوط للشريط عند الارتفاع القصير: %s", must)
		}
	}
	if !strings.Contains(css, ".rail nav::-webkit-scrollbar-thumb") {
		t.Fatal("شريط التمرير الجانبي مش ظاهر")
	}
	if !strings.Contains(css, ".rail nav.more") {
		t.Fatal("مفيش علامة إن فيه تابات تحت")
	}
	// الضمانة الأخيرة: الشريط نفسه بيتحرّك لو أطول من النافذة.
	if !strings.Contains(css, "overscroll-behavior:contain") || !strings.Contains(css, ".rail{max-height:100vh") {
		t.Fatal("الشريط مش محمي لو طلع أطول من النافذة")
	}
}

func TestRailMarksOverflowInJS(t *testing.T) {
	b, err := os.ReadFile("ui/extra.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "navOverflowMark") {
		t.Fatal("مفيش كود بيعلّم القايمة إن فيها المزيد")
	}
}
