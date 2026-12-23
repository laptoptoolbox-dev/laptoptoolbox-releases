package main

// 1.4.71: فحص الـSSU قبل تثبيت الحزمة، ورسالة مفهومة بدل كود dism الخام.

import (
	"net/http"
	"strings"
	"testing"
)

func TestSSUVerdictOldStackStops(t *testing.T) {
	ok, why := ssuVerdict("10.0.19041.3570")
	if ok {
		t.Fatal("SSU أقدم من المطلوب لازم يوقف التثبيت")
	}
	if !strings.Contains(why, "جهازك محتاج تحديث Windows أول") {
		t.Fatalf("السبب لازم يقول للمستخدم إنه محتاج تحديث Windows: %q", why)
	}
	if !strings.Contains(why, "3570") || !strings.Contains(why, "3636") {
		t.Fatalf("السبب لازم يحمل الرقمين المقاسين: %q", why)
	}
	if !strings.Contains(why, "Windows Update") {
		t.Fatalf("السبب لازم يقول الخطوة التالية: %q", why)
	}
}

func TestSSUVerdictNewEnoughContinues(t *testing.T) {
	for _, v := range []string{"10.0.19041.3636", "10.0.19045.4000", "10.0.19045.3636"} {
		if ok, why := ssuVerdict(v); !ok {
			t.Fatalf("%s المفروض يكمل، رجع: %s", v, why)
		}
	}
	// ويندوز 11 مش في جدول الشروط عن قصد (مفيش رقم متحقق منه) — فمابيمنعش.
	if ok, why := ssuVerdict("10.0.22621.2500"); !ok {
		t.Fatalf("ويندوز 11 المفروض مايتوقفش بحاجة مش متحقق منها: %s", why)
	}
}

func TestSSUVerdictUnknownNeverBlocks(t *testing.T) {
	// build مش في الجدول، أو نص مش مفهوم: منمنعش التثبيت بحاجة مش مقاسة.
	for _, v := range []string{"10.0.99999.1", "", "مش رقم", "10.0.19041"} {
		if ok, why := ssuVerdict(v); !ok {
			t.Fatalf("%q المفروض مايمنعش التثبيت، رجع: %s", v, why)
		}
	}
}

func TestDismCode50ExplainsSSU(t *testing.T) {
	msg := dismCodeArabic(50)
	if !strings.Contains(msg, "50") {
		t.Fatalf("الرسالة لازم تحمل الكود: %q", msg)
	}
	if !strings.Contains(msg, "SSU") || !strings.Contains(msg, "Windows Update") {
		t.Fatalf("كود 50 لازم يتشرح والخطوة التالية تتقال: %q", msg)
	}
	if msg == "كود 50" {
		t.Fatal("لسه الرسالة الخام — مفيش شرح")
	}
}

func TestSSURoutesRegistered(t *testing.T) {
	mux := http.NewServeMux()
	registerSSU(mux)
	if code, _ := guardedGet(t, mux, "/api/ssu"); code != 200 {
		t.Fatalf("/api/ssu لازم يرد 200، رد %d", code)
	}
}

// 1.4.71: اسم حزمة dism شكله مختلف عن الريجستري، والقراءة الغلط بتخلي الفحص
// يعدّي وهو مش فاهم حاجة.
func TestParseSSUBothFormats(t *testing.T) {
	cases := []struct {
		in       string
		build    int
		revision int
	}{
		{"10.0.19041.3636", 19041, 3636},
		{"10.0.19045.4000", 19045, 4000},
		{"26100.34029.1.15", 26100, 34029},
		{"19041.3570.1.12", 19041, 3570},
	}
	for _, c := range cases {
		b, r, ok := parseSSU(c.in)
		if !ok || b != c.build || r != c.revision {
			t.Fatalf("%q → (%d,%d,%v)، المفروض (%d,%d,true)", c.in, b, r, ok, c.build, c.revision)
		}
	}
	if _, _, ok := parseSSU("مش رقم"); ok {
		t.Fatal("نص مش رقم مايتقريش")
	}
	if ok, _ := ssuVerdict("19041.3570.1.12"); ok {
		t.Fatal("SSU قديم بصيغة dism لازم يوقف التثبيت")
	}
}
