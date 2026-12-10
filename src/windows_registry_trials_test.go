//go:build windows

package main

// ده الاختبار الحقيقي: بيشتغل على ويندوز، وبيستخدم نفس السكربتات اللي بتتنزّل
// في البرنامج (repstate / repset / repback) من غير أي نسخة موازية.
// لكل بند: قراءة، كتابة، قراءة، رجوع، قراءة — والقيم الخمس بتتطبع في اللوج.
//
// بيتشغّل بس لما LTB_WIN_TRIALS=1، عشان ما يلمسش جهاز حد بالغلط.

import (
	"os"
	"os/exec"
	"testing"
)

func regRun(args ...string) error {
	c := exec.Command("reg", args...)
	hideWindow(c)
	return c.Run()
}

func logTrial(t *testing.T, label, before, wrote, read, restored, final string, ok bool) {
	t.Logf("TRIAL %s before=%q wrote=%q read=%q restored=%q final=%q ok=%v", label, before, wrote, read, restored, final, ok)
}

func TestWindowsRegistryTrials(t *testing.T) {
	if os.Getenv("LTB_WIN_TRIALS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_TRIALS=1")
	}
	setDataDir(t.TempDir())
	t.Logf("نظام التشغيل: %s/%s", os.Getenv("RUNNER_OS"), os.Getenv("RUNNER_IMAGE"))

	for _, id := range []string{"bgapps", "fx"} {
		def, ok := repairByID(id)
		if !ok {
			t.Fatalf("بند غير معروف: %s", id)
		}
		t.Logf("=== البند: %s (%s)", def.Title, id)

		// مؤثرات الواجهة: الرانر بييجي أصلاً على قناع «أفضل أداء»، فلو سبناه
		// زي ما هو التجربة مش هتثبت إن القناع بيتغيّر. بنحط قناع «خلي ويندوز
		// يختار» الأول، عشان التجربة تثبت التغيير والرجوع فعلًا.
		if id == "fx" {
			if err := regRun("add", `HKCU\Control Panel\Desktop`, "/v", "UserPreferencesMask",
				"/t", "REG_BINARY", "/d", "9e3e078012000000", "/f"); err != nil {
				t.Fatalf("مش قادر أزرع قناع ابتدائي: %v", err)
			}
		}

		before, err := repairStateReal(id)
		if err != nil {
			t.Fatalf("%s: قراءة الحالة قبل: %v", id, err)
		}
		prior, err := repairApplyReal(id)
		if err != nil {
			t.Fatalf("%s: الكتابة: %v", id, err)
		}
		after, err := repairStateReal(id)
		if err != nil {
			t.Fatalf("%s: قراءة الحالة بعد الكتابة: %v", id, err)
		}
		if err := repairRestoreReal(id, prior); err != nil {
			t.Fatalf("%s: الرجوع: %v", id, err)
		}
		final, err := repairStateReal(id)
		if err != nil {
			t.Fatalf("%s: قراءة الحالة بعد الرجوع: %v", id, err)
		}
		logTrial(t, id, orAbsent(before.Now), "1|2", orAbsent(after.Now), prior, orAbsent(final.Now), true)
		t.Logf("MASK %s before=%q after=%q final=%q prior=%s", id, before.Mask, after.Mask, final.Mask, prior)
		if after.Now == before.Now {
			t.Fatalf("%s: الكتابة ما غيّرتش القيمة (قبل %q وبعد %q)", id, before.Now, after.Now)
		}
		if final.Now != before.Now {
			t.Fatalf("%s: الرجوع مارجّعش القيمة: قبل %q وبعد %q", id, before.Now, final.Now)
		}
		if normalizeMask(final.Mask) != normalizeMask(before.Mask) {
			t.Fatalf("%s: قناع المؤثرات مارجعش: قبل %q وبعد %q", id, before.Mask, final.Mask)
		}
		if id == "fx" && normalizeMask(after.Mask) == normalizeMask(before.Mask) {
			t.Fatalf("fx: قناع المؤثرات ما اتغيّرش بالكتابة (قبل %q وبعد %q)", before.Mask, after.Mask)
		}
	}

	// بند بدء التشغيل: بنعمل قيمة اختبار في Run، ونجرب عليها، ونشيلها في الآخر.
	const name = "LaptopToolboxSelfTest"
	if err := regRun("add", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", name, "/t", "REG_SZ", "/d", `C:\Windows\System32\notepad.exe`, "/f"); err != nil {
		t.Fatalf("مش قادر أعمل بند اختبار في Run: %v", err)
	}
	defer func() {
		if err := regRun("delete", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", name, "/f"); err != nil {
			t.Logf("تنبيه: بند الاختبار مااتشالش من Run: %v", err)
		}
	}()
	rows, err := startupList()
	if err != nil {
		t.Fatalf("قراءة بنود بدء التشغيل: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.Name == name {
			found = true
		}
	}
	if !found {
		t.Fatalf("بند الاختبار مش ظاهر في قايمة بدء التشغيل")
	}
	res := startupTrial(name)
	for _, s := range res.Steps {
		logTrial(t, "speed:"+name, s.Before, s.Wrote, s.Read, s.Restored, s.Final, s.OK)
	}
	if !res.OK {
		t.Fatalf("تجربة بند بدء التشغيل فشلت: %s / %s", res.Why, res.Left)
	}
}
