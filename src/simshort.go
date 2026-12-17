//go:build simshort

package main

// 1.4.51: بناء سيناريو الاختبار الحقيقي (مش بينزل للمستخدم).
//
// بيحاكي الاستخدام الحقيقي على ويندوز من غير ويندوز:
//   --sim=gate     يطبع حالة شرط نقطة الاستعادة ويسكت
//   --sim=repair   يشغّل مسار الإصلاح كامل (نقطة استعادة وهمية + sfc + restorehealth)
//   --sim=boot=N   يزوّر وقت تشغيل النظام كأن الجهاز اتشغّل من N ثانية (محاكاة ريستارت)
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
	flag.Parse()
	if *sim == "" {
		return false
	}
	// مجلد بيانات مؤقت، عشان السيناريو مايلوثش مجلد المشروع.
	if dataDirPath() == "" {
		setDataDir(os.TempDir() + "/ltb-sim")
	}
	if *boot > 0 {
		bootRefFn = func() (time.Time, bool) {
			return time.Now().Add(-time.Duration(*boot) * time.Second), true
		}
	}
	switch *sim {
	case "gate":
		ok, why := restoreGateForBoot()
		fmt.Printf("SIM_GATE ok=%v why=%q\n", ok, why)
		fmt.Printf("SIM_LINE %s\n", restoreGateLine())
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
