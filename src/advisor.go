package main

// المستشار: محرّك استنتاج محلي بيقرا أرقامًا حقيقية من الجهاز، ويطلّع منها
// خلاصة عربية: ما وجدته، ولماذا يهم، والخطوة المقترحة.
// قواعد ثابتة في الكود — مفيش نموذج لغوي، ومفيش أي اتصال بالشبكة، ومفيش تنفيذ.
// كل خطوة مقترحة بتنفّذ من التابات الموجودة بعد موافقة المستخدم، مش من هنا.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type advisorMetrics struct {
	FreeBytes  int64
	TotalBytes int64
	SpaceOK    bool
	SpaceWhy   string

	WUPending int
	WUOK      bool
	WUWhy     string

	GPUName    string
	DriverDate string
	GPUOK      bool
	GPUWhy     string

	PSVersion string
	OSCaption string
	OSBuild   string
	Admin     bool
	Winget    bool
	EnvOK     bool
	EnvWhy    string
}

type advisorFinding struct {
	ID         string `json:"id"`
	Level      string `json:"level"`
	Title      string `json:"title"`
	Found      string `json:"found"`
	Why        string `json:"why"`
	Step       string `json:"step"`
	Confidence string `json:"confidence"`
	Tab        string `json:"tab,omitempty"`
	Unknown    bool   `json:"unknown,omitempty"`
}

const (
	levelHigh   = "خطر"
	levelMedium = "متوسط"
	levelLow    = "منخفض"
	levelNone   = "غير معروف"

	// الحدود دي معلنة عشان الاختبارات تختبرها برقم واحد.
	diskLowPercent  = 10.0 // نسبة حرة أقل من كده = مساحة منخفضة
	diskLowGB       = 8.0  // أو أقل من ٨ جيجابايت حرة
	diskCriticalGB  = 3.0  // أقل من ٣ جيجا = خطر
	driverOldMonths = 24.0 // تعريف أقدم من سنتين
	minPSVersion    = 5.1
)

