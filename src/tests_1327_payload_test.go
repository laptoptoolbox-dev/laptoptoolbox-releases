package main

// 1.3.27: بند «اللي بيطلع من الجهاز». أي حمولة بتطلع على القناة مايطلعش فيها
// مسار ملف ولا اسم ملف. الاختبارات دي بتفشل لو رجع مسار في أي حمولة.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// noPathIn: الحمولة مفيهاش مسار ولا اسم ملف.
func noPathIn(t *testing.T, what string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("%s: تحويل الحمولة: %v", what, err)
	}
	s := string(b)
	// أسماء الفولدرات القياسية اللي جوه نصوص البرنامج الثابتة مش مسارات جهاز
	// (زي «Windows\Temp» في وصف البند). الممنوع هنا: مسار مؤهّل بحرف قرص،
	// أو مسار من جهاز المستخدم، أو امتداد ملف.
	for _, bad := range []string{`:\`, `.tmp`, `.exe`, `.docx`, `.pdf`, `.appx`, `AppData`, `$Recycle.Bin`} {
		if strings.Contains(s, bad) {
			t.Fatalf("%s فيها %q: %s", what, bad, s)
		}
	}
}

func TestDriveLetterIsTheOnlyPathInfo(t *testing.T) {
	cases := map[string]string{
		`C:\$Recycle.Bin\`: "C:",
		`d:\`:              "D:",
		`E:\Temp\x`:        "E:",
		``:                 "",
		`/tmp/x`:           "",
		`\\server\share`:   "",
		`1:\x`:             "",
	}
	for in, want := range cases {
		if got := driveLetter(in); got != want {
			t.Fatalf("driveLetter(%q) = %q، المفروض %q", in, got, want)
		}
	}
}

func TestRecycleDrivesLineHasNoPaths(t *testing.T) {
	line := recycleDrivesLine([]recycleDriveScanResult{
		{Root: `C:\$Recycle.Bin\`, Files: 12, Bytes: 1 << 20},
		{Root: `D:\$Recycle.Bin\`, Err: "مقدرتش أقرا"},
	})
	noPathIn(t, "سطر الأقراص", line)
	if !strings.Contains(line, "C:") || !strings.Contains(line, "12") {
		t.Fatalf("السطر لازم يقول حرف القرص والعدد: %q", line)
	}
}

func TestRecycleProbePayloadHasNoPaths(t *testing.T) {
	rep := recycleProbeReport{
		Match: true,
		Drives: []recycleProbeDrive{
			{Root: `C:\$Recycle.Bin\`, SIDs: []recycleProbeSID{
				{Folder: 1, Files: 5, Deletable: 3, Codes: map[string]int{"محتاج صلاحية مدير": 2}, Sample: "محتاج صلاحية مدير"},
			}},
		},
	}
	rep.Summary = recycleProbeSummary(rep)
	p := probePayload(rep)
	noPathIn(t, "حمولة فحص السلة", p)
	if p["sid_match"] != true {
		t.Fatal("الحمولة لازم تقول إن فولدر المستخدم موجود")
	}
	drives, _ := p["drives"].([]map[string]any)
	if len(drives) != 1 || drives[0]["drive"] != "C:" {
		t.Fatalf("الأقراص في الحمولة: %v", p["drives"])
	}
}

// حمولة قائمة التنظيف على القناة: مفيش مسار ولا اسم ملف في أي بند.
func TestCleanListPayloadHasNoPaths(t *testing.T) {
	p := cleanListPayload(time.Now())
	noPathIn(t, "حمولة قائمة التنظيف", p)
}

// 1.3.27: فتح عنوان في المتصفح: https ونطاق مسموح بس.
func TestSafeExternalURL(t *testing.T) {
	ok := []string{
		"https://www.microsoft.com/software-download/windows11",
		"https://microsoft.com/x",
		"https://aka.ms/x",
		"https://support.microsoft.com/help",
	}
	for _, u := range ok {
		if !safeExternalURL(u) {
			t.Fatalf("عنوان مايكروسوفت اترفض: %s", u)
		}
	}
	bad := []string{
		"http://www.microsoft.com/x",
		"file:///C:/Windows/System32/cmd.exe",
		"https://evil.example.com/microsoft.com",
		"https://microsoft.com.evil.example.com/x",
		"javascript:alert(1)",
		"C:\\Windows\\System32\\cmd.exe",
		"\\\\server\\share\\x.exe",
		"",
	}
	for _, u := range bad {
		if safeExternalURL(u) {
			t.Fatalf("عنوان ممنوع اتقبل: %s", u)
		}
	}
}
