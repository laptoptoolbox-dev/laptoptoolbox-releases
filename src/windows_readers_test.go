//go:build windows

package main

// إثبات القراءات الجديدة على ويندوز حقيقي: نفس السكربتات اللي البرنامج
// بينفّذها، من غير نسخة موازية. بيتشغّل بس مع LTB_WIN_READERS=1.
//
// الهدف مش «الاختبار عدّى»: الهدف إن اللوج يورّي قيم حقيقية من الجهاز.

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func runReader(t *testing.T, name, script string) map[string]any {
	t.Helper()
	ps2[name] = script
	out, ok := runPS2(name, "", 60*time.Second)
	t.Logf("READER %s raw=%q ok=%v", name, strings.TrimSpace(out), ok)
	if !ok {
		t.Fatalf("%s: السكربت فشل", name)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &m); err != nil {
		t.Fatalf("%s: مفيش JSON: %v", name, err)
	}
	return m
}

func TestWindowsInstallReaders(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	setDataDir(t.TempDir())
	t.Logf("نظام التشغيل: %s/%s", os.Getenv("RUNNER_OS"), os.Getenv("RUNNER_IMAGE"))

	// ١) النظام: بناء واسم نسخة ورام وقرص C.
	os1 := runReader(t, "readerOS", psInstallOS)
	for _, k := range []string{"Caption", "Build", "DisplayVersion", "RAM", "Free", "Total"} {
		if v, ok := os1[k]; !ok || v == nil || v == "" {
			t.Fatalf("النظام: %s فاضي (%v)", k, os1[k])
		}
	}
	if !strings.Contains(strings.ToLower(strOf(os1, "Caption")), "windows") {
		t.Fatalf("اسم النظام مش ويندوز: %q", strOf(os1, "Caption"))
	}
	if numOf(os1, "Build") <= 0 || numOf(os1, "RAM") <= 0 || numOf(os1, "Total") <= 0 || numOf(os1, "Free") <= 0 {
		t.Fatalf("النظام: أرقام غلط: %v", os1)
	}

	// ٢) الإقلاع وSecure Boot وTPM.
	fw := runReader(t, "readerFW", psInstallFW)
	t.Logf("FIRMWARE %v", fw)

	// ٣) البرامج: لازم يلاقي برامج على أي ويندوز.
	apps := runReader(t, "readerApps", psInstallApps)
	if numOf(apps, "Apps") <= 0 {
		t.Fatalf("البرامج: صفر برنامج على ويندوز حقيقي: %v", apps)
	}
	if numOf(apps, "Sized") < 0 || numOf(apps, "Sized") > numOf(apps, "Apps") {
		t.Fatalf("البرامج: عدد اللي بحجم أكبر من الإجمالي: %v", apps)
	}

	// ٤) تشفير القرص ومفتاح التفعيل: ممكن يرجعوا فاضي (صلاحيات)، المهم إنهم
	// بيرجعوا JSON من غير ما يفشلوا، والقيمة اللي بترجع بتتحول صح.
	crypt := runReader(t, "readerCrypt", psDiskCrypt)
	key := runReader(t, "readerKey", psOEMKey)
	t.Logf("CRYPT status=%q OEMkeyLen=%d", strOf(crypt, "Status"), len(strOf(key, "Key")))

	// ٥) التحويل النهائي من المسار الحقيقي: probeInstall نفسها (بتدمج كل
	// الأجزاء في خريطة واحدة) — مش نسخة يدوية، عشان نثبت إن الدمج مش بيضيّع
	// مفاتيح زي عدد البرامج.
	merged, mergeErr := probeInstall(nil)
	t.Logf("MERGED err=%q keys=%d", mergeErr, len(merged))
	for _, k := range []string{"Caption", "Build", "DisplayVersion", "RAM", "Free", "Total", "Apps", "Sized", "Firmware", "SecureBoot", "Tpm"} {
		t.Logf("MERGED key %s = %v", k, merged[k])
	}
	if numOf(merged, "Apps") <= 0 {
		t.Fatalf("الدمج ضيّع عدد البرامج: %v", merged["Apps"])
	}
	src := adviceSources{Probe: merged, BitLocker: "unknown", OEMKey: "unknown"}
	m := measurementsFrom(src)
	t.Logf("MEASURED build=%d name=%q ram=%d total=%d free=%d apps=%d sized=%d iswin11=%v",
		m.Build, m.BuildName, m.RAMBytes, m.TotalC, m.FreeC, m.Programs, m.ProgramsSized, m.IsWin11)
	if m.Build <= 0 || m.BuildName == "" || m.RAMBytes <= 0 || m.TotalC <= 0 {
		t.Fatalf("التحويل ضيّع قيم مقروءة: %+v", m)
	}
	if m.Programs <= 0 {
		t.Fatalf("التحويل ضيّع عدد البرامج: %+v", m)
	}
	a := buildAdvice(m)
	for _, l := range a.Lines {
		t.Logf("LINE %s", l)
	}
	if len(a.Lines) != 5 {
		t.Fatalf("عدد السطور %d مش ٥", len(a.Lines))
	}
	if strings.Contains(a.Lines[1], "مش مقروء") {
		t.Fatalf("سطر القرص قال مش مقروء وجهاز حقيقي: %q", a.Lines[1])
	}

	// 1.4.58: إثبات المنضّف على ويندوز حقيقي — شجرة بأحجام معروفة، بايتات
	// مقيسة (مش صفر)، وتنظيف متزامن بيترفض. بيتنده هنا لأن الوركفلاو الحالية
	// بتشغّل التست ده على windows-latest.
	t.Run("cleaner", func(t *testing.T) { runCleanerRealWindows(t) })
	// 1.4.59: والاتجاه التاني — تحديث ويندوز مايدخلش والتنظيف شغال.
	t.Run("download-waits-for-clean", Test1458DownloadWaitsForClean)
}
