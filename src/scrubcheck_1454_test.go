package main

// 1.4.54 (مراجعة QA): الحالات التلاتة اللي اتقاست بالحرف على scrubOut.

import (
	"strings"
	"testing"
)

func Test1454ScrubOutThreeMeasuredCases(t *testing.T) {
	cases := []struct{ in, mustGo string }{
		{`open C:\Program Files\Laptop Toolbox\data\x.log failed`, "Files"},
		{`open C:\Users\Ahmed Ali\Documents\x.log failed`, "Ali"},
		{`open \\NAS-01\Users\Ahmed\backup\x.log failed`, "NAS-01"},
	}
	for _, c := range cases {
		out := scrubOut(c.in)
		if strings.Contains(out, c.mustGo) {
			t.Fatalf("لسه بيسرّب %q: %q -> %q", c.mustGo, c.in, out)
		}
		if !strings.Contains(out, "«مسار»") {
			t.Fatalf("مفيش علامة مسار: %q", out)
		}
		if !strings.Contains(out, "failed") {
			t.Fatalf("النص المفيد اتشال: %q", out)
		}
	}
}
