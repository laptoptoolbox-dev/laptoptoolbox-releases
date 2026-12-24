package main

// 1.4.72: الرقم اللي البوابة بتحكم بيه = رقم الحزمة اللي بتتثبّت فعلًا.
// KB5143583 محتاجة SSU ‏19044.6088 أو أحدث (نص صفحة الحزمة نفسها).

import (
	"net/http"
	"strings"
	"testing"
)

func TestSSURequirementIsThePackageNumber(t *testing.T) {
	req, ok := lcuSSURequirement[lcuDefaultKB]
	if !ok {
		t.Fatalf("مفيش رقم SSU مسجّل للحزمة اللي البرنامج بينزّلها (KB%s)", lcuDefaultKB)
	}
	if req != "19044.6088" {
		t.Fatalf("رقم SSU للحزمة KB%s لازم 19044.6088، مسجّل %q", lcuDefaultKB, req)
	}
}

func TestSSUVerdictOldStackStops(t *testing.T) {
	ok, why := ssuVerdictForKB(lcuDefaultKB, "10.0.19044.6000")
	if ok {
		t.Fatal("SSU ‏19044.6000 أقدم من 19044.6088 — لازم يوقف التثبيت")
	}
	for _, want := range []string{"جهازك محتاج تحديث Windows أول", "19044.6088", "6000", "Windows Update", lcuDefaultKB} {
		if !strings.Contains(why, want) {
			t.Fatalf("السبب لازم يحتوي %q: %q", want, why)
		}
	}
}

func TestSSUVerdictAtRequirementContinues(t *testing.T) {
	for _, v := range []string{"10.0.19044.6088", "10.0.19045.6088", "10.0.19045.7000"} {
		if ok, why := ssuVerdictForKB(lcuDefaultKB, v); !ok {
			t.Fatalf("%s المفروض يكمل، رجع: %s", v, why)
		}
	}
}

func TestSSUVerdictUnknownNeverBlocks(t *testing.T) {
	// حزمة مش في الجدول، أو نص مش مفهوم: مفيش رقم متحقق منه = مفيش منع.
	if ok, why := ssuVerdictForKB("9999999", "10.0.19044.1"); !ok {
		t.Fatalf("حزمة مش في الجدول المفروض مايتوقفش عليها: %s", why)
	}
	for _, v := range []string{"", "مش رقم", "10.0.19041"} {
		if ok, why := ssuVerdictForKB(lcuDefaultKB, v); !ok {
			t.Fatalf("%q المفروض مايمنعش التثبيت، رجع: %s", v, why)
		}
	}
}

func TestDismCode50ExplainsSSU(t *testing.T) {
	msg := dismCodeArabic(50)
	if !strings.Contains(msg, "50") || !strings.Contains(msg, "SSU") || !strings.Contains(msg, "Windows Update") {
		t.Fatalf("كود 50 لازم يتشرح والخطوة التالية تتقال: %q", msg)
	}
	if msg == "كود 50" {
		t.Fatal("لسه الرسالة الخام — مفيش شرح")
	}
}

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
}

func TestSSURoutesRegistered(t *testing.T) {
	mux := http.NewServeMux()
	registerSSU(mux)
	code, body := guardedGet(t, mux, "/api/ssu")
	if code != 200 {
		t.Fatalf("/api/ssu لازم يرد 200، رد %d", code)
	}
	if !strings.Contains(string(body), "needsWindowsUpdate") {
		t.Fatalf("الرد لازم يقول هل محتاج تحديث: %s", string(body))
	}
	if !strings.Contains(string(body), lcuDefaultKB) {
		t.Fatalf("الرد لازم يذكر الحزمة اللي بُنِيَ عليها الحكم: %s", string(body))
	}
}
