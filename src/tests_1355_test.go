package main

// 1.3.55: السبب الحقيقي لاختفاء تاب في الشاشة القصيرة: style.css بيحط
// flex-wrap:wrap على كل nav، فعمود التابات كان بيلفّ لعمود تاني على الجنب
// و .rail{overflow-x:hidden} بيقصّه. الاختبارات دي بتقفل الباب على الرجوع.

import (
	"os"
	"strings"
	"testing"
)

func TestRailNavNeverWraps(t *testing.T) {
	b, err := os.ReadFile("ui/mihrab.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	if !strings.Contains(css, ".rail nav{flex-wrap:nowrap}") {
		t.Fatal("شريط التنقل لسه ممكن يلفّ لعمود تاني (flex-wrap مش nowrap)")
	}
	if !strings.Contains(css, ".rail nav .tab{flex:0 0 auto}") {
		t.Fatal("التابات لسه ممكن تتقلّص لأقل من ارتفاعها")
	}
	if !strings.Contains(css, "@media (max-height:700px)") {
		t.Fatal("مفيش وضع مضغوط لأقصر ارتفاع (٦٠٠ بكسل)")
	}
}

func TestNavOverflowMarkChecksWidth(t *testing.T) {
	b, err := os.ReadFile("ui/extra.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	if !strings.Contains(js, "nav.scrollWidth - nav.clientWidth") {
		t.Fatal("علامة «فيه المزيد» لسه بتقيس الطول بس، فما كانتش تظهر لما التابات تلفّ على الجنب")
	}
	if !strings.Contains(js, "ResizeObserver") {
		t.Fatal("علامة «فيه المزيد» مش بتتحدّث لما حجم النافذة يتغيّر")
	}
}
