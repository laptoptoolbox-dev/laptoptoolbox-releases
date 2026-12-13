package main

// تاب التسريع (1.3.39): قياس حقيقي لأسباب البطء على الجهاز، وخطوات محددة،
// وتنفيذ بموافقة المستخدم على كل خطوة.
//
// قواعد ثابتة:
//   - كل رقم هنا مقيس من الجهاز. أي حاجة مش مقاسة بتطلع «مش قادر أقيس» + السبب.
//     مفيش تقدير ولا نسبة تحسين مخترعة.
//   - كل السكربتات قراءة فقط. التنفيذ الوحيد المتاح من هنا هو إيقاف بند بدء
//     تشغيل في حساب المستخدم (HKCU)، وده بيرجع بكارت التراجع.
//   - الحاجات اللي محتاجة صلاحية مدير أو تغيير في النظام بتتعرض كتوصية بالنص
//     وبالرقم المقيس، ومش بتتنفّذ من هنا.

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"time"
)

func init() {
	// الخدمات اللي بتشتغل لوحدها مع الويندوز.
	ps2["speedServices"] = `$s=Get-CimInstance Win32_Service -Filter "StartMode='Auto'" | Select-Object Name,DisplayName,State,PathName; $s | ConvertTo-Json -Compress`

	// عدادت القرص والمعالج (٣ قراءات بفاصل ثانية) + الرام من نظام التشغيل.
	ps2["speedPerf"] = `$t='_Total'; $os=Get-CimInstance Win32_OperatingSystem | Select-Object TotalVisibleMemorySize,FreePhysicalMemory; $k=@(('\PhysicalDisk(' + $t + ')\Avg. Disk sec/Transfer'),('\PhysicalDisk(' + $t + ')\Current Disk Queue Length'),('\Processor(' + $t + ')\% Processor Time')); $c=Get-Counter -Counter $k -SampleInterval 1 -MaxSamples 3 -ErrorAction SilentlyContinue; $smp=@(); if($c){$smp=@($c.CounterSamples | Select-Object Path,CookedValue)}; [pscustomobject]@{Mem=$os;Counters=$smp} | ConvertTo-Json -Compress -Depth 4`

	// مدة آخر إقلاع من سجل ويندوز نفسه (حدث ١٠٠). محتاج صلاحية مدير.
	ps2["speedBoot"] = `$e=Get-WinEvent -FilterHashtable @{LogName="Microsoft-Windows-Diagnostics-Performance/Operational";Id=100} -MaxEvents 1 -ErrorAction SilentlyContinue; if($e){$x=[xml]$e.ToXml(); $v=$x.Event.EventData.Data | Where-Object {$_.Name -eq "BootTime"}; $ms=0; if($v){$ms=[double]$v."#text"}; [pscustomobject]@{Ms=$ms;At=$e.TimeCreated.ToString("s")} | ConvertTo-Json -Compress}`

	// أكبر ١٢ برنامج في الرام، وثواني المعالج التراكمية لكل واحد.
	ps2["speedProcs"] = `Get-Process | Sort-Object -Property WorkingSet64 -Descending | Select-Object -First 12 Name,@{n="MB";e={[int]($_.WorkingSet64/1MB)}},@{n="CPU";e={[int]$_.CPU}} | ConvertTo-Json -Compress`
}

// ---------------------------------------------------------------- الأنواع

type speedProc struct {
	Name string
	MB   float64
	CPU  float64
}

type speedService struct {
	Name       string
	Display    string
	State      string
	Path       string
	ThirdParty bool
}

type speedFacts struct {
	At time.Time

	Startup    []startupRow
	StartupErr string

	Services    []speedService
	ServicesErr string

	MemTotalMB float64
	MemFreeMB  float64
	MemErr     string

	DiskLatencyMs float64
	DiskQueue     float64
	DiskSamples   int
	QueueSamples  int
	DiskErr       string
	QueueErr      string

	CPUPct     float64
	CPUSamples int
	CPUErr     string

	BootSeconds float64
	BootAt      string
	BootErr     string

	Top    []speedProc
	TopErr string
}

// ---------------------------------------------------------------- التحليل

