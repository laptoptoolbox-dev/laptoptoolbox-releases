package main

// 1.3.39 — تاب التسريع.
//
// اللي بيتختبر هنا هو الجزء اللي أقدر أقيسه على الجهاز ده: تحليل رد الفحص
// الحقيقي (بنصوص مسجّلة من PowerShell)، وقواعد الخطة، وإن كل رقم في الخطة
// جاي من قياس. القياس الحقيقي نفسه على ويندوز مش مقيس من هنا، وبيتعرض في
// التقرير كـ«مش مقيس» ومش بيتحسب نجاح.

import (
	"os"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------- التحليل

func TestParseSpeedServicesFindsThirdParty(t *testing.T) {
	raw := `[{"Name":"WinDefend","DisplayName":"Microsoft Defender","State":"Running","PathName":"\"C:\\Windows\\System32\\svchost.exe\" -k netsvcs"},
	{"Name":"NvContainerLocalSystem","DisplayName":"NVIDIA Container","State":"Running","PathName":"\"C:\\Program Files\\NVIDIA Corporation\\NvContainer\\nvcontainer.exe\" /service"},
	{"Name":"Spooler","DisplayName":"Print Spooler","State":"Stopped","PathName":"C:\\Windows\\System32\\spoolsv.exe"}]`
	sv, err := parseSpeedServices(raw)
	if err != nil {
		t.Fatalf("التحليل فشل: %v", err)
	}
	if len(sv) != 3 {
		t.Fatalf("عدد الخدمات %d مش 3", len(sv))
	}
	if sv[0].ThirdParty {
		t.Fatal("خدمة ويندوز اتحسبت من غير مايكروسوفت")
	}
	if !sv[1].ThirdParty {
		t.Fatal("خدمة NVIDIA ما اتحسبتش من غير مايكروسوفت")
	}
	if sv[2].ThirdParty {
		t.Fatal("Spooler اتحسبت من غير مايكروسوفت")
	}
}

func TestParseSpeedPerfAveragesSamples(t *testing.T) {
	raw := `{"Mem":{"TotalVisibleMemorySize":16663388,"FreePhysicalMemory":2097152},
	"Counters":[
	{"Path":"\\\\pc\\physicaldisk(_total)\\avg. disk sec/transfer","CookedValue":0.02},
	{"Path":"\\\\pc\\physicaldisk(_total)\\avg. disk sec/transfer","CookedValue":0.04},
	{"Path":"\\\\pc\\physicaldisk(_total)\\current disk queue length","CookedValue":1},
	{"Path":"\\\\pc\\physicaldisk(_total)\\current disk queue length","CookedValue":3},
	{"Path":"\\\\pc\\processor(_total)\\% processor time","CookedValue":10},
	{"Path":"\\\\pc\\processor(_total)\\% processor time","CookedValue":30}]}`
	c, err := parseSpeedPerf(raw)
	if err != nil {
		t.Fatalf("التحليل فشل: %v", err)
	}
	if c.LatSamples != 2 || c.QueueSamples != 2 || c.CPUSamples != 2 {
		t.Fatalf("عدّادات القراءات غلط: قرص %d، طابور %d، معالج %d", c.LatSamples, c.QueueSamples, c.CPUSamples)
	}
	if c.LatencyMs < 29.9 || c.LatencyMs > 30.1 {
		t.Fatalf("متوسط زمن النقل %.2f مللي مش 30", c.LatencyMs)
	}
	if c.Queue < 1.9 || c.Queue > 2.1 {
		t.Fatalf("متوسط الطابور %.2f مش 2", c.Queue)
	}
	if c.CPUPct < 19.9 || c.CPUPct > 20.1 {
		t.Fatalf("متوسط المعالج %.2f مش 20", c.CPUPct)
	}
	if c.MemTotalMB < 16270 || c.MemTotalMB > 16280 {
		t.Fatalf("إجمالي الرام %.0f ميجا مش حوالي 16273", c.MemTotalMB)
	}
	if c.MemFreeMB < 2047 || c.MemFreeMB > 2049 {
		t.Fatalf("الرام الفاضي %.0f ميجا مش 2048", c.MemFreeMB)
	}
}

func TestParseSpeedPerfEmptyCountersIsError(t *testing.T) {
	// رد فيه رام بس من غير عدادات: المفروض يرجّع صفر قراءات، والقياس يتعامل معاه كـ«مش مقيس».
	c, err := parseSpeedPerf(`{"Mem":{"TotalVisibleMemorySize":8000000,"FreePhysicalMemory":1000000},"Counters":[]}`)
	if err != nil {
		t.Fatalf("رد من غير عدادات مايتعاملش كخطأ تحليل: %v", err)
	}
	if c.LatSamples != 0 || c.QueueSamples != 0 || c.CPUSamples != 0 {
		t.Fatalf("عدّادات القراءات مش صفر: %d/%d/%d", c.LatSamples, c.QueueSamples, c.CPUSamples)
	}
}

func TestParseSpeedBootSeconds(t *testing.T) {
	sec, at, err := parseSpeedBoot(`{"Ms":83000,"At":"2026-12-10T08:12:00"}`)
	if err != nil {
		t.Fatalf("التحليل فشل: %v", err)
	}
	if sec != 83 {
		t.Fatalf("زمن الإقلاع %.0f ثانية مش 83", sec)
	}
	if at == "" {
		t.Fatal("وقت الإقلاع مش راجع")
	}
	if _, _, err := parseSpeedBoot(""); err == nil {
		t.Fatal("رد فاضي المفروض يبقى خطأ مش صفر ثانية")
	}
}

func TestParseSpeedProcs(t *testing.T) {
	p, err := parseSpeedProcs(`[{"Name":"chrome","MB":820,"CPU":120},{"Name":"Code","MB":610,"CPU":40}]`)
	if err != nil {
		t.Fatalf("التحليل فشل: %v", err)
	}
	if len(p) != 2 || p[0].Name != "chrome" || p[0].MB != 820 {
		t.Fatalf("البرامج اتحللت غلط: %+v", p)
	}
}

// ---------------------------------------------------------------- الخطة

func healthyFacts() speedFacts {
	return speedFacts{
		At:            time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
		BootSeconds:   25,
		MemTotalMB:    16384,
		MemFreeMB:     6000,
		DiskLatencyMs: 3,
		DiskQueue:     0.2,
		DiskSamples:   3,
		CPUPct:        12,
		CPUSamples:    3,
		Startup: []startupRow{
			{Name: "OneDrive", State: "on", Hive: "HKCU"},
			{Name: "Teams", State: "off", Hive: "HKCU"},
		},
		Services: []speedService{
			{Name: "Spooler", State: "Running", Path: `C:\Windows\System32\spoolsv.exe`},
		},
	}
}

// جهاز سليم: مفيش خطوات، ومفيش أرقام مخترعة.
func TestSpeedPlanHealthyIsEmpty(t *testing.T) {
	if p := speedPlan(healthyFacts()); len(p) != 0 {
		t.Fatalf("جهاز سليم طلعت له خطوات: %+v", p)
	}
}

// كل خطوة لازم يكون فيها رقم مقيس أو سبب صريح، ومفيش خطوة من غير نص.
func TestSpeedPlanEveryProposalCarriesEvidence(t *testing.T) {
	f := healthyFacts()
	f.BootSeconds = 95
	f.DiskLatencyMs = 40
	f.MemFreeMB = 700
	f.CPUPct = 92
	f.Startup = append(f.Startup, startupRow{Name: "Adobe", State: "on", Hive: "HKCU"})
	f.Services = append(f.Services, speedService{Name: "NvSvc", State: "Running", Path: `C:\Program Files\NVIDIA\nv.exe`})
	for i := 0; i < 6; i++ {
		f.Startup = append(f.Startup, startupRow{Name: "x" + string(rune('a'+i)), State: "on", Hive: "HKCU"})
	}
	plan := speedPlan(f)
	if len(plan) < 5 {
		t.Fatalf("الخطة قصيرة جدًا: %d خطوة", len(plan))
	}
	for _, p := range plan {
		if strings.TrimSpace(p.Title) == "" || strings.TrimSpace(p.Why) == "" {
			t.Fatalf("خطوة من غير عنوان أو سبب: %+v", p)
		}
		if p.Action != "disable_startup" && !strings.ContainsAny(p.Why, "0123456789") {
			t.Fatalf("خطوة توصية من غير رقم مقيس: %+v", p)
		}
	}
}

// الأرقام اللي في نص الخطة هي نفس الأرقام المقاسة.
func TestSpeedPlanUsesMeasuredNumbers(t *testing.T) {
	f := healthyFacts()
	f.BootSeconds = 95
	f.DiskLatencyMs = 40
	plan := speedPlan(f)
	joined := ""
	for _, p := range plan {
		joined += p.Title + " | " + p.Why + "\n"
	}
	for _, want := range []string{"95 ثانية", "40.0 مللي"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("الخطة مش فيها الرقم المقيس %q:\n%s", want, joined)
		}
	}
}

