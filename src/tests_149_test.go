package main

// اختبارات 1.4.9: الشاشة الأولى (الأرقام فوق) وإغلاق البرنامج.
// الدرس اللي جاب الإصدار ده: الصفحة فيها CSP style-src 'self'، فأي تنسيق
// inline بيتشال في المتصفح والكارت بيطلع من غير مكان — يعني بايظ على ويندوز
// كمان مش على اللينكس بس. الاختبارات دي بتمنع رجوع الغلطة.

import (
	"os"
	"strings"
	"testing"
)

// ١) كارت الإغلاق كله كلاسات، مفيش أي تنسيق inline في extra.js.
func TestCloseCardHasNoInlineStyle(t *testing.T) {
	b, err := os.ReadFile("ui/extra.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, `setAttribute('style'`) {
		t.Fatal("extra.js فيه setAttribute('style') — CSP بيشيله، والكارت بيطلع بايظ")
	}
	if strings.Contains(s, `style="`) {
		t.Fatal("extra.js فيه style=\"...\" — CSP بيشيله")
	}
	for _, want := range []string{"closeov", "closecard", "closedone"} {
		if !strings.Contains(s, want) {
			t.Fatalf("extra.js مش بيستخدم الكلاس %q", want)
		}
	}
}

// ٢) الكلاسات اللي الكارت بيستخدمها موجودة فعلًا في ملف الستايل.
func TestCloseCardClassesAreStyled(t *testing.T) {
	b, err := os.ReadFile("ui/style.css")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, sel := range []string{".closeov", ".closecard", ".closedone"} {
		if !strings.Contains(s, sel) {
			t.Fatalf("الكلاس %s مش موجود في style.css — الكارت هيطلع من غير تنسيق", sel)
		}
	}
	// position: fixed لازم تكون جوه قاعدة .closeov نفسها، مش في أي كلاس تاني.
	i := strings.Index(s, ".closeov")
	if i < 0 {
		t.Fatal("قاعدة .closeov مش موجودة")
	}
	j := strings.Index(s[i:], "}")
	if j < 0 {
		t.Fatal("قاعدة .closeov مش مقفولة")
	}
	rule := s[i : i+j]
	for _, want := range []string{"position: fixed", "z-index"} {
		if !strings.Contains(rule, want) {
			t.Fatalf(".closeov من غير %q — الكارت مش هيطلع فوق الصفحة", want)
		}
	}
}

// ٣) الأرقام أول حاجة في الشاشة الأولى، وزرار «شخّص» بعدها.
func TestNumbersComeFirstOnHealthTab(t *testing.T) {
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, `<section id="health"`)
	if i < 0 {
		t.Fatal("قسم health مش موجود")
	}
	rest := s[i:]
	nums := strings.Index(rest, `id="homenums"`)
	btn := strings.Index(rest, `id="bhomecheck"`)
	if nums < 0 || btn < 0 {
		t.Fatal("أرقام الشاشة الأولى أو زرار «شخّص» مش موجودين")
	}
	if nums > btn {
		t.Fatal("زرار «شخّص» قبل الأرقام — الأرقام لازم تبقى أول حاجة")
	}
}
