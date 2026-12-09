package main

// نسخة واحدة بس من البرنامج: لو فيه نسخة شغالة، النسخة الجديدة بتطلب منها تفتح اللوحة
// بتوكن جديد وتخرج. كده لو المستخدم قفل تاب اللوحة، يقدر يرجّعها بتشغيل البرنامج تاني
// من غير Task Manager. الطلب بيروح على 127.0.0.1 بس، ومحمي بسر في ملف صلاحياته للمالك.

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	panelPort  int
	instSecret string
)

func instPath() string { return filepath.Join(dataDirPath(), "instance.json") }

type instInfo struct {
	Port     int    `json:"port"`
	Secret   string `json:"secret"`
	Pid      int    `json:"pid"`
	Exe      string `json:"exe"`
	Elevated bool   `json:"elevated"`
}

func writeInstance(port int) {
	if instSecret == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err == nil {
			instSecret = fmt.Sprintf("%x", b)
		}
	}
	exe, _ := os.Executable()
	b, err := json.Marshal(instInfo{Port: port, Secret: instSecret, Pid: os.Getpid(), Exe: exe, Elevated: isElevated()})
	if err != nil {
		return
	}
	tmp := instPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	os.Rename(tmp, instPath())
}

func readInstance() *instInfo {
	b, err := os.ReadFile(instPath())
	if err != nil {
		return nil
	}
	var in instInfo
	if json.Unmarshal(b, &in) != nil {
		return nil
	}
	return &in
}

func hasPortArg(args []string) bool {
	for _, a := range args {
		if a == "--port" {
			return true
		}
	}
	return false
}

// reopenRunningInstance: لو فيه نسخة شغالة، بنطلب منها تفتح اللوحة.
// ok=true يعني النسخة دي فتحت تابها. ver هي نسختها لو قالتها؛ فاضية معناها
// نسخة أقدم من اللي بتضيف الترقيم في الرد — وساعتها مالناش حق نسيب الجهاز لها في صمت.
func reopenRunningInstance() (ok bool, ver string, elevated bool) {
	in := readInstance()
	if in == nil || in.Port <= 0 || in.Secret == "" {
		return false, "", false
	}
	c := &http.Client{Timeout: 3 * time.Second}
	body := strings.NewReader(fmt.Sprintf(`{"secret":%q}`, in.Secret))
	resp, err := c.Post(fmt.Sprintf("http://127.0.0.1:%d/api/reopen", in.Port), "application/json", body)
	if err != nil {
		return false, "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, "", false
	}
	var r struct {
		Version  string
		Elevated bool
		Pid      int
		Exe      string
	}
	json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&r)
	if !responderMatches(*in, r.Pid, r.Exe, procAlive) {
		logEv("reopen-foreign-responder", map[string]any{"pid": r.Pid})
		return false, "", false // اللي رد مش نسختنا — نتعامل معاه كإن محدش رد
	}
	return true, strings.TrimSpace(r.Version), r.Elevated
}

// registerReopen: فتح اللوحة من جديد بتوكن جديد — من اللوحة نفسها (كوكي) أو من نسخة تانية (سر الملف).
// responderMatches: إثبات إن اللي رد على البورت هو نفس العملية اللي كتبت ملف
// النسخة الشغالة (pid موجود وحي، ومسار الملف التنفيذي مطابق).
func responderMatches(want instInfo, pid int, exe string, alive func(int) bool) bool {
	if pid <= 0 || pid != want.Pid || !alive(pid) {
		return false
	}
	if want.Exe != "" && exe != "" && !strings.EqualFold(filepath.Clean(exe), filepath.Clean(want.Exe)) {
		return false
	}
	return true
}

func registerReopen(mux *http.ServeMux) {
	mux.HandleFunc("/api/reopen", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || !isLoopback(r) {
			jerr(w, http.StatusForbidden, "الطلب مرفوض: مش من الجهاز نفسه")
			return
		}
		authed := false
		if c, err := r.Cookie("lc"); err == nil && c.Value == token {
			authed = true
		}
		if !authed {
			var in struct{ Secret string }
			json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&in)
			if in.Secret != "" && in.Secret == instSecret {
				authed = true
			}
		}
		if !authed {
			jerr(w, http.StatusForbidden, "الطلب مرفوض: مش من الجهاز نفسه")
			return
		}
		if !openPanel(fmt.Sprintf("http://127.0.0.1:%d/t/%s", panelPort, newTicket())) {
			logEv("panel-open-failed", map[string]any{"port": panelPort})
			js(w, map[string]any{"ok": false, "why": "مش قادر أفتح نافذة المتصفح", "port": panelPort})
			return
		}
		logEv("panel-reopen", nil)
		exe, _ := os.Executable()
		el, known, why := elevState()
		js(w, map[string]any{"ok": true, "version": version, "elevated": el,
			"elevKnown": known, "elevWhy": why, "pid": os.Getpid(), "exe": exe})
	})
}
