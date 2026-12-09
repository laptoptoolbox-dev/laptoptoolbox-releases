package main

// وضع التشخيص: بيشغّل الفحوصات بالترتيب، بيسجل لكل واحد نتيجته وسببه ووقته،
// وبيطلّع ملف نصي واحد. قراءة بس — مفيش أي تغيير على الجهاز.
// مفيش بيانات شخصية: المسارات اللي فيها اسم المستخدم واسم الجهاز والعناوين بتتاخد بالعلامة <...>.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

type diagStep struct {
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Why   string `json:"why"`
	Ms    int64  `json:"ms"`
	Value string `json:"value"`
}

type diagEnvInfo struct {
	App     string `json:"app"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	PS      string `json:"ps"`
	Win     string `json:"win"`
	Winget  string `json:"winget"`
	Admin   string `json:"admin"`
	Machine string `json:"machine"`
}

type diagReport struct {
	At      string      `json:"at"`
	Env     diagEnvInfo `json:"env"`
	Steps   []diagStep  `json:"steps"`
	Summary string      `json:"summary"`
	Path    string      `json:"path"`
}

var (
	reWinUser  = regexp.MustCompile(`(?i)([A-Za-z]:\\+Users\\+)[^\\\s"']+`)
	reUnixHome = regexp.MustCompile(`(?:/home/|/Users/)[^/\s"']+`)
	reIPv4     = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}\b`)
	reEmailish = regexp.MustCompile(`\b[\w.+-]+@[\w-]+\.[\w.]+\b`)
)

// redact بيشيل اسم المستخدم واسم الجهاز والعناوين من أي نص قبل ما يتكتب في تقرير.
func redact(s string) string {
	if s == "" {
		return ""
	}
	out := reWinUser.ReplaceAllString(s, `${1}<مستخدم>`)
	out = reUnixHome.ReplaceAllString(out, `<مستخدم>`)
	out = reIPv4.ReplaceAllString(out, `<عنوان>`)
	out = reEmailish.ReplaceAllString(out, `<بريد>`)
	if h, err := os.Hostname(); err == nil && len(strings.TrimSpace(h)) > 1 {
		// حدود الكلمة، عشان اسم جهاز قصير ما يلخبطش نص تاني
		re := regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(h) + `([^\p{L}\p{N}]|$)`)
		out = re.ReplaceAllString(out, "${1}<جهاز>${2}")
	}
	for _, env := range []string{"USERPROFILE", "USERNAME", "HOME", "USER"} {
		if v := strings.TrimSpace(os.Getenv(env)); len(v) > 1 {
			out = strings.ReplaceAll(out, v, "<مستخدم>")
			// آخر جزء من المسار هو اسم المستخدم عادة
			if i := strings.LastIndexAny(v, `\/`); i >= 0 && i < len(v)-1 {
				out = strings.ReplaceAll(out, v[i+1:], "<مستخدم>")
			}
		}
	}
	return out
}

func clip(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r", ""))
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func step(name string, run func() (string, bool, string)) diagStep {
	t0 := time.Now()
	v, ok, why := run()
	st := diagStep{Name: name, OK: ok, Ms: time.Since(t0).Milliseconds(), Value: redact(clip(v, 300))}
	if !ok {
		st.Why = redact(clip(why, 300))
		if st.Why == "" {
			st.Why = "أرجع الفاحص نتيجة فارغة دون سبب، وهذا عيب في البرنامج"
		}
	}
	return st
}

// runDiag بيشغّل كل الفحوصات. أي فحص بيفشل بيسجل سببه، ومفيش فحص بيوقف اللي بعده.
func runDiag() diagReport {
	rep := diagReport{At: time.Now().Format("2006-01-02 15:04")}
	rep.Env = diagEnvInfo{App: version, OS: runtime.GOOS, Arch: runtime.GOARCH}

	envStep := step("بيئة التشغيل (PowerShell وويندوز)", func() (string, bool, string) {
		out, ok, why := runPS2Why("selfdiag", "", 45*time.Second)
		if !ok {
			return "", false, why
		}
		var e struct {
			PS     string `json:"PS"`
			OS     string `json:"OS"`
			Build  string `json:"Build"`
			Winget bool   `json:"Winget"`
			Admin  bool   `json:"Admin"`
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &e); err != nil {
			return "", false, "رد PowerShell ليس JSON مفهومًا: " + clip(out, 120)
		}
		rep.Env.PS = e.PS
		rep.Env.Win = strings.TrimSpace(e.OS + " (بناء " + e.Build + ")")
		if e.Admin {
			rep.Env.Admin = "مدير (Administrator)"
		} else {
			rep.Env.Admin = "مستخدم عادي"
		}
		if e.Winget {
			rep.Env.Winget = "موجود"
		} else {
			rep.Env.Winget = "غير موجود"
		}
		return "PowerShell " + e.PS + "، " + rep.Env.Win + "، winget " + rep.Env.Winget, true, ""
	})

	rep.Steps = []diagStep{
		envStep,
		step("معلومات النظام (إصدار ويندوز ودعم العزل)", func() (string, bool, string) {
			out, ok, why := runPS2Why("system", "", 90*time.Second)
			if !ok {
				return "", false, why
			}
			var s struct {
				Caption string `json:"Caption"`
				Build   string `json:"Build"`
				Winget  bool   `json:"Winget"`
			}
			if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &s); err != nil {
				return "", false, "رد غير مفهوم: " + clip(out, 120)
			}
			return s.Caption + "، بناء " + s.Build, true, ""
		}),
		step("كرت الشاشة", func() (string, bool, string) {
			out, ok, why := runPS2Why("gpu", "", 60*time.Second)
			if !ok {
				return "", false, why
			}
			return clip(out, 200), true, ""
		}),
		step("المساحة الحرة", func() (string, bool, string) {
			root := "/"
			if runtime.GOOS == "windows" {
				root = `C:\`
			}
			free, total, ok := freeBytes(root)
			if !ok {
				return "", false, "لم يُرجع النظام أرقام المساحة"
			}
			return fmt.Sprintf("الفارغ %.1f جيجابايت من %.1f", float64(free)/(1<<30), float64(total)/(1<<30)), true, ""
		}),
		step("تحديثات ويندوز", func() (string, bool, string) {
			out, ok, why := runPS2Why("wu", "", 180*time.Second)
			if !ok {
				return "", false, why
			}
			n := 0
			var arr []map[string]any
			if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &arr); err == nil {
				n = len(arr)
			}
			return fmt.Sprintf("ناقص %d تحديث", n), true, ""
		}),
		step("winget", func() (string, bool, string) {
			out, ok, why := runPS2Why("winget", "", 60*time.Second)
			if !ok {
				return "", false, why
			}
			return "يعمل، أول سطر: " + clip(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0], 120), true, ""
		}),
		step("التحكم من الهاتف (حالة الجلسة)", func() (string, bool, string) {
			if remoteBusy() {
				return "هناك جلسة جارية الآن", true, ""
			}
			return "لا توجد جلسة", true, ""
		}),
	}

	okCount := 0
	for _, s := range rep.Steps {
		if s.OK {
			okCount++
		}
	}
	rep.Summary = fmt.Sprintf("نجح %d من %d فحص", okCount, len(rep.Steps))
	rep.Path = writeDiagFile(rep)
	saveDiagLast(rep)
	lastDiagText.Store(diagText(rep))
	return rep
}

func diagText(rep diagReport) string {
	var b strings.Builder
	b.WriteString("تشخيص أدوات اللابتوب\n")
	b.WriteString("التاريخ: " + rep.At + "\n")
	b.WriteString("إصدار البرنامج: " + rep.Env.App + "\n")
	b.WriteString("نظام التشغيل اللي البرنامج شايفه: " + rep.Env.OS + " (" + rep.Env.Arch + ")\n\n")
	b.WriteString("— البيئة —\n")
	b.WriteString("PowerShell: " + orDash(rep.Env.PS) + "\n")
	b.WriteString("ويندوز: " + orDash(rep.Env.Win) + "\n")
	b.WriteString("winget: " + orDash(rep.Env.Winget) + "\n")
	b.WriteString("صلاحيات المستخدم: " + orDash(rep.Env.Admin) + "\n\n")
	b.WriteString("— الفحوصات —\n")
	for i, s := range rep.Steps {
		line := fmt.Sprintf("%d. %s: ", i+1, s.Name)
		if s.OK {
			line += fmt.Sprintf("نجح في %d مللي ثانية", s.Ms)
			if s.Value != "" {
				line += " — " + s.Value
			}
		} else {
			line += fmt.Sprintf("فشل في %d مللي ثانية، السبب: %s", s.Ms, s.Why)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n— الخلاصة —\n" + rep.Summary + "\n")
	b.WriteString("\nهذا الفحص لم يغيّر شيئًا على الجهاز غير ملف التقرير هذا في مجلد البرنامج.\n")
	b.WriteString("فحص تحديثات ويندوز يسأل خدمة ويندوز نفسها (Windows Update) عبر الإنترنت، والبرنامج لا يرسل شيئًا عنك.\n")
	return b.String()
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "غير معروف"
	}
	return s
}

func diagDir() string { return filepath.Join(dataDirPath(), "reports") }

func writeDiagFile(rep diagReport) string {
	if err := os.MkdirAll(diagDir(), 0o700); err != nil {
		return ""
	}
	name := "diag-" + time.Now().Format("2006-01-02-1504") + ".txt"
	p := filepath.Join(diagDir(), name)
	if err := os.WriteFile(p, []byte(diagText(rep)), 0o600); err != nil {
		return ""
	}
	return p
}

func diagLastPath() string { return filepath.Join(dataDirPath(), "diag-last.json") }

// lastDiagText: آخر تقرير تشخيص في الذاكرة. زرار الإرسال بيبعت ده،
// مش محتوى أي ملف بياخد مساره من ملف تاني.
var lastDiagText atomic.Value

func saveDiagLast(rep diagReport) {
	b, err := json.Marshal(map[string]any{"at": rep.At, "summary": rep.Summary, "path": rep.Path})
	if err != nil {
		return
	}
	_ = os.WriteFile(diagLastPath(), b, 0o600)
}

func loadDiagLast() map[string]any {
	b, err := os.ReadFile(diagLastPath())
	if err != nil {
		return map[string]any{}
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return map[string]any{}
	}
	return m
}

func registerDiag(mux *http.ServeMux) {
	mux.HandleFunc("/api/diag/run", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		rep := runDiag()
		js(w, map[string]any{"ok": true, "summary": rep.Summary, "path": rep.Path, "at": rep.At,
			"steps": rep.Steps, "text": diagText(rep)})
	}))
	mux.HandleFunc("/api/diag/last", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, loadDiagLast())
	}))
	// زرار «ابعت التشخيص لأنيس»: نفس تقسيم رسالة التقرير العادي.
	mux.HandleFunc("/api/diag/share", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		text, _ := lastDiagText.Load().(string)
		if strings.TrimSpace(text) == "" {
			rep := runDiag()
			text = diagText(rep)
			lastDiagText.Store(text)
		}
		parts := splitForWA(text, waPartLimit)
		out := make([]map[string]any, 0, len(parts))
		for i, part := range parts {
			out = append(out, map[string]any{"n": i + 1, "total": len(parts), "url": waURL(part), "chars": len(part), "text": part})
		}
		js(w, map[string]any{"ok": true, "parts": out, "text": text})
	}))
}