// اللي مش مقاس بيطلع «مش قادر أقيس» وسببه، ومش بيتحول لتوصية.
func TestSpeedPlanUnknownsAreSaid(t *testing.T) {
	f := speedFacts{
		At:          time.Now(),
		BootErr:     "محتاج صلاحية مدير",
		DiskErr:     "عدادات القرص رجعت فاضية",
		MemErr:      "مش قادر أقرا الرام",
		CPUErr:      "عدادات المعالج رجعت فاضية",
		ServicesErr: "مش قادر أقرا الخدمات",
		StartupErr:  "مش قادر أقرا بدء التشغيل",
	}
	plan := speedPlan(f)
	need := map[string]bool{"boot-unknown": false, "disk-unknown": false, "mem-unknown": false, "cpu-unknown": false, "svc-unknown": false}
	for _, p := range plan {
		if _, ok := need[p.ID]; ok {
			need[p.ID] = true
			if p.Action != "none" || p.RunHere {
				t.Fatalf("بند غير مقاس اتحول لتنفيذ: %+v", p)
			}
			if !strings.Contains(p.Title, "مش قادر أقيس") {
				t.Fatalf("البند مش بيقول إنه مش قادر يقيس: %+v", p)
			}
		}
	}
	for id, seen := range need {
		if !seen {
			t.Fatalf("البند %s مش موجود في الخطة رغم إن قياسه فشل", id)
		}
	}
}