func parseSpeedServices(raw string) ([]speedService, error) {
	type row struct {
		Name        string `json:"Name"`
		DisplayName string `json:"DisplayName"`
		State       string `json:"State"`
		PathName    string `json:"PathName"`
	}
	var arr []row
	if err := json.Unmarshal([]byte(raw), &arr); err != nil {
		var one row
		if e2 := json.Unmarshal([]byte(raw), &one); e2 != nil {
			return nil, fmt.Errorf("رد الخدمات مش مفهوم")
		}
		arr = []row{one}
	}
	out := make([]speedService, 0, len(arr))
	for _, r := range arr {
		if strings.TrimSpace(r.Name) == "" {
			continue
		}
		out = append(out, speedService{
			Name:       r.Name,
			Display:    r.DisplayName,
			State:      r.State,
			Path:       r.PathName,
			ThirdParty: thirdPartyPath(r.PathName),
		})
	}
	return out, nil
}

// thirdPartyPath: الخدمة من مايكروسوفت لو مسارها جوه مجلد ويندوز.
func thirdPartyPath(p string) bool {
	s := strings.ToLower(strings.TrimSpace(strings.Trim(p, `"`)))
	if s == "" {
		return false
	}
	if strings.Contains(s, `\windows\`) || strings.HasPrefix(s, `c:\windows`) {
		return false
	}
	return true
}

type speedCounters struct {
	MemTotalMB float64
	MemFreeMB  float64
	LatencyMs  float64
	Queue      float64
	CPUPct     float64
	// عدّاد قراءات منفصل لكل قياس: عدّاد فاضي في واحد مبيغطيش على التاني.
	LatSamples   int
	QueueSamples int
	CPUSamples   int
}

func parseSpeedPerf(raw string) (speedCounters, error) {
	var o struct {
		Mem *struct {
			TotalVisibleMemorySize float64 `json:"TotalVisibleMemorySize"`
			FreePhysicalMemory     float64 `json:"FreePhysicalMemory"`
		} `json:"Mem"`
		Counters []struct {
			Path        string  `json:"Path"`
			CookedValue float64 `json:"CookedValue"`
		} `json:"Counters"`
	}
	if err := json.Unmarshal([]byte(raw), &o); err != nil {
		return speedCounters{}, fmt.Errorf("رد العدادات مش مفهوم")
	}
	var c speedCounters
	if o.Mem != nil {
		c.MemTotalMB = o.Mem.TotalVisibleMemorySize / 1024
		c.MemFreeMB = o.Mem.FreePhysicalMemory / 1024
	}
	var latN, qN, cpuN int
	for _, s := range o.Counters {
		p := strings.ToLower(s.Path)
		switch {
		case strings.Contains(p, "avg. disk sec/transfer"):
			c.LatencyMs += s.CookedValue * 1000
			latN++
		case strings.Contains(p, "current disk queue length"):
			c.Queue += s.CookedValue
			qN++
		case strings.Contains(p, "% processor time"):
			c.CPUPct += s.CookedValue
			cpuN++
		}
	}
	if latN > 0 {
		c.LatencyMs /= float64(latN)
	}
	if qN > 0 {
		c.Queue /= float64(qN)
	}
	if cpuN > 0 {
		c.CPUPct /= float64(cpuN)
	}
	c.LatSamples = latN
	c.QueueSamples = qN
	c.CPUSamples = cpuN
	return c, nil
}

func parseSpeedBoot(raw string) (float64, string, error) {
	var o struct {
		Ms float64 `json:"Ms"`
		At string  `json:"At"`
	}
	if err := json.Unmarshal([]byte(raw), &o); err != nil || o.Ms <= 0 {
		return 0, "", fmt.Errorf("مفيش قراءة لزمن الإقلاع")
	}
	return o.Ms / 1000, o.At, nil
}

func parseSpeedProcs(raw string) ([]speedProc, error) {
	type row struct {
		Name string  `json:"Name"`
		MB   float64 `json:"MB"`
		CPU  float64 `json:"CPU"`
	}
	var arr []row
	if err := json.Unmarshal([]byte(raw), &arr); err != nil {
		var one row
		if e2 := json.Unmarshal([]byte(raw), &one); e2 != nil {
			return nil, fmt.Errorf("رد البرامج مش مفهوم")
		}
		arr = []row{one}
	}
	out := make([]speedProc, 0, len(arr))
	for _, r := range arr {
		if strings.TrimSpace(r.Name) == "" {
			continue
		}
		out = append(out, speedProc{Name: r.Name, MB: r.MB, CPU: r.CPU})
	}
	return out, nil
}

// ---------------------------------------------------------------- القياس

// speedFactsNow: بيقيس كل حاجة على الجهاز. كل فحص فاشل بيرجّع سببه بنصه،
// ومفيش قيمة افتراضية بتتحسب على إنها قياس.
func speedFactsNow(now time.Time) speedFacts {
	f := speedFacts{At: now}
	if runtime.GOOS != "windows" {
		why := "القياس ده بيشتغل على ويندوز فقط"
		f.StartupErr, f.ServicesErr, f.MemErr, f.DiskErr, f.CPUErr, f.BootErr, f.TopErr = why, why, why, why, why, why, why
		return f
	}

	if rows, err := startupList(); err == nil {
		f.Startup = rows
	} else {
		f.StartupErr = firstN(scrubOut(err.Error()), 160)
	}

	if out, ok, why := runPS2Why("speedServices", "", 45*time.Second); ok {
		if sv, err := parseSpeedServices(out); err == nil {
			f.Services = sv
		} else {
			f.ServicesErr = err.Error()
		}
	} else {
		f.ServicesErr = firstN(scrubOut(why), 160)
	}

	if out, ok, why := runPS2Why("speedPerf", "", 60*time.Second); ok {
		if c, err := parseSpeedPerf(out); err == nil {
			if c.MemTotalMB > 0 {
				f.MemTotalMB, f.MemFreeMB = c.MemTotalMB, c.MemFreeMB
			} else {
				f.MemErr = "رد الرام فاضي"
			}
			if c.LatSamples > 0 {
				f.DiskLatencyMs, f.DiskSamples = c.LatencyMs, c.LatSamples
				if c.QueueSamples > 0 {
					f.DiskQueue, f.QueueSamples = c.Queue, c.QueueSamples
				} else {
					f.QueueErr = "عداد طابور القرص رجع فاضي"
				}
			} else {
				f.DiskErr = "عداد سرعة القرص رجع فاضي"
			}
			if c.CPUSamples > 0 {
				f.CPUPct, f.CPUSamples = c.CPUPct, c.CPUSamples
			} else {
				f.CPUErr = "عداد المعالج رجع فاضي"
			}
		} else {
			f.MemErr, f.DiskErr, f.CPUErr = err.Error(), err.Error(), err.Error()
		}
	} else {
		w := firstN(scrubOut(why), 160)
		f.MemErr, f.DiskErr, f.CPUErr = w, w, w
	}

	if out, ok, why := runPS2Why("speedBoot", "", 45*time.Second); ok {
		if sec, at, err := parseSpeedBoot(out); err == nil {
			f.BootSeconds, f.BootAt = sec, at
		} else {
			f.BootErr = err.Error()
		}
	} else {
		w := firstN(scrubOut(why), 160)
		if w == "" {
			w = "سجل أداء الإقلاع مش متاح (محتاج صلاحية مدير)"
		}
		f.BootErr = w
	}

	if out, ok, why := runPS2Why("speedProcs", "", 45*time.Second); ok {
		if p, err := parseSpeedProcs(out); err == nil {
			f.Top = p
		} else {
			f.TopErr = err.Error()
		}
	} else {
		f.TopErr = firstN(scrubOut(why), 160)
	}

	return f
}

// ---------------------------------------------------------------- الخطة

// speedProposal: خطوة واحدة، بسببها المقيس، وهل تتنفّذ من هنا ولا لأ.
type speedProposal struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Why     string `json:"why"`
	Action  string `json:"action"` // disable_startup | none
	Name    string `json:"name,omitempty"`
	Hive    string `json:"hive,omitempty"`
	RunHere bool   `json:"run_here"`
	// Unknown: البند معناه «مش قادر أقيس» + السبب، مش توصية.
	Unknown bool   `json:"unknown,omitempty"`
	Note    string `json:"note,omitempty"`
}

const (
	speedBootSlowSec  = 60.0
	speedDiskSlowMs   = 20.0
	speedQueueHigh    = 2.0
	speedCPUBusyPct   = 80.0
	speedMemLowFreeMB = 1536.0
	speedStartupMany  = 6
)

// speedPlan: بتاخد المقاسات وترجّع خطوات مرتبة. كل خطوة ليها رقم مقيس في
// نصها؛ ولو الرقم مش موجود، الخطوة مش بتتولد أصلًا.
func speedPlan(f speedFacts) []speedProposal {
	out := []speedProposal{}

	// ١) برامج بتفتح مع الويندوز.
	onHKCU, onOther := 0, 0
	for _, s := range f.Startup {
		if s.State == "off" {
			continue
		}
		if s.Hive == "HKCU" {
			onHKCU++
		} else {
			onOther++
		}
	}
	n := onHKCU + onOther
	if f.StartupErr != "" {
		out = append(out, speedProposal{ID: "startup-unknown", Title: "برامج بدء التشغيل: مش قادر أقيس", Why: f.StartupErr, Action: "none", Unknown: true})
	}
	// بنقترح إيقاف بند بعينه بس لما القياس يقول إن بدء التشغيل مشكلة فعلًا:
	// عدد بنود كبير، أو إقلاع بطيء مقيس. غير كده مفيش داعي نزنّ على المستخدم.
	startupProblem := n >= speedStartupMany || (f.BootErr == "" && f.BootSeconds > speedBootSlowSec)
	if n >= speedStartupMany {
		out = append(out, speedProposal{
			ID:      "startup-count",
			Title:   fmt.Sprintf("%d برنامج بيفتح مع الويندوز", n),
			Why:     fmt.Sprintf("مقيس من مفاتيح بدء التشغيل: %d في حسابك، و%d في مفاتيح النظام.", onHKCU, onOther),
			Action:  "none",
			RunHere: false,
			Note:    "كل بند من حسابك ليه زرار إيقاف تحت، وبيرجع بكارت التراجع. بنود النظام محتاجة صلاحية مدير.",
		})
	}
	if startupProblem {
		for _, s := range f.Startup {
			if s.State == "off" || s.Hive != "HKCU" {
				continue
			}
			why := fmt.Sprintf("مقيس في مفاتيح بدء التشغيل: البند شغال مع الويندوز في حسابك، ومعاه %d بند شغال.", n)
			if f.BootErr == "" && f.BootSeconds > speedBootSlowSec {
				why += fmt.Sprintf(" وآخر إقلاع مقيس %.0f ثانية.", f.BootSeconds)
			}
			why += " إيقافه مش بيمسح البرنامج."
			out = append(out, speedProposal{
				ID:      "startup:" + s.Name,
				Title:   "إيقاف «" + s.Name + "» من بدء التشغيل",
				Why:     why,
				Action:  "disable_startup",
				Name:    s.Name,
				Hive:    "HKCU",
				RunHere: true,
			})
		}
	}

	// ٢) زمن الإقلاع.
	if f.BootErr != "" {
		out = append(out, speedProposal{ID: "boot-unknown", Title: "زمن الإقلاع: مش قادر أقيس", Unknown: true, Why: f.BootErr, Action: "none"})
	} else if f.BootSeconds > speedBootSlowSec {
		out = append(out, speedProposal{
			ID:     "boot-slow",
			Title:  fmt.Sprintf("الإقلاع بياخد %.0f ثانية", f.BootSeconds),
			Why:    fmt.Sprintf("مقيس من حدث أداء الإقلاع في سجل ويندوز: %.0f ثانية%s. السبب الغالب برامج بدء التشغيل اللي فوق.", f.BootSeconds, atSuffix(f.BootAt)),
			Action: "none",
		})
	}

	// ٣) القرص.
	if f.DiskErr != "" {
		out = append(out, speedProposal{ID: "disk-unknown", Title: "سرعة القرص: مش قادر أقيس", Unknown: true, Why: f.DiskErr, Action: "none"})
	} else if f.DiskLatencyMs > speedDiskSlowMs || (f.QueueSamples > 0 && f.DiskQueue > speedQueueHigh) {
		why := fmt.Sprintf("متوسط %d قراءات لزمن النقل من عدّاد ويندوز: %.1f مللي ثانية.", f.DiskSamples, f.DiskLatencyMs)
		if f.QueueSamples > 0 {
			why += fmt.Sprintf(" وطول طابور القرص %.1f من %d قراءات.", f.DiskQueue, f.QueueSamples)
		}
		out = append(out, speedProposal{
			ID:     "disk-slow",
			Title:  fmt.Sprintf("القرص بطيء: %.1f مللي ثانية للنقل الواحد", f.DiskLatencyMs),
			Why:    why,
			Action: "none",
			Note:   "ده عطل في القرص نفسه أو ضغط عليه. مش بيتحل بإعداد في البرنامج.",
		})
	}

	// ٤) الرام.
	if f.MemErr != "" {
		out = append(out, speedProposal{ID: "mem-unknown", Title: "الرام: مش قادر أقيس", Unknown: true, Why: f.MemErr, Action: "none"})
	} else {
		free := f.MemFreeMB
		if free < speedMemLowFreeMB {
			top := ""
			if len(f.Top) > 0 {
				t := f.Top
				if len(t) > 3 {
					t = t[:3]
				}
				parts := make([]string, 0, len(t))
				for _, p := range t {
					parts = append(parts, fmt.Sprintf("%s %.0f ميجابايت", p.Name, p.MB))
				}
				top = " أكبر ثلاث برامج في الرام: " + strings.Join(parts, "، ") + "."
			}
			out = append(out, speedProposal{
				ID:     "mem-low",
				Title:  fmt.Sprintf("الرام الفاضي %.0f ميجابايت من %.1f جيجابايت", free, f.MemTotalMB/1024),
				Why:    fmt.Sprintf("مقيس من نظام التشغيل الآن: الفاضي %.0f ميجابايت من %.0f ميجابايت.", free, f.MemTotalMB) + top,
				Action: "none",
				Note:   "البرنامج مش بيقفل برامج عنك. الخطوة هنا إنك تقفل اللي مش محتاجه.",
			})
		}
	}

	// ٥) المعالج.
	if f.CPUErr != "" {
		out = append(out, speedProposal{ID: "cpu-unknown", Title: "المعالج: مش قادر أقيس", Unknown: true, Why: f.CPUErr, Action: "none"})
	} else if f.CPUPct > speedCPUBusyPct {
		out = append(out, speedProposal{
			ID:     "cpu-busy",
			Title:  fmt.Sprintf("المعالج مشغول %.0f%%", f.CPUPct),
			Why:    fmt.Sprintf("متوسط %d قراءات من عدّاد ويندوز.", f.CPUSamples),
			Action: "none",
		})
	}

	// ٦) الخدمات.
	if f.ServicesErr != "" {
		out = append(out, speedProposal{ID: "svc-unknown", Title: "الخدمات: مش قادر أقيس", Unknown: true, Why: f.ServicesErr, Action: "none"})
	} else {
		var third []string
		for _, s := range f.Services {
			if s.ThirdParty && strings.EqualFold(s.State, "Running") {
				third = append(third, s.Name)
			}
		}
		if len(third) > 0 {
			names := third
			if len(names) > 6 {
				names = names[:6]
			}
			out = append(out, speedProposal{
				ID:     "svc-third",
				Title:  fmt.Sprintf("%d خدمة من غير مايكروسوفت شغالة تلقائي", len(third)),
				Why:    "مقيس من قايمة الخدمات: " + strings.Join(names, "، ") + ".",
				Action: "none",
				Note:   "تغيير الخدمات محتاج صلاحية مدير ومش بيتنفّذ من هنا.",
			})
		}
	}

	return out
}

func atSuffix(at string) string {
	if strings.TrimSpace(at) == "" {
		return ""
	}
	return " (" + at + ")"
}
