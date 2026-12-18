package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 1.4.36: مين ماسك البورت فعلًا؟
//
// اللي حصل على جهاز سبكي: النسخة الشغالة (13656) كانت ماسكة 8099، والنسخ
// الجديدة كانت بتفشل تحجز البورت، وطلب الاستلام (/api/reopen) كان بيرجع فاشل
// من غير أي أثر في السجل — يعني النسخة القديمة ما اتوصلش لها أصلًا (ملف
// instance.json ضايع أو سري قديم). والنتيجة رسالة «البورت مشغول من برنامج
// تاني» وهي بتتهم برنامج غلط: اللي ماسكه هو البرنامج نفسه.
//
// الحل: بنسأل ويندوز مين ماسك البورت بالرقم، وبنشوف اسم العملية. لو هي نسخة
// من برنامجنا، بنقفلها وناخد البورت — من غير ما نعتمد على ملف أو سر. ولو
// برنامج تاني، بنسيب البورت وبناخد بورت فاضي (البورت بقى ديناميكي).

// parseNetstatPID: بيقرا مخرج `netstat -ano` ويرجّع رقم العملية اللي ماسكة
// البورت على 127.0.0.1. صفر معناها مفيش حد.
func parseNetstatPID(out string, port int) int {
	suffix := ":" + strconv.Itoa(port)
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) < 5 {
			continue
		}
		if !strings.HasPrefix(f[1], "127.0.0.1") && !strings.HasPrefix(f[1], "0.0.0.0") {
			continue
		}
		if !strings.HasSuffix(f[1], suffix) {
			continue
		}
		state := strings.ToUpper(f[3])
		if state != "LISTENING" && state != "LISTEN" {
			continue
		}
		if pid, err := strconv.Atoi(f[len(f)-1]); err == nil && pid > 0 {
			return pid
		}
	}
	return 0
}

// parseTasklistImage: بيقرا مخرج `tasklist /FO CSV /NH` ويرجّع اسم الملف
// التنفيذي لأول عملية في المخرج.
func parseTasklistImage(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i := strings.Index(line, `","`); i > 0 {
			name := strings.TrimPrefix(line, `"`)
			if j := strings.Index(name, `","`); j > 0 {
				return name[:j]
			}
		}
	}
	return ""
}

// portHolder: رقم العملية واسمها للي ماسك البورت. صفر معناها مش عارفين.
// نقاط استبدال للاختبار: الاختبار بيمسك بورت بنفسه وممنوع أي قتل حقيقي.
var (
	portHolderFn = portHolder
	killPIDFn    = killPID
)

func portHolder(port int) (int, string) {
	c := exec.Command("netstat", "-ano", "-p", "tcp")
	hideWindow(c)
	out, err := c.Output()
	if err != nil {
		return 0, ""
	}
	pid := parseNetstatPID(string(out), port)
	if pid <= 0 {
		return 0, ""
	}
	return pid, processImageName(pid)
}

func processImageName(pid int) string {
	c := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/FO", "CSV", "/NH")
	hideWindow(c)
	out, err := c.Output()
	if err != nil {
		return ""
	}
	return parseTasklistImage(string(out))
}

// selfImageName: اسم ملفنا التنفيذي، للمقارنة مع اللي ماسك البورت.
func selfImageName() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Base(exe)
}

// holderIsOurs: اللي ماسك البورت نسخة من نفس البرنامج؟
func holderIsOurs(image string) bool {
	if image == "" {
		return false
	}
	me := selfImageName()
	if me == "" {
		return false
	}
	return strings.EqualFold(image, me)
}

// takeOverPortFromOurs: لو اللي ماسك البورت نسخة من برنامجنا، بنقفلها ونستنى
// البورت يتحرر. بيرجّع true لو البورت بقى فاضي (أو اللي ماسكه مش بتاعنا).
// ممنوع نقتل نفسنا: العملية اللي بتسأل عمرها ما بتقتل نفسها.
func takeOverPortFromOurs(port int, kill func(int) error, free func(int) bool) bool {
	pid, image := portHolderFn(port)
	if pid <= 0 {
		return true
	}
	if pid == os.Getpid() {
		return false
	}
	if !holderIsOurs(image) {
		// برنامج تاني: البورت بتاعه، وإحنا هناخد بورت تاني.
		logEv("port-held-by-other", map[string]any{"port": port, "pid": pid, "image": image})
		return true
	}
	logEv("port-held-by-ours", map[string]any{"port": port, "pid": pid})
	if kill != nil {
		if err := kill(pid); err != nil {
			logEv("port-kill-failed", map[string]any{"pid": pid, "why": firstN(err.Error(), 200)})
			return false
		}
	}
	for i := 0; i < 20; i++ {
		if free == nil || free(port) {
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
	return false
}

// killPID: إنهاء عملية بالرقم — نفس اللي بيعمله المستخدم من إدارة المهام،
// بس من جوه البرنامج.
func killPID(pid int) error {
	c := exec.Command("taskkill", "/F", "/PID", strconv.Itoa(pid))
	hideWindow(c)
	return c.Run()
}

// portFree: البورت بيقبل حجز دلوقتي؟
func portFree(port int) bool {
	ln, _, err := bindLocal(port)
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}
