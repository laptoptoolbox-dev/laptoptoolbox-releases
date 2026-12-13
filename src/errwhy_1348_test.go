package main

// 1.3.48: errWhy مايخفيش السبب. تصنيف عربي + آخر جزء قصير من السبب الأصلي جنبه،
// والخام الكامل في السجل. الرسالة العربية بتفضل زي ما هي.

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestErrWhyUnknownKeepsShortReason(t *testing.T) {
	got := errWhy(errors.New("unexpected token < in JSON at position 3"))
	if !strings.Contains(got, "حصل خطأ داخلي") {
		t.Fatalf("التصنيف العربي مش موجود: %q", got)
	}
	if !strings.Contains(got, "السبب:") {
		t.Fatalf("مفيش سبب جنب الرسالة: %q", got)
	}
	if !strings.Contains(got, "unexpected token") {
		t.Fatalf("السبب الأصلي مش ظاهر: %q", got)
	}
}

func TestErrWhyTailIsShortAndFromTheEnd(t *testing.T) {
	long := strings.Repeat("x", 400) + "TAIL-END"
	got := errWhy(errors.New(long))
	if !strings.Contains(got, "TAIL-END") {
		t.Fatalf("آخر السبب مش ظاهر: %q", got)
	}
	if n := utf8.RuneCountInString(got); n > 140 {
		t.Fatalf("الرسالة طويلة (%d حرف): %q", n, got)
	}
}

func TestErrWhyKeepsHexCodeWithReason(t *testing.T) {
	got := errWhy(errors.New("open C:\\x: The parameter is incorrect. (0x80070057)"))
	if !strings.Contains(got, "0x80070057") {
		t.Fatalf("كود ويندوز ضاع: %q", got)
	}
	if !strings.Contains(got, "السبب:") {
		t.Fatalf("مفيش سبب جنب الكود: %q", got)
	}
}

func TestErrWhyArabicMessageUnchanged(t *testing.T) {
	const msg = "مفيش قرص تاني"
	if got := errWhy(errors.New(msg)); got != msg {
		t.Fatalf("رسالتنا العربية اتغيّرت: %q", got)
	}
}

func TestErrWhyTailHasNoControlChars(t *testing.T) {
	got := errWhy(errors.New("line one\nline two\ttab\x00end"))
	if strings.ContainsAny(got, "\n\r\t\x00") {
		t.Fatalf("في حروف تحكم في الرسالة: %q", got)
	}
}

func TestErrWhyKnownCasesStayShort(t *testing.T) {
	got := errWhy(errors.New("open C:\\x: Access is denied."))
	if got != "النظام رفض الصلاحية" {
		t.Fatalf("الحالة المعروفة اتغيّرت: %q", got)
	}
}
