package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// اسم القيمة اللي بنكتبها في Run. ثابت عشان نقدر نتأكد إن الكتابة وقعت فعلًا.
const runValueName = "LaptopToolbox"

// avList: أسماء برامج الحماية الظاهرة على الجهاز، عشان الرسالة تقول للمستخدم
// يعمل استثناء لمين بالاسم، مش «برنامج حماية» بشكل مبهم.
func avList() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	ps := `$ErrorActionPreference='SilentlyContinue'; try { @(Get-CimInstance -Namespace root/SecurityCenter2 -ClassName AntiVirusProduct | Select-Object -ExpandProperty displayName) | ConvertTo-Json -Compress } catch { '' }`
	c := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	hideWindow(c)
	out, err := c.Output()
	if err != nil {
		return nil
	}
	var names []string
	if json.Unmarshal(out, &names) != nil {
		var one string
		if json.Unmarshal(out, &one) == nil && one != "" {
			names = []string{one}
		}
	}
	res := []string{}
	for _, n := range names {
		if s := strings.TrimSpace(n); s != "" {
			res = append(res, s)
		}
	}
	return res
}

// startupBlockedMsg: الرسالة اللي بتظهر لما الكتابة في Runkey ما تثبتش.
func startupBlockedMsg(avs []string) string {
	who := "برنامج حماية على الجهاز"
	if len(avs) > 0 {
		who = strings.Join(avs, " و")
	}
	return "جرّبت أسجّل البرنامج مع بدء ويندوز، وبعد الكتابة رجعت أقرأ مفتاح التشغيل فلقيت القيمة مش موجودة.\n\n" +
		"السبب الأقرب: " + who + " بيمنع تعديل بنود بدء التشغيل.\n\n" +
		"اللي تعمله: افتح " + who + "، ودوّر على «الحماية من تعديل بدء التشغيل» أو «Startup protection»، واعمل استثناء لـ LaptopToolbox.exe، وبعدها اضغط الزر تاني.\n\n" +
		"ولو مش عايز تعمل استثناء: البرنامج شغال عادي، بس هتفتحه بإيدك كل مرة."
}

// registerStartupAndVerify: بيكتب القيمة، وبعدها بيقرأها تاني — مفيش افتراض
// إن الكتابة نجحت لمجرد إن الأمر رجع صفر.
func registerStartupAndVerify(exe string, write func(string) error, read func() (string, bool)) (bool, string) {
	if err := write(exe); err != nil {
		return false, startupBlockedMsg(avList())
	}
	got, ok := read()
	if !ok || !strings.EqualFold(strings.Trim(strings.TrimSpace(got), `"`), strings.TrimSpace(exe)) {
		return false, startupBlockedMsg(avList())
	}
	return true, ""
}

func regWriteRun(exe string) error {
	c := exec.Command("reg", "add", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", runValueName, "/t", "REG_SZ", "/d", exe, "/f")
	hideWindow(c)
	return c.Run()
}

// runDeleteAndVerify: بيشيل قيمة Run القديمة وبعدين بيقراها تاني. مفيش حذف
// «مفترض»: لو القيمة لسه موجودة بعد الحذف، ده خطأ بيتقال للمستخدم.
func runDeleteAndVerify() error {
	c := exec.Command("reg", "delete", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", runValueName, "/f")
	hideWindow(c)
	out, derr := c.CombinedOutput()
	if _, still := regReadRun(); !still {
		// اتشالت (أو ما كانتش موجودة أصلًا) — ده المطلوب.
		logEv("run-key-gone", map[string]any{"out": firstN(strings.TrimSpace(string(out)), 120)})
		return nil
	}
	why := strings.TrimSpace(string(out))
	if derr != nil && why == "" {
		why = derr.Error()
	}
	logEv("run-key-still-there", map[string]any{"why": firstN(why, 200)})
	return errors.New("قيمة التشغيل القديمة في الريجستري لسه موجودة، والتشغيل التلقائي مش هيتظبط صح")
}

func regReadRun() (string, bool) {
	c := exec.Command("reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", runValueName)
	hideWindow(c)
	out, err := c.Output()
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) >= 3 && strings.EqualFold(f[0], runValueName) {
			return strings.Join(f[2:], " "), true
		}
	}
	return "", false
}

