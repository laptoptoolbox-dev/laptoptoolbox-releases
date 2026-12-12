package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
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

// نقاط استبدال عشان الاختبار يقيس المسار الحقيقي من غير ما يفتح نوافذ.
var spawnDeElevated = relaunchDeElevated

// exitAfterClose: الخروج الفعلي بعد إغلاق ناجح. نقطة استبدال للاختبار.
var exitAfterClose = func() {
	rStop("close-and-update")
	os.Exit(0)
}
var closeUpdatePort = func() int { return panelPort }

func registerStartupHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/startup/status", guard(func(w http.ResponseWriter, r *http.Request) {
		exe, _ := os.Executable()
		got, ok := regReadRun()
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
		ok, why := registerStartupAndVerify(exe, regWriteRun, regReadRun)
		logEv("startup-register", map[string]any{"ok": ok})
		if !ok {
			js(w, map[string]any{"ok": false, "why": why, "av": avList()})
			return
		}
		js(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/close-and-update", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		if !elevBool() {
			js(w, map[string]any{"ok": false, "why": "النسخة دي مش مرفوعة، فالتحديث بيتم عادي: اضغط «ابحث عن تحديث» وبعدها «حمّل وثبّت»."})
			return
		}
		if busy, why := appBusy(); busy {
			js(w, map[string]any{"ok": false, "why": "مش هقفل دلوقتي: " + why + ". جرّب بعد ما يخلص."})
			return
		}
		exe, err := os.Executable()
		if err != nil {
			jerr(w, http.StatusInternalServerError, "مش قادر أعرف مسار البرنامج")
			return
		}
		prev := os.Getpid()
		// علامة التسليم: النسخة العادية بتقراها وتستنى القفل بدل ما تطلع
		// برسالة «البرنامج شغال كمسؤول بالفعل». explorer مابيوصلش أي أعلام.
		if werr := writeHandoff(prev, time.Now()); werr != nil {
			logEv("handoff-write-failed", nil)
		}
		err = handoffUpdate(handoffOps{
			spawn:     func() error { return spawnDeElevated(exe) },
			release:   releaseSingle,
			closePort: closePanelListener,
			waitNew: func() bool {
				return waitForNormalInstance(prev, 30, func() { time.Sleep(500 * time.Millisecond) })
			},
			reopen:  reopenPanelListener,
			acquire: func() { acquireSingle() },
		})
		if err != nil {
			logEv("close-and-update-failed", nil)
			js(w, map[string]any{"ok": false, "why": err.Error()})
			return
		}
		logEv("close-and-update", nil)
		js(w, map[string]any{"ok": true})
		exitFn := exitAfterClose
		go func() {
			time.Sleep(300 * time.Millisecond)
			exitFn()
		}()
	}))
	mux.HandleFunc("/api/elevate", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		if elevBool() {
			js(w, map[string]any{"ok": true, "already": true})
			return
		}
		logEv("elevate-request", nil)
		if err := elevateSelf(); err != nil {
			js(w, map[string]any{"ok": false, "why": err.Error()})
			return
		}
		js(w, map[string]any{"ok": true})
	}))
}
