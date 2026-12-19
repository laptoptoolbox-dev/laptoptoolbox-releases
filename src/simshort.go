//go:build simshort

package main

// 1.4.51: بناء سيناريو الاختبار الحقيقي (مش بينزل للمستخدم).
//
// بيحاكي الاستخدام الحقيقي على ويندوز من غير ويندوز:
//   --sim=gate     يطبع حالة شرط نقطة الاستعادة ويسكت
//   --sim=repair   يشغّل مسار الإصلاح كامل (نقطة استعادة وهمية + sfc + restorehealth)
//   --sim=boot=N   يزوّر وقت تشغيل النظام كأن الجهاز اتشغّل من N ثانية (محاكاة ريستارت)
//   --sim-adopt    (1.4.52) يزوّر نقطة استعادة موجودة على الجهاز — مسار «النقطة الموجودة»
//   --sim-noexist  (1.4.52) يزوّر إن مفيش أي نقطة على الجهاز — مسار «نقطة جديدة»
//
// الفايدة: إثبات إن النقطة بتفضل صالحة بعد قفل البرنامج وفتحه، وإن إعادة تشغيل
// الويندوز بتبطّلها — بدليل من عمليتين منفصلتين على نفس الملفات.

import (
	"flag"
	"fmt"
	"os"
	"time"
)

func init() {
	useSimHooks(fakeRestore, fakeDism, simMain)
}

// fakeRestore: نقطة استعادة وهمية بنفس الشكل اللي البرنامج بيتعامل بيه.
func fakeRestore(desc string, started time.Time) (restoreResult, error) {
	time.Sleep(300 * time.Millisecond)
	return restoreResult{Seq: 7, Created: time.Now().Format("2006-01-02 15:04")}, nil
}

// fakeDism: ناتج sfc/dism وهمي — بنفس الترميز الغريب اللي شفناه (UTF-16) عشان
// نتأكد إن فك الترميز شغال كمان.
func fakeDism(step string) (int, string, string) {
	if step == dismStepSFC {
		txt := "Windows Resource Protection did not find any integrity violations."
		u := make([]byte, 0, len(txt)*2)
		for _, r := range txt {
			u = append(u, byte(r), 0)
		}
		return 0, string(u), ""
	}
	return 0, "The restore operation completed successfully.", ""
}

func simMain() bool {
	sim := flag.String("sim", "", "gate|repair")
	boot := flag.Int64("sim-boot", 0, "زوّر وقت التشغيل: الجهاز شغال من N ثانية")
	adopt := flag.Bool("sim-adopt", false, "زوّر نقطة استعادة موجودة على الجهاز")
	noexist := flag.Bool("sim-noexist", false, "زوّر إن مفيش أي نقطة على الجهاز")
	flag.Parse()
	if *sim == "" {
		return false
	}
	// مجلد بيانات مؤقت، عشان السيناريو مايلوثش مجلد المشروع.
	if dataDirPath() == "" {
		setDataDir(os.TempDir() + "/ltb-sim")
	}
	// مجلد البيانات لازم يكون موجود، زي ما هو موجود في التشغيل الحقيقي.
	_ = os.MkdirAll(dataDirPath(), 0o700)
	if *boot > 0 {
		bootRefFn = func() (time.Time, bool) {
			return time.Now().Add(-time.Duration(*boot) * time.Second), true
		}
	}
	if *adopt {
		existingRestorePointFn = func(maxAge time.Duration) (restorePointInfo, bool) {
			if maxAge != adoptMaxAge {
				fmt.Printf("SIM_BAD_AGE %v\n", maxAge)
			}
			return restorePointInfo{Seq: 9, Name: "LaptopToolbox 1.4.45 — 2026-12-16 21:32", Created: "2026-12-16 21:32"}, true
		}
	}
	if *noexist {
		existingRestorePointFn = func(maxAge time.Duration) (restorePointInfo, bool) {
			return restorePointInfo{}, false
		}
	}
	switch *sim {
	case "gate":
		ok, why := restoreGateForBoot()
		fmt.Printf("SIM_GATE ok=%v why=%q\n", ok, why)
		fmt.Printf("SIM_LINE %s\n", restoreGateLine())
	case "lcu":
		// هل أمر تحديث ويندوز هيعدي الشرط؟ بننده الأمر الحقيقي في حالة الرفض بس
		// (الرفض مالوش أي أثر)، وفي حالة النجاح بنطبع إنه هيكمّل من غير ما نبدأ تنزيل.
		if ok, why := restoreGateForBoot(); ok {
			fmt.Printf("SIM_LCU would_start=true why=%q\n", why)
		} else {
			sum, _ := lcuStartCmd(&command{Cmd: "lcu-start", Arg: "kb=5143583"}, time.Now())
			fmt.Printf("SIM_LCU would_start=false ok=%v why=%q\n", sum["ok"], sum["why"])
		}
	case "repair":
		st := time.Now()
		repairFlowWorker(nil, st)
		s := flowSnapshot()
		fmt.Printf("SIM_FLOW phase=%s took=%d\n", s.Phase, int(time.Since(st).Seconds()))
		fmt.Printf("SIM_STEPS %s\n", flowStepsLine(s.Steps))
		for _, stp := range s.Steps {
			fmt.Printf("SIM_STEP step=%s ok=%v code=%d note=%q verdict=%q why=%q\n",
				stp.Step, stp.OK, stp.Code, stp.Note, stp.Verdict, stp.Why)
		}
	}
	os.Exit(0)
	return true
}
