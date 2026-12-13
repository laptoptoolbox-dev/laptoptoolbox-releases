package main

import (
	"os"
	"strings"
	"testing"
)

func TestRedactHidesIdentity(t *testing.T) {
	in := `C:\Users\someuser\AppData\Local\Temp\a.txt and /home/someuser/x و 192.168.1.7 و someuser@example.com`
	out := redact(in)
	for _, bad := range []string{"someuser", "someuser", "192.168.1.7", "someuser@example.com"} {
		if strings.Contains(out, bad) {
			t.Fatalf("لسه فيه %q في: %s", bad, out)
		}
	}
	if !strings.Contains(out, "<مستخدم>") {
		t.Fatalf("مفيش علامة مستخدم: %s", out)
	}
}

func TestRedactHidesHostname(t *testing.T) {
	h, err := os.Hostname()
	if err != nil || len(h) < 3 {
		t.Skip("مفيش اسم جهاز")
	}
	if out := redact("الجهاز " + h + " شغال"); strings.Contains(out, h) {
		t.Fatalf("اسم الجهاز ظاهر: %s", out)
	}
}

// كل فحص لازم يرجع نتيجته، ولو فشل لازم يقول السبب. ده الاختبار اللي بيمنع
// رجوع الباج اللي المستخدم شافه: «مش قادر أقرا معلومات النظام» من غير سبب.
func TestDiagEveryStepHasReasonOrValue(t *testing.T) {
	withDataDir(t)
	rep := runDiag()
	if len(rep.Steps) < 5 {
		t.Fatalf("عدد الفحوصات قليل: %d", len(rep.Steps))
	}
	for _, s := range rep.Steps {
		if s.Name == "" {
			t.Fatal("فحص من غير اسم")
		}
		if !s.OK && strings.TrimSpace(s.Why) == "" {
			t.Fatalf("فحص %q فشل من غير سبب", s.Name)
		}
		if s.OK && strings.TrimSpace(s.Value) == "" {
			t.Fatalf("فحص %q نجح من غير قيمة", s.Name)
		}
		if s.Ms < 0 {
			t.Fatalf("وقت سالب في %q", s.Name)
		}
	}
	if !strings.HasPrefix(rep.Summary, "نجح ") {
		t.Fatalf("ملخص غريب: %s", rep.Summary)
	}
	if rep.Path == "" {
		t.Fatal("مفيش ملف تقرير اتكتب")
	}
	b, err := os.ReadFile(rep.Path)
	if err != nil {
		t.Fatalf("التقرير مش موجود: %v", err)
	}
	txt := string(b)
	if !strings.Contains(txt, "— الفحوصات —") || !strings.Contains(txt, "— الخلاصة —") {
		t.Fatalf("التقرير مش منظم: %s", txt[:200])
	}
	if h, _ := os.Hostname(); len(h) > 2 && strings.Contains(txt, h) {
		t.Fatal("اسم الجهاز في التقرير")
	}
	last := loadDiagLast()
	if last["summary"] != rep.Summary {
		t.Fatalf("آخر تشخيص مش محفوظ: %v", last)
	}
}
