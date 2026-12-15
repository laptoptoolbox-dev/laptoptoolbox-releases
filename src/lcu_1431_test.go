package main

// 1.4.31: اختبارات تثبيت تحديث ويندوز بعد فشل كود 87.
// الفرضية: dism رفض شكل الأمر نفسه لأن المسار كان بيتلزق بتنسيق يدوي جوه PowerShell.
// الاختبارات دي بتقفل الباب على الرجوع للتنسيق القديم، وبتثبت إن الفحص بيسبق التثبيت.

import (
	"os"
	"strings"
	"testing"
)

// runFake: رامي dism مزيّف بيسجّل كل نداء ويرجّع ردود متتالية.
type fakeDism struct {
	calls  [][]string
	codes  []int
	outs   []string
	nextIn int
}

func (f *fakeDism) run(args ...string) (int, string) {
	f.calls = append(f.calls, args)
	i := f.nextIn
	f.nextIn++
	if i >= len(f.codes) {
		return 0, ""
	}
	out := ""
	if i < len(f.outs) {
		out = f.outs[i]
	}
	return f.codes[i], out
}

// ١) الفحص بيسبق التثبيت: فشل الفحص = مفيش تثبيت خالص.
func TestLCUInstallProbesBeforeInstalling(t *testing.T) {
	f := &fakeDism{codes: []int{87, 0}, outs: []string{"Error: 87", "should not run"}}
	installed, reboot, why, out, pcode, icode := lcuInstallFlow("C:\\ProgramData\\LaptopToolbox\\updates\\x.msu", f.run)
	if installed || reboot {
		t.Fatal("اتثبّت والفحص فشل")
	}
	if pcode != 87 || icode != -1 {
		t.Fatalf("أكواد غلط: probe=%d install=%d", pcode, icode)
	}
	if len(f.calls) != 1 {
		t.Fatalf("لازم نداء واحد بس (الفحص)، حصل %d", len(f.calls))
	}
	if !strings.Contains(why, "قبل أي تثبيت") {
		t.Fatalf("السبب مش بيقول إننا وقفنا قبل التثبيت: %q", why)
	}
	if !strings.Contains(out, "Error: 87") {
		t.Fatalf("نص dism مش محفوظ: %q", out)
	}
}

// ٢) البارامترات منفصلة، مفيش تنصيص يدوي، والمسار من غير مسافات.
func TestLCUInstallArgsAreSeparateAndUnquoted(t *testing.T) {
	pkg := msuSafePath("C:\\ProgramData", "windows10.0-kb5143583-x64.msu")
	args := dismInstallArgs(pkg)
	if len(args) != 5 {
		t.Fatalf("عدد البارامترات %d، لازم 5", len(args))
	}
	for _, a := range args {
		if strings.Contains(a, `"`) {
			t.Fatalf("فيه تنصيص يدوي في بارامتر: %q", a)
		}
		if strings.Contains(a, " ") {
			t.Fatalf("فيه مسافة في بارامتر: %q", a)
		}
	}
	if !strings.HasPrefix(args[2], "/packagepath:") {
		t.Fatalf("بارامتر المسار غلط: %q", args[2])
	}
	if args[3] != "/quiet" || args[4] != "/norestart" {
		t.Fatalf("بارامترات التثبيت غلط: %v", args[3:])
	}
}

// ٣) مسار التثبيت الآمن: ProgramData، ومن غير مسافات.
func TestMSUSafePathHasNoSpaces(t *testing.T) {
	p := msuSafePath("C:\\ProgramData", "kb.msu")
	if strings.Contains(p, " ") {
		t.Fatalf("المسار فيه مسافة: %q", p)
	}
	if !strings.Contains(p, "LaptopToolbox") || !strings.Contains(p, "updates") {
		t.Fatalf("المسار مش تحت مجلد التثبيت: %q", p)
	}
	if strings.Contains(p, "Temp") {
		t.Fatalf("المسار لسه في Temp: %q", p)
	}
}

// ٤) فشل التثبيت بيحفظ نص dism كامل عشان يتشخّص.
func TestLCUInstallFailureKeepsDismText(t *testing.T) {
	f := &fakeDism{codes: []int{0, 87}, outs: []string{"probe ok", "Error: 87 the parameter is incorrect"}}
	installed, _, why, out, pcode, icode := lcuInstallFlow("C:\\ProgramData\\LaptopToolbox\\updates\\x.msu", f.run)
	if installed {
		t.Fatal("اتثبّت والكود 87")
	}
	if pcode != 0 || icode != 87 {
		t.Fatalf("أكواد غلط: probe=%d install=%d", pcode, icode)
	}
	if !strings.Contains(why, "87") {
		t.Fatalf("السبب مش فيه الكود: %q", why)
	}
	if !strings.Contains(out, "the parameter is incorrect") {
		t.Fatalf("نص dism مش محفوظ: %q", out)
	}
	if !strings.Contains(out, "probe ok") {
		t.Fatalf("نص الفحص مش محفوظ: %q", out)
	}
}

// ٥) 3010 = اتمم ومحتاج إعادة تشغيل، مش فشل.
func TestLCUInstallRebootCodeIsSuccess(t *testing.T) {
	f := &fakeDism{codes: []int{0, 3010}}
	installed, reboot, why, _, _, icode := lcuInstallFlow("C:\\ProgramData\\LaptopToolbox\\updates\\x.msu", f.run)
	if !installed || !reboot {
		t.Fatalf("3010 لازم يبقى نجاح مع ريستارت: installed=%v reboot=%v", installed, reboot)
	}
	if why != "" {
		t.Fatalf("3010 مش فشل: %q", why)
	}
	if icode != 3010 {
		t.Fatalf("كود التثبيت غلط: %d", icode)
	}
}

// ٦) حارس المصدر: ممنوع الرجوع لـPowerShell أو للتنصيص اليدوي في التثبيت.
func TestLCUInstallSourceHasNoManualQuoting(t *testing.T) {
	b, err := os.ReadFile("lcu_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if strings.Contains(src, "Start-Process") {
		t.Fatal("التثبيت رجع لـPowerShell Start-Process")
	}
	if strings.Contains(src, `+ '"' +`) || strings.Contains(src, `'"'`) {
		t.Fatal("فيه تنصيص يدوي حوالين المسار")
	}
	if !strings.Contains(src, "lcuInstallFlow(safe, runDism)") {
		t.Fatal("installMSU مش بينادي lcuInstallFlow بالمسار الآمن")
	}
	if !strings.Contains(src, "msuSafeCopy") {
		t.Fatal("installMSU مش بينقل الملف لمسار آمن")
	}
}
