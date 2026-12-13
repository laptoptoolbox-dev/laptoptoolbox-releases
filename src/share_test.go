package main

import (
	"strings"
	"testing"
	"time"
)

func TestSplitForWALimits(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 400; i++ {
		b.WriteString("- بند رقم " + strings.Repeat("ا", 20) + "\n")
	}
	text := b.String()
	parts := splitForWA(text, 1000)
	if len(parts) < 2 {
		t.Fatalf("text not split: %d parts", len(parts))
	}
	for i, p := range parts {
		if n := len([]rune(p)); n > 1000 {
			t.Fatalf("part %d is %d runes (limit 1000)", i+1, n)
		}
		want := "(" + itoa(i+1) + "/" + itoa(len(parts)) + ")"
		if !strings.HasPrefix(p, want) {
			t.Fatalf("part %d missing numbering %q: %.40q", i+1, want, p)
		}
	}
	// مفيش محتوى ضاع
	joined := ""
	for _, p := range parts {
		i := strings.Index(p, ") ")
		joined += p[i+2:] + "\n"
	}
	if strings.Count(joined, "بند رقم") != 400 {
		t.Fatalf("content lost: %d items", strings.Count(joined, "بند رقم"))
	}
}

func TestSplitForWALongLineMarked(t *testing.T) {
	long := strings.Repeat("كلمة ", 900) // سطر واحد أطول من الحد
	parts := splitForWA(long, 800)
	if len(parts) < 2 {
		t.Fatalf("long line not split: %d", len(parts))
	}
	if !strings.Contains(parts[0], "تكملة في الجزء الذي يليه") {
		t.Fatal("cut not marked in the first part")
	}
	if !strings.Contains(parts[1], "(تكملة)") {
		t.Fatal("continuation not marked in the next part")
	}
	for i, p := range parts {
		if n := len([]rune(p)); n > 800 {
			t.Fatalf("part %d over limit: %d", i+1, n)
		}
	}
}

func TestSplitForWAShortText(t *testing.T) {
	parts := splitForWA("سطر واحد", 4096)
	if len(parts) != 1 || parts[0] != "(1/1) سطر واحد" {
		t.Fatalf("got %q", parts)
	}
}

func TestWAURL(t *testing.T) {
	u := waURL("سطر أول\nسطر تاني & 100%")
	if !strings.HasPrefix(u, "https://wa.me/16508702892?text=") {
		t.Fatalf("bad base: %s", u)
	}
	if strings.ContainsAny(u, "\n\r ") {
		t.Fatalf("unencoded whitespace in url: %s", u)
	}
	if !strings.Contains(u, "%20") {
		t.Fatalf("space not encoded as %%20: %s", u)
	}
	if strings.Contains(u, "+") {
		t.Fatal("plus sign used for space")
	}
}

func TestReportPlainNeedsScan(t *testing.T) {
	oldRep, oldRaw := lastRep, lastRaw
	lastRep, lastRaw = nil, nil
	defer func() { lastRep, lastRaw = oldRep, oldRaw }()
	if _, err := reportPlain(); err == nil {
		t.Fatal("report generated without a scan")
	}
}

func TestReportPlainHasContent(t *testing.T) {
	oldRep, oldRaw := lastRep, lastRaw
	defer func() { lastRep, lastRaw = oldRep, oldRaw }()
	lastRaw = &Raw{At: time.Now()}
	lastRep = &Report{Cards: []Card{{K: "الذاكرة", V: "40% مستخدمة", Sub: "4 من 8 جيجا"}}}
	txt, err := reportPlain()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(txt, "\ufeff") || strings.Contains(txt, "\r") {
		t.Fatal("report text not clean")
	}
	if !strings.Contains(txt, "تقرير صحة اللابتوب") || !strings.Contains(txt, "الذاكرة") {
		t.Fatalf("report missing content: %q", txt[:80])
	}
	parts := splitForWA(txt, 4096)
	if len(parts) != 1 {
		t.Fatalf("small report split into %d parts", len(parts))
	}
}
