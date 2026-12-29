package main

// 1.4.92: تشخيص كود 50 — قراءة فقط، وأي رقم غير مقروء يُقال عنه غير مقروء.

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestSSUDiagReportsUnreadWhenNothingMeasured(t *testing.T) {
	old := dataDirPath()
	setDataDir(t.TempDir())
	defer setDataDir(old)
	r := buildSSUDiag()
	if r.At == "" {
		t.Fatal("التشخيص من غير وقت")
	}
	if r.Measured {
		t.Skip("النظام ده بيقرا SSU فعلًا — الاختبار مخصص للحالة غير المقروءة")
	}
	if !strings.Contains(r.Verdict, "غير مقروء") {
		t.Fatalf("لازم يقول إن النسخة غير مقروءة: %q", r.Verdict)
	}
	if strings.Contains(ssuDiagText(r), "نسخة الـSSU: 0") {
		t.Fatal("طبعت صفرًا بدل «غير مقروء»")
	}
}

func TestSSUDiagStartupSavesAndLogs(t *testing.T) {
	old := dataDirPath()
	setDataDir(t.TempDir())
	defer setDataDir(old)
	ssuDiagStartup()
	if _, err := os.Stat(ssuDiagPath()); err != nil {
		t.Fatalf("التشخيص مااتحفظش: %v", err)
	}
	got := ssuDiagStored()
	if got.At == "" {
		t.Fatal("النتيجة المحفوظة فاضية")
	}
}

func TestSSUDiagChannelCommand(t *testing.T) {
	old := dataDirPath()
	setDataDir(t.TempDir())
	defer setDataDir(old)
	mux := http.NewServeMux()
	_ = mux
	// الأمر نفسه: قراءة بس، ومصنّف في قايمة القراءة.
	if !readOnly["ssu-diag"] {
		t.Fatal("ssu-diag لازم يكون أمر قراءة")
	}
	if approvalCmds["ssu-diag"] {
		t.Fatal("ssu-diag مش أمر موافقة")
	}
}

func TestSSUDiagTextNeverInventsNumbers(t *testing.T) {
	r := ssuDiagReport{At: "x", Required: "19044.6088", RequirementKnown: true,
		PendingMeasured: true, Verdict: "نسخة Servicing Stack غير مقروءة على هذا النظام، فلا حكم."}
	txt := ssuDiagText(r)
	if !strings.Contains(txt, "غير مقروء") || strings.Contains(txt, "الـSSU: \u00a0") {
		t.Fatalf("النص لازم يقول غير مقروء: %q", txt)
	}
	if !strings.Contains(txt, "SSU معلّق: لا") {
		t.Fatalf("لازم يقول إن مفيش SSU معلّق: %q", txt)
	}
}