// collectAdvisorMetrics: قراءة فقط، بنفس الفحوصات الثابتة الموجودة.
func collectAdvisorMetrics() advisorMetrics {
	var m advisorMetrics
	root := "/"
	if runtime.GOOS == "windows" {
		root = `C:\`
	}
	if free, total, ok := freeBytes(root); ok && total > 0 {
		m.FreeBytes, m.TotalBytes, m.SpaceOK = free, total, true
	} else {
		m.SpaceWhy = "لم يُرجع النظام أرقام المساحة"
	}

	if out, ok, why := runPS2Why("selfdiag", "", 30*time.Second); ok {
		var e struct {
			PS     string `json:"PS"`
			OS     string `json:"OS"`
			Build  string `json:"Build"`
			Winget bool   `json:"Winget"`
			Admin  bool   `json:"Admin"`
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &e); err == nil {
			m.PSVersion, m.OSCaption, m.OSBuild = e.PS, e.OS, e.Build
			m.Winget, m.Admin, m.EnvOK = e.Winget, e.Admin, true
		} else {
			m.EnvWhy = "رد فحص البيئة ليس JSON مفهومًا"
		}
	} else {
		m.EnvWhy = why
	}

	if out, ok, why := runPS2Why("wu", "", 90*time.Second); ok {
		m.WUPending, m.WUOK = countPendingUpdates(out), true
	} else {
		m.WUWhy = why
	}

	if out, ok, why := runPS2Why("gpu", "", 45*time.Second); ok {
		name, date := firstGPU(out)
		if name == "" && date == "" {
			m.GPUWhy = "لم يُرجع فحص كرت الشاشة أي بيانات"
		} else {
			m.GPUName, m.DriverDate, m.GPUOK = name, date, true
		}
	} else {
		m.GPUWhy = why
	}
	return m
}

// countPendingUpdates: رد فحص ويندوز إما كائن واحد أو مصفوفة أو فراغ.
func countPendingUpdates(raw string) int {
	s := strings.TrimSpace(raw)
	if s == "" || s == "null" {
		return 0
	}
	if strings.HasPrefix(s, "{") {
		return 1
	}
	var arr []map[string]any
	if err := json.Unmarshal([]byte(s), &arr); err != nil {
		return 0
	}
	return len(arr)
}

// firstGPU: اسم أول كرت وتاريخ تعريفه (Win32_VideoController).
func firstGPU(raw string) (name, date string) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "null" {
		return "", ""
	}
	type gpu struct {
		Name          string `json:"Name"`
		DriverDate    string `json:"DriverDate"`
		DriverVersion string `json:"DriverVersion"`
	}
	var one gpu
	if strings.HasPrefix(s, "{") {
		if err := json.Unmarshal([]byte(s), &one); err != nil {
			return "", ""
		}
		return strings.TrimSpace(one.Name), strings.TrimSpace(one.DriverDate)
	}
	var many []gpu
	if err := json.Unmarshal([]byte(s), &many); err != nil || len(many) == 0 {
		return "", ""
	}
	return strings.TrimSpace(many[0].Name), strings.TrimSpace(many[0].DriverDate)
}

// driverDateOf: تاريخ CIM زي 20200115000000.000000-000 → وقت.
func driverDateOf(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 8 {
		return time.Time{}, false
	}
	y, e1 := strconv.Atoi(s[0:4])
	mo, e2 := strconv.Atoi(s[4:6])
	d, e3 := strconv.Atoi(s[6:8])
	if e1 != nil || e2 != nil || e3 != nil || mo < 1 || mo > 12 || d < 1 || d > 31 {
		return time.Time{}, false
	}
	return time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC), true
}

func psVersionOf(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return 0, false
	}
	major, e1 := strconv.Atoi(parts[0])
	minor, e2 := strconv.Atoi(parts[1])
	if e1 != nil || e2 != nil {
		return 0, false
	}
	return float64(major) + float64(minor)/10, true
}

func toGB(n int64) float64 { return float64(n) / (1 << 30) }

// advisorFindings: الدالة الحكم — بلا شبكة وبلا وقت حقيقي، عشان تتختبر.
// now بيتحدد من برّه. learned = عدد المرات اللي المستخدم قبل فيها الاقتراح.
func advisorFindings(m advisorMetrics, now time.Time, learned map[string]int) []advisorFinding {
	var out []advisorFinding

	// ١) المساحة
	if !m.SpaceOK {
		out = append(out, advisorFinding{
			ID: "space_unknown", Level: levelNone, Title: "المساحة الحرة",
			Found:      "مش قادر أقيس المساحة الحرة (" + m.SpaceWhy + ").",
			Why:        "من غير الرقم ده مش هقدر أحكم إن كانت المساحة هي سبب البطء.",
			Step:       "أعد تشغيل البرنامج ثم اضغط «افحص واقترح» مرة أخرى.",
			Confidence: "لا يوجد حكم", Unknown: true, Tab: "space",
		})
	} else {
		freeGB := toGB(m.FreeBytes)
		pct := 100 * float64(m.FreeBytes) / float64(m.TotalBytes)
		found := "المساحة الحرة " + ftoa(freeGB, 1) + " جيجابايت من " + ftoa(toGB(m.TotalBytes), 1) + " (" + ftoa(pct, 1) + "%)."
		switch {
		case freeGB < diskCriticalGB:
			out = append(out, advisorFinding{
				ID: "disk_critical", Level: levelHigh, Title: "المساحة الحرة على وشك تنفد",
				Found:      found,
				Why:        "لما المساحة تقل عن ٣ جيجابايت، ويندوز نفسه بيبطأ، والتحديثات والملفات المؤقتة بتفشل، وبعض البرامج بتقفل فجأة.",
				Step:       "افتح تاب «المساحة» لتعرف أكبر المجلدات، ثم تاب «تنظيف» واعمل فحصًا وراجع قائمة الحذف قبل التنفيذ.",
				Confidence: "قاعدة ثابتة: أقل من " + ftoa(diskCriticalGB, 0) + " جيجابايت", Tab: "clean",
			})
		case freeGB < diskLowGB || pct < diskLowPercent:
			out = append(out, advisorFinding{
				ID: "disk_low", Level: levelMedium, Title: "المساحة الحرة منخفضة",
				Found:      found,
				Why:        "أقل من " + ftoa(diskLowGB, 0) + " جيجابايت أو أقل من " + ftoa(diskLowPercent, 0) + "% فاضية بيخلي ويندوز يشتغل أبطأ، والتحديثات ممكن تفشل.",
				Step:       "تاب «تنظيف»: اعمل فحصًا، راجع القائمة، وبعدين نفّذ. ولو لسه قليلة، تاب «المساحة» بيوريك أكبر المجلدات.",
				Confidence: "قاعدة ثابتة: أقل من " + ftoa(diskLowGB, 0) + " جيجابايت أو " + ftoa(diskLowPercent, 0) + "%", Tab: "clean",
			})
		}
	}

	// ٢) تحديثات ويندوز
	if !m.WUOK {
		out = append(out, advisorFinding{
			ID: "wu_unknown", Level: levelNone, Title: "تحديثات ويندوز",
			Found:      "مش قادر أقيس التحديثات المؤجلة (" + m.WUWhy + ").",
			Why:        "التحديثات المؤجلة أحيانًا سبب مشاكل الأداء والأمان، ومن غير الرقم مش هقدر أقول.",
			Step:       "تاب «التحديثات والفحص» وفيه زر فحص تحديثات ويندوز، أو جرّب بعد إعادة تشغيل.",
			Confidence: "لا يوجد حكم", Unknown: true, Tab: "tools",
		})
	} else if m.WUPending > 0 {
		out = append(out, advisorFinding{
			ID: "wu_pending", Level: levelMedium, Title: "تحديثات ويندوز مؤجلة",
			Found:      "عدد التحديثات المؤجلة: " + strconv.Itoa(m.WUPending) + ".",
			Why:        "التحديثات المؤجلة بتحجز مساحة، وأحيانًا بتصلّح مشاكل أداء وأمان. والجهاز ممكن يبطأ وهو بيحاول تنزّلها في الخلفية.",
			Step:       "افتح تاب «التحديثات والفحص»، شغّل فحص التحديثات، وراجعها بنفسك قبل التثبيت. البرنامج مش بيثبّت تحديثات من نفسه.",
			Confidence: "قاعدة ثابتة: وجود تحديث مؤجل واحد أو أكثر", Tab: "tools",
		})
	}

	// ٣) تعريف كرت الشاشة
	if !m.GPUOK {
		out = append(out, advisorFinding{
			ID: "gpu_unknown", Level: levelNone, Title: "كرت الشاشة",
			Found:      "مش قادر أقرا بيانات كرت الشاشة (" + m.GPUWhy + ").",
			Why:        "تعريف قديم لكرت الشاشة سبب شائع لتقطيع الصورة والبطء في البرامج الثقيلة.",
			Step:       "تاب «التحديثات والفحص» فيه زر فحص النظام، وشوف اسم الكرت وتاريخ التعريف.",
			Confidence: "لا يوجد حكم", Unknown: true, Tab: "tools",
		})
	} else if d, ok := driverDateOf(m.DriverDate); ok {
		age := now.Sub(d).Hours() / 24 / 30.4
		if age >= driverOldMonths {
			out = append(out, advisorFinding{
				ID: "gpu_driver_old", Level: levelLow, Title: "تعريف كرت الشاشة قديم",
				Found:      "الكرت: " + m.GPUName + "، تاريخ التعريف: " + d.Format("2006-01-02") + " (أقدم من " + ftoa(driverOldMonths, 0) + " شهرًا).",
				Why:        "التعريف القديم ممكن يسبب تقطيع الصورة أو بطء في الفيديو والألعاب، وأحيانًا مشاكل في النوم والاستيقاظ.",
				Step:       "نزّل التعريف من موقع الشركة المصنّعة للكرت (Intel أو AMD أو NVIDIA) وثبّته بنفسك. البرنامج مش بينزّل تعريفات.",
				Confidence: "قاعدة ثابتة: تاريخ التعريف أقدم من " + ftoa(driverOldMonths, 0) + " شهرًا",
			})
		}
	}

	// ٤) بيئة الفحص نفسها
	if m.EnvOK {
		if v, ok := psVersionOf(m.PSVersion); ok && v < minPSVersion {
			out = append(out, advisorFinding{
				ID: "ps_old", Level: levelLow, Title: "إصدار PowerShell قديم",
				Found:      "إصدار PowerShell: " + m.PSVersion + ".",
				Why:        "بعض الفحوصات بتعتمد على أوامر مش موجودة في الإصدارات القديمة، فبتطلع «مش قادر أقيس» من غير سبب حقيقي في الجهاز.",
				Step:       "حدّث ويندوز (تاب «التحديثات والفحص»)؛ تحديثات ويندوز بترفع إصدار PowerShell معاها.",
				Confidence: "قاعدة ثابتة: أقل من " + ftoa(minPSVersion, 1), Tab: "tools",
			})
		}
		if m.Admin {
			out = append(out, advisorFinding{
				ID: "running_admin", Level: levelLow, Title: "البرنامج يعمل كمسؤول",
				Found:      "البرنامج شغال بصلاحية مسؤول.",
				Why:        "في الوضع ده التحديث الذاتي مرفوض عندنا، وأي برنامج بيشتغل بصلاحية مسؤول بيبقى أخطر لو حصل خطأ.",
				Step:       "اقفل البرنامج وافتحه عاديًا (من غير «تشغيل كمسؤول»)، إلا لو محتاج صلاحية مسؤول لخطوة معينة.",
				Confidence: "قاعدة ثابتة: علامة المسؤول ظاهرة",
			})
		}
	} else {
		out = append(out, advisorFinding{
			ID: "env_unknown", Level: levelNone, Title: "بيئة الفحص",
			Found:      "مش قادر أقرا بيئة النظام (" + m.EnvWhy + ").",
			Why:        "من غير بيانات النظام مش هقدر أقول إصدار ويندوز ولا PowerShell ولا إن كان البرنامج شغال كمسؤول.",
			Step:       "اتأكد إن PowerShell شغال على الجهاز، وبعدين اضغط «افحص واقترح» تاني.",
			Confidence: "لا يوجد حكم", Unknown: true,
		})
	}

	rankFindings(out, learned)
	return out
}

var levelWeight = map[string]int{levelHigh: 0, levelMedium: 1, levelLow: 2, levelNone: 3}

// rankFindings: الأخطر الأول، وبعدين اللي المستخدم قبل اقتراحاته قبل كده.
func rankFindings(f []advisorFinding, learned map[string]int) {
	sort.SliceStable(f, func(i, j int) bool {
		wi, wj := levelWeight[f[i].Level], levelWeight[f[j].Level]
		if wi != wj {
			return wi < wj
		}
		return learned[f[i].ID] > learned[f[j].ID]
	})
}

func ftoa(v float64, dec int) string {
	return strconv.FormatFloat(v, 'f', dec, 64)
}

// ——— تعلّم محلي: عدّاد بسيط لاقتراحات قبلها المستخدم ———

var advisorMu sync.Mutex

var reAdvisorID = regexp.MustCompile(`^[a-z_]{3,40}$`)

func advisorStatsPath() string { return filepath.Join(dataDirPath(), "advisor.json") }

func readAdvisorStats() map[string]int {
	out := map[string]int{}
	b, err := os.ReadFile(advisorStatsPath())
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func bumpAdvisorStat(id string) {
	if id == "" {
		return
	}
	advisorMu.Lock()
	defer advisorMu.Unlock()
	st := readAdvisorStats()
	st[id]++
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(advisorStatsPath(), b, 0o600)
}

// ——— المسار ———

func registerAdvisor(mux *http.ServeMux) {
	mux.HandleFunc("/api/advisor/run", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		learned := readAdvisorStats()
		m := collectAdvisorMetrics()
		f := advisorFindings(m, time.Now(), learned)
		logEv("advisor-run", map[string]any{"findings": len(f)})
		js(w, map[string]any{
			"ok":       true,
			"at":       time.Now().Format("2006-01-02 15:04"),
			"findings": f,
			"count":    len(f),
			"note":     "تحليل محلي بقواعد ثابتة في البرنامج: مفيش نموذج لغوي، ومفيش اتصال بالشبكة، ومفيش تنفيذ.",
		})
	}))

	// المستخدم بيقول إنه عمل الخطوة، فالعدّاد بيزيد — بيأثر على ترتيب الاقتراحات بس.
	mux.HandleFunc("/api/advisor/done", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&in); err != nil {
			jerr(w, http.StatusBadRequest, "الطلب غير مفهوم")
			return
		}
		if !reAdvisorID.MatchString(in.ID) {
			jerr(w, http.StatusBadRequest, "معرّف الاقتراح غير صالح")
			return
		}
		bumpAdvisorStat(in.ID)
		js(w, map[string]any{"ok": true})
	}))
}