// بنود بدء التشغيل: اللي في حساب المستخدم بس هو اللي ليه زرار تنفيذ.
func TestSpeedPlanOnlyHKCUIsRunnable(t *testing.T) {
	f := healthyFacts()
	for i := 0; i < 6; i++ {
		f.Startup = append(f.Startup, startupRow{Name: "h" + string(rune('a'+i)), State: "on", Hive: "HKCU"})
	}
	f.Startup = append(f.Startup, startupRow{Name: "SysItem", State: "on", Hive: "HKLM"})
	for _, p := range speedPlan(f) {
		if p.Action == "disable_startup" && p.Hive != "HKCU" {
			t.Fatalf("خطوة تنفيذ على مفتاح مش بتاع المستخدم: %+v", p)
		}
		if p.Name == "SysItem" && p.RunHere {
			t.Fatalf("بند HKLM اتحط قابل للتنفيذ: %+v", p)
		}
	}
}

// البند المتوقف أصلًا مش بيظهر كخطوة إيقاف.
func TestSpeedPlanSkipsAlreadyDisabled(t *testing.T) {
	f := healthyFacts()
	for i := 0; i < 6; i++ {
		f.Startup = append(f.Startup, startupRow{Name: "h" + string(rune('a'+i)), State: "on", Hive: "HKCU"})
	}
	f.Startup = append(f.Startup, startupRow{Name: "AlreadyOff", State: "off", Hive: "HKCU"})
	for _, p := range speedPlan(f) {
		if p.Name == "AlreadyOff" {
			t.Fatal("بند متوقف ظهر كخطوة إيقاف")
		}
	}
}

