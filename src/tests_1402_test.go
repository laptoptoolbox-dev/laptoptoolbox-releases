package main

// 1.4.2: id مكرر في الصفحة = نتيجة بتتكتب في تاب تاني والمستخدم مش شايف حاجة.
// الاختبار ده بيفشل على أي id مكرر، وأي id بيستخدمه الكود ومش موجود في الصفحة.

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func htmlIDs(t *testing.T) (map[string]int, string) {
	t.Helper()
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	re := regexp.MustCompile(`\bid="([^"]+)"`)
	counts := map[string]int{}
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		counts[m[1]]++
	}
	return counts, s
}

func TestNoDuplicateIDs(t *testing.T) {
	counts, _ := htmlIDs(t)
	if len(counts) < 100 {
		t.Fatalf("عدد الـids قليل جدًا (%d) — يمكن القارئ باظ", len(counts))
	}
	for id, n := range counts {
		if n > 1 {
			t.Fatalf("الـid «%s» مكرر %d مرات — أي قراءة بالـid هتاخد الأول وتضيّع التاني", id, n)
		}
	}
}

func TestSpaceTopUsesItsOwnBox(t *testing.T) {
	counts, _ := htmlIDs(t)
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	code := string(js)
	if counts["spctop"] != 1 {
		t.Fatal("صندوق أكبر المجلدات في تاب المساحة مش موجود مرة واحدة")
	}
	if !strings.Contains(code, "$('#spctop')") {
		t.Fatal("الكود مش بيكتب في صندوق تاب المساحة")
	}
	// كل id بيستخدمه الكود بالشكل $('#x') لازم يكون موجود في الصفحة.
	re := regexp.MustCompile(`\$\('#([a-zA-Z0-9_-]+)'\)`)
	missing := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(code, -1) {
		id := m[1]
		if counts[id] == 0 && !missing[id] {
			missing[id] = true
		}
	}
	// استثناءات: عناصر بتتولد من الكود نفسه أو أقسام مش في الصفحة.
	for id := range missing {
		switch id {
		case "chanpend", "logbox", "diagboxlog":
			continue
		}
		t.Fatalf("الكود بيستخدم #%s ومش موجود في الصفحة", id)
	}
}
