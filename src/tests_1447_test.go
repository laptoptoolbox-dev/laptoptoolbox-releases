package main

// 1.4.47: نص الموافقة على تفعيل حماية النظام لازم يوصف اللي بيتنفّذ فعلًا:
// Enable-ComputerRestore + vssadmin resize shadowstorage /maxsize=5%.
// النص القديم كان بيقول «إعداد واحد» و«مابيغيّرش أي حاجة تانية» وده مش صح.

import (
	"strings"
	"testing"
)

// ١) النص التفصيلي بيذكر الخطوتين والنسبة، ومابيدّعيش إنه إعداد واحد.
func Test1447EnableContentDescribesBothSteps(t *testing.T) {
	s := pendingContent(&command{Cmd: "restore-enable"})
	for _, want := range []string{"Enable-ComputerRestore", "vssadmin resize shadowstorage", "/maxsize=" + restoreMaxSizeEnv() + "%"} {
		if !strings.Contains(s, want) {
			t.Fatalf("النص التفصيلي ناقص %q:\n%s", want, s)
		}
	}
	for _, bad := range []string{"إعداد واحد", "مابيغيّرش أي حاجة تانية"} {
		if strings.Contains(s, bad) {
			t.Fatalf("النص لسه فيه ادعاء مش صح %q:\n%s", bad, s)
		}
	}
}

// ٢) نص المعاينة على الكارت بيذكر الخطوتين كمان.
func Test1447EnablePreviewMentionsVssadmin(t *testing.T) {
	s := pendingPreview(&command{Cmd: "restore-enable"})
	if !strings.Contains(s, "vssadmin") {
		t.Fatalf("المعاينة مش بتذكر vssadmin:\n%s", s)
	}
	if !strings.Contains(s, "Enable-ComputerRestore") {
		t.Fatalf("المعاينة مش بتذكر Enable-ComputerRestore:\n%s", s)
	}
	if strings.Contains(s, "مابيغيّرش أي حاجة تانية") {
		t.Fatalf("المعاينة لسه فيها ادعاء مش صح:\n%s", s)
	}
}

// ٣) وصف الأمر في قايمة الأوامر متوافق مع اللي بيتنفّذ.
func Test1447EnableAllowedDescMatchesAction(t *testing.T) {
	s := allowedCmds["restore-enable"]
	if !strings.Contains(s, "vssadmin") {
		t.Fatalf("وصف الأمر مش بيذكر vssadmin:\n%s", s)
	}
	if !strings.Contains(s, "Enable-ComputerRestore") {
		t.Fatalf("وصف الأمر مش بيذكر Enable-ComputerRestore:\n%s", s)
	}
}

// ٤) النسبة في النصوص جاية من نفس الثابت اللي بيتنفّذ — مفيش رقم مكتوب بإيد.
func Test1447EnableTextsUseSamePctAsScript(t *testing.T) {
	code := enableScript
	want := "/maxsize=$pct%"
	if !strings.Contains(code, want) {
		t.Fatalf("السكربت مش بيستخدم pct: %s", code)
	}
	for name, s := range map[string]string{
		"content": pendingContent(&command{Cmd: "restore-enable"}),
		"preview": pendingPreview(&command{Cmd: "restore-enable"}),
		"desc":    allowedCmds["restore-enable"],
	} {
		if !strings.Contains(s, restoreMaxSizeEnv()+"%") {
			t.Fatalf("%s مش بيذكر نسبة %s%%", name, restoreMaxSizeEnv())
		}
	}
}
