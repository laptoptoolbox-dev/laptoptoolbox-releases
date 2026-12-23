//go:build windows

package main

// 1.4.71: قراءة الـSSU على ويندوز حقيقي — الفحص لازم يشتغل فعلًا على الجهاز،
// مش يعدّي وهو مش قادر يقرا.

import (
	"os"
	"testing"
)

func TestWindowsInstallReadersSSURead(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	v, ok := ssuCurrent()
	if !ok {
		t.Fatal("مش قادر أقرا نسخة الـServicing Stack من الريجستري على ويندوز")
	}
	b, rev, parsed := parseSSU(v)
	if !parsed || b == 0 || rev == 0 {
		t.Fatalf("نسخة الـSSU مش مفهومة: %q", v)
	}
	gateOK, why, got := ssuGate()
	if got != v {
		t.Fatalf("البوابة قرأت %q والقراءة المباشرة %q", got, v)
	}
	if !gateOK {
		t.Fatalf("البوابة وقفت التثبيت على جهاز حديث: %s", why)
	}
	t.Logf("REAL-WINDOWS ssu ok version=%s build=%d revision=%d gate=pass", v, b, rev)
}
