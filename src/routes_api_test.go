package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// كل مسارات الـAPI. الاختبار ده بيمشي على كل مسار وبكل ميثود ويتأكد إن الرد
// JSON سليم ومفيهوش panic ولا اتصال مقطوع — ده اللي المستخدم شافه «حدثت مشكلة».
var apiRoutes = []string{
	"/",
	"/api/actions",
	"/api/ai",
	"/api/advisor/done",
	"/api/advisor/run",
	"/api/channel",
	"/api/channel/decide",
	"/api/channel/pending",
	"/api/channel/toggle",
	"/api/clean/run",
	"/api/clean/scan",
	"/api/diag",
	"/api/diag/last",
	"/api/diag/run",
	"/api/diag/share",
	"/api/filecheck",
	"/api/install/check",
	"/api/install/iso",
	"/api/install/openpage",
	"/api/install/tool",
	"/api/install/toolstatus",
	"/api/log",
	"/api/log/clear",
	"/api/ping",
	"/api/r/approve",
	"/api/r/enable",
	"/api/r/forget",
	"/api/r/keepscreen",
	"/api/r/lock",
	"/api/r/mode",
	"/api/r/qr",
	"/api/r/state",
	"/api/reopen",
	"/api/report/folder",
	"/api/report/save-copy",
	"/api/report/share",
	"/api/scan",
	"/api/scan/progress",
	"/api/sec",
	"/api/secadmin",
	"/api/secupd",
	"/api/selfdiag",
	"/api/space",
	"/api/space/top",
	"/api/system",
	"/api/update/apply",
	"/api/update/check",
	"/api/update/notice",
	"/api/update/result",
	"/api/updates",
	"/frame",
	"/install-steps.txt",
	"/report.txt",
	"/ws",
}

func TestEveryRouteAnswersJSON(t *testing.T) {
	token = "testtoken"
	mux := newMux(8099)
	for _, rt := range apiRoutes {
		for _, method := range []string{"GET", "POST"} {
			req := httptest.NewRequest(method, rt, strings.NewReader("{}"))
			req.RemoteAddr = "127.0.0.1:41234"
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(&http.Cookie{Name: "lc", Value: token})
			w := httptest.NewRecorder()
			func() {
				defer func() {
					if v := recover(); v != nil {
						t.Errorf("%s %s: panic: %v", method, rt, v)
					}
				}()
				mux.ServeHTTP(w, req)
			}()
			body := w.Body.String()
			if w.Code == 204 {
				continue
			}
			if w.Code >= 500 {
				t.Errorf("%s %s: status %d", method, rt, w.Code)
			}
			if !strings.HasPrefix(rt, "/api/") {
				continue
			}
			if !json.Valid([]byte(body)) {
				t.Errorf("%s %s: رد مش JSON: %.140s", method, rt, body)
				continue
			}

		}
	}
}