// سكربتات القياس الجديدة لازم تكون قراءة فقط وتعدّي نفس بوابة الأوامر.
func TestSpeedScriptsPassGate(t *testing.T) {
	for _, k := range []string{"speedServices", "speedPerf", "speedBoot", "speedProcs"} {
		src, ok := ps2[k]
		if !ok || strings.TrimSpace(src) == "" {
			t.Fatalf("السكربت %s مش موجود", k)
		}
		if err := psGate(src); err != nil {
			t.Fatalf("السكربت %s اترفض من البوابة: %v", k, err)
		}
	}
}

// زمن الإقلاع لازم يتقري بالاسم (BootTime) مش بترتيب الحقل، لأن ترتيب حقول
// الحدث مش ثابت بين نسخ ويندوز. الاختبار بيمنع أي رجوع لقراءة بالفهرس.
func TestSpeedBootScriptReadsFieldByName(t *testing.T) {
	src := ps2["speedBoot"]
	if strings.Contains(src, "Properties[") {
		t.Fatalf("السكربت بيقرا الحقل بترتيبه، وده ممكن يعرض رقم غلط: %s", src)
	}
	if !strings.Contains(src, `-eq "BootTime"`) {
		t.Fatalf("السكربت مش بيدوّر على الحقل باسمه: %s", src)
	}
}

// عدّاد قراءات مستقل لكل قياس: عدّاد المعالج لوحده مبيخليش القرص «مقيس».
func TestDiskSamplesOnlyCountDiskReadings(t *testing.T) {
	raw := `{"Mem":{"TotalVisibleMemorySize":8000000,"FreePhysicalMemory":2000000},
	"Counters":[{"Path":"\\\\pc\\processor(_total)\\% processor time","CookedValue":25}]}`
	c, err := parseSpeedPerf(raw)
	if err != nil {
		t.Fatalf("التحليل فشل: %v", err)
	}
	if c.LatSamples != 0 {
		t.Fatalf("قراءات القرص %d المفروض صفر (مفيش عدّاد قرص في الرد)", c.LatSamples)
	}
	if c.CPUSamples != 1 {
		t.Fatalf("قراءات المعالج %d المفروض 1", c.CPUSamples)
	}
	f := speedFacts{At: time.Now(), MemTotalMB: c.MemTotalMB, MemFreeMB: c.MemFreeMB}
	if c.LatSamples > 0 {
		f.DiskLatencyMs, f.DiskSamples = c.LatencyMs, c.LatSamples
	} else {
		f.DiskErr = "عداد سرعة القرص رجع فاضي"
	}
	if c.CPUSamples > 0 {
		f.CPUPct, f.CPUSamples = c.CPUPct, c.CPUSamples
	}
	for _, p := range speedPlan(f) {
		if p.ID == "disk-slow" {
			t.Fatal("طلع اقتراح قرص من غير أي قراءة قرص")
		}
	}
	seen := false
	for _, p := range speedPlan(f) {
		if p.ID == "disk-unknown" {
			seen = true
		}
	}
	if !seen {
		t.Fatal("القرص مش مقيس ومفيش بند «مش قادر أقيس» للقرص")
	}
}

