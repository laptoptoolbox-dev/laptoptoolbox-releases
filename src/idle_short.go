//go:build idleshort

package main

// 1.4.50: بناء اختبار حقيقي بثوابت وقت مضغوطة — الخروج بعد ٦ ثواني
// والإشعار بعد ٤، والفحص كل ثانية. البناء العادي مابيشوفش الملف ده.
//
// وكمان بيحاكي لوحة مفتوحة من غير لمس: بيضرب نفس النداءات الدورية اللي
// اللوحة بتضربها (قراءات + النبضة) كل ٣٠٠ مللي، ويسجّل عددها.

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func init() {
	idleExitAfter = 6 * time.Second
	idleNoticeAt = 4 * time.Second
	idleTickEvery = 1 * time.Second
	go simulateOpenPanel()
}

var periodicPanelCalls = []struct{ method, path string }{
	{"GET", "/api/channel/pending"},
	{"GET", "/api/r/state"},
	{"GET", "/api/channel"},
	{"GET", "/api/channel/grant"},
	{"GET", "/api/shell"},
	{"POST", "/api/ping"},
}

func simulateOpenPanel() {
	for i := 0; i < 200; i++ {
		if panelPort > 0 && token != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if panelPort <= 0 || token == "" {
		logEv("idle-sim-skip", map[string]any{"why": "البورت أو التوكن مش جاهز"})
		return
	}
	cl := &http.Client{Timeout: 2 * time.Second}
	n := 0
	for {
		for _, c := range periodicPanelCalls {
			req, err := http.NewRequest(c.method, fmt.Sprintf("http://127.0.0.1:%d%s", panelPort, c.path), strings.NewReader("{}"))
			if err != nil {
				continue
			}
			req.AddCookie(&http.Cookie{Name: "lc", Value: token})
			req.Header.Set("Content-Type", "application/json")
			if resp, err := cl.Do(req); err == nil {
				resp.Body.Close()
				n++
			}
		}
		logEv("idle-sim", map[string]any{"calls": n})
		time.Sleep(300 * time.Millisecond)
	}
}