// 1.4.32: البرنامج بقى بيفتح مسؤول دايمًا (مانيفست requireAdministrator)، فمفتاح
// Run مش كفاية: تشغيل من Run بيطلب موافقة UAC في وش المستخدم كل مرة عند بدء
// ويندوز، وساعات ويندوز بيرفضه. البديل الصح: مهمة مجدولة بأعلى صلاحية بتشتغل
// عند الدخول من غير سؤال.
const taskName = "LaptopToolbox"

func taskWrite(exe string) error {
	// لو فيه مفتاح Run قديم من نسخة أقدم، بنشيله — مصدرين لتشغيل واحد بلبلة.
	// 1.4.32: بنتأكد إنه اتشال فعلًا، مش بنفترض. الحذف بيتقرا تاني، ونتيجته
	// بتتسجل؛ ولو القيمة لسه موجودة بنرجّع خطأ بدل ما نسيب مصدرين.
	if err := runDeleteAndVerify(); err != nil {
		return err
	}
	c := exec.Command("schtasks", "/Create", "/F", "/TN", taskName, "/SC", "ONLOGON", "/RL", "HIGHEST", "/TR", `"`+exe+`"`)
	hideWindow(c)
	out, err := c.CombinedOutput()
	if err != nil {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return nil
}

func taskRead() (string, bool) {
	c := exec.Command("schtasks", "/Query", "/TN", taskName, "/FO", "LIST", "/V")
	hideWindow(c)
	out, err := c.Output()
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(out), "\n") {
		l := strings.TrimSpace(line)
		// الأسماء محلية (Task To Run / المهمة المطلوب تشغيلها)، فبنقبل أي سطر
		// فيه مسار exe للبرنامج.
		if i := strings.Index(l, ":"); i > 0 && strings.Contains(l, "LaptopToolbox.exe") {
			return strings.TrimSpace(strings.Trim(l[i+1:], ` "`)), true
		}
	}
	return "", false
}

func registerStartupHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/startup/status", guard(func(w http.ResponseWriter, r *http.Request) {
		exe, _ := os.Executable()
		got, ok := taskRead()
		js(w, map[string]any{"ok": true, "registered": ok && strings.EqualFold(strings.Trim(strings.TrimSpace(got), `"`), exe), "av": avList()})
	}))
	mux.HandleFunc("/api/startup/register", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		exe, err := os.Executable()
		if err != nil {
			jerr(w, http.StatusInternalServerError, "مش قادر أعرف مسار البرنامج")
			return
		}
		ok, why := registerStartupAndVerify(exe, taskWrite, taskRead)
		logEv("startup-register", map[string]any{"ok": ok})
		if !ok {
			js(w, map[string]any{"ok": false, "why": why, "av": avList()})
			return
		}
		js(w, map[string]any{"ok": true})
	}))
	// 1.4.32: البرنامج بيفتح مسؤول من أول لحظة (requireAdministrator مدمج في
	// الـexe). مفيش نسخة عادية ترفع نفسها، ومفيش فتح نسخة تانية: أي نسخة تانية
	// بتلاقي القفل ماسك وبتقفل. النداء القديم هنا كان بيفتح نسخة مرفوعة تقفل
	// بصمت — عشان كده بقى يرد بسبب واضح ومش بيفتح أي حاجة.
	mux.HandleFunc("/api/elevate", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		logEv("elevate-request-noop", map[string]any{"elevated": elevBool()})
		js(w, map[string]any{"ok": false, "already": elevBool(), "noSpawn": true,
			"why": "البرنامج بيفتح مسؤول من أول ما تشغّله، فمفيش حاجة تترفع. اقفل البرنامج وافتحه تاني لو الصلاحية مش ظاهرة."})
	}))
}