// والعكس: عدّاد القرص لوحده مبيخليش المعالج «مقيس».
func TestCPUSamplesOnlyCountCPUReadings(t *testing.T) {
	raw := `{"Mem":{"TotalVisibleMemorySize":8000000,"FreePhysicalMemory":2000000},
	"Counters":[{"Path":"\\\\pc\\physicaldisk(_total)\\avg. disk sec/transfer","CookedValue":0.004}]}`
	c, err := parseSpeedPerf(raw)
	if err != nil {
		t.Fatalf("التحليل فشل: %v", err)
	}
	if c.CPUSamples != 0 {
		t.Fatalf("قراءات المعالج %d المفروض صفر", c.CPUSamples)
	}
	if c.LatSamples != 1 {
		t.Fatalf("قراءات القرص %d المفروض 1", c.LatSamples)
	}
	f := speedFacts{At: time.Now(), MemTotalMB: c.MemTotalMB, MemFreeMB: c.MemFreeMB, DiskLatencyMs: c.LatencyMs, DiskSamples: c.LatSamples}
	if c.CPUSamples == 0 {
		f.CPUErr = "عداد المعالج رجع فاضي"
	}
	for _, p := range speedPlan(f) {
		if p.ID == "cpu-busy" {
			t.Fatal("طلع اقتراح معالج من غير أي قراءة معالج")
		}
	}
	seen := false
	for _, p := range speedPlan(f) {
		if p.ID == "cpu-unknown" {
			seen = true
		}
	}
	if !seen {
		t.Fatal("المعالج مش مقيس ومفيش بند «مش قادر أقيس» للمعالج")
	}
}

// شريط العدد في الواجهة بيعدّ اللي ليه زرار تنفيذ بس.
// 1.3.40: التنفيذ انتقل لقسم «إصلاح»، فالعدّاد بقى هناك: إصلاحات متاحة +
// بنود بدء تشغيل شغّالة. والعدّاد اللي في «تشخيص» بقى بيعد توصيات بس.
func TestSpeedPillCountsRunnableOnly(t *testing.T) {
	b, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "items.filter((it) => it.tested && !it.applied && !it.err).length") {
		t.Fatal("شريط العدد مش بيعدّ الإصلاحات القابلة للتنفيذ")
	}
	if !strings.Contains(s, "filter((x) => x.tested && x.state === 'on')") {
		t.Fatal("شريط العدد مش بيعدّ بنود بدء التشغيل الشغّالة")
	}
	if strings.Contains(s, "plan.filter((p) => p.run_here && p.action === 'disable_startup').length") {
		t.Fatal("العدّاد القديم اللي كان بيعد بنود التنفيذ في قسم التشخيص لسه موجود")
	}
}

// كل قياس لازم يطلع للوحة بمفاتيحه التلاتة: القيمة، عدّاد القراءات، والسبب.
// أي مفتاح بيتحسب ومش بيطلع = اللوحة بتقول «مش مقيس» على قياس حصل.
func TestEveryMeasurementReachesThePanel(t *testing.T) {
	f := healthyFacts()
	f.DiskSamples, f.QueueSamples = 3, 2
	f.QueueErr = ""
	j := speedMeasureJSON(f)
	disk, ok := j["disk"].(map[string]any)
	if !ok {
		t.Fatal("مفيش خريطة قرص في رد اللوحة")
	}
	for _, k := range []string{"ms", "samples", "queue", "queue_samples", "err", "queue_err"} {
		if _, has := disk[k]; !has {
			t.Fatalf("مفتاح %q مش واصل للوحة", k)
		}
	}
	if disk["queue_samples"] != 2 {
		t.Fatalf("queue_samples واصل %v مش 2", disk["queue_samples"])
	}
	for name, key := range map[string]string{"boot": "err", "mem": "err", "cpu": "err"} {
		m, ok := j[name].(map[string]any)
		if !ok {
			t.Fatalf("مفيش خريطة %s", name)
		}
		if _, has := m[key]; !has {
			t.Fatalf("%s مش بيطلع سبب الفشل للوحة", name)
		}
	}
	// سبب فشل عدّاد الطابور لازم يوصل، مش يتحسب ويتوه.
	f.QueueErr = "عداد طابور القرص رجع فاضي"
	j2 := speedMeasureJSON(f)
	if got := j2["disk"].(map[string]any)["queue_err"]; got != "عداد طابور القرص رجع فاضي" {
		t.Fatalf("سبب فشل عدّاد الطابور واصل %v", got)
	}
}
