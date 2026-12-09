package main

// نسخة واحدة بس من البرنامج: لو فيه نسخة شغالة، النسخة الجديدة بتطلب منها تفتح اللوحة
// بتوكن جديد وتخرج. كده لو المستخدم قفل تاب اللوحة، يقدر يرجّعها بتشغيل البرنامج تاني
// من غير Task Manager. الطلب بيروح على 127.0.0.1 بس، ومحمي بسر في ملف صلاحياته للمالك.

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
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
	Port   int    `json:"port"`
	Secret string `json:"secret"`
}

func writeInstance(port int) {
	if instSecret == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err == nil {
			instSecret = fmt.Sprintf("%x", b)
		}
	}
	b, err := json.Marshal(instInfo{Port: port, Secret: instSecret})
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

// reopenRunningInstance: لو فيه نسخة شغالة، بنطلب منها تفتح اللوحة. true = اتعمل، اقفل النسخة دي.
func reopenRunningInstance() bool {
	in := readInstance()
	if in == nil || in.Port <= 0 || in.Secret == "" {
		return false
	}
	c := &http.Client{Timeout: 3 * time.Second}
	body := strings.NewReader(fmt.Sprintf(`{"secret":%q}`, in.Secret))
	resp, err := c.Post(fmt.Sprintf("http://127.0.0.1:%d/api/reopen", in.Port), "application/json", body)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// registerReopen: فتح اللوحة من جديد بتوكن جديد — من اللوحة نفسها (كوكي) أو من نسخة تانية (سر الملف).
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
		openWindow(fmt.Sprintf("http://127.0.0.1:%d/t/%s", panelPort, newTicket()))
		logEv("panel-reopen", nil)
		js(w, map[string]any{"ok": true})
	})
}
