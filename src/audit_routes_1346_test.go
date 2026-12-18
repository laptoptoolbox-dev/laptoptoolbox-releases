package main

// 1.3.46: مسح شامل لكل مسار في اللوحة.
// لكل مسار: رد JSON سليم، مفيش 5xx، ولو الرد رفض لازم معاه سبب عربي مفهوم.
// ده الاختبار اللي بيمنع رجوع «Failed to fetch» أو نص إنجليزي خام أو رسالة فاضية.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode"
)

// كل مسارات اللوحة ما عدا اللي بتقفل البرنامج أو بترفع صلاحية (اتختبرت لوحدها)،
// ومسارات بتغيّر حالة عامة بتلخبط اختبارات تانية (زي إلغاء عملية تنظيف) — دول
// ليهم اختباراتهم الخاصة في clean_test.go. المسح ده للغة والشكل، مش للتنفيذ.
var auditRoutes = []string{
	"/",
	"/api/actions",
	"/api/ai",
	"/api/advisor/done",
	"/api/advisor/run",
	"/api/autoagent",
	"/api/autoagent/approve",
	"/api/autoagent/reject",
	"/api/autoagent/run",
	"/api/autoagent/toggle",
	"/api/autoreport",
	"/api/autoreport/repair",
	"/api/autoreport/send",
	"/api/autoreport/telegram",
	"/api/autoreport/telegram/check",
	"/api/backup/plan",
	"/api/backup/run",
	"/api/backup/state",
	"/api/channel",
	"/api/channel/decide",
	"/api/channel/pending",
	"/api/channel/regentopic",
	"/api/channel/toggle",
	"/api/clean/elevate-retry",
	"/api/clean/job",
	"/api/clean/lastfull",
	"/api/clean/progress",
	"/api/clean/results",
	"/api/clean/run",
	"/api/clean/save-list",
	"/api/clean/scan",
	"/api/config/health",
	"/api/config/rebuild",
	"/api/diag",
	"/api/diag/last",
	"/api/diag/run",
	"/api/diag/share",
	"/api/filecheck",
	"/api/helper/state",
	"/api/install/advice",
	"/api/install/check",
	"/api/install/iso",
	"/api/install/openpage",
	"/api/install/tool",
	"/api/install/toolstatus",
	"/api/iso/download",
	"/api/iso/offers",
	"/api/iso/prepare",
	"/api/iso/progress",
	"/api/iso/run",
	"/api/iso/verify",
	"/api/winget/list",
	"/api/winget/upgrade",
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
	"/api/repair/apply",
	"/api/repair/list",
	"/api/repair/selftest",
	"/api/report/folder",
	"/api/report/save-copy",
	"/api/report/share",
	"/api/scan",
	"/api/scan/progress",
	"/api/sec",
	"/api/secadmin",
	"/api/secupd",
	"/api/selfdiag",
	"/api/shell",
	"/api/space",
	"/api/space/top",
	"/api/speed/apply",
	"/api/speed/list",
	"/api/speed/measure",
	"/api/startup/register",
	"/api/startup/status",
	"/api/system",
	"/api/threats",
	"/api/threats/remove",
	"/api/undo",
	"/api/undo/run",
	"/api/update/apply",
	"/api/update/check",
	"/api/update/notice",
	"/api/update/result",
	"/api/update/urlcheck",
	"/api/updates",
	"/api/whoami",
	"/frame",
	"/install-steps.txt",
	"/report.txt",
	"/ws",
}

// hasLatin: هل فيه حرف لاتيني في نص المفروض يكون عربي؟
// المسموح بس: أفعال HTTP (POST/GET) ومسارات الملفات — مصطلحات بروتوكول/مسار،
// مش نص تقني خام بيوصف للمستخدم حاجة حصلت.
func hasLatin(s string) bool {
	for _, w := range strings.Fields(s) {
		clean := strings.Trim(w, "()[]{}.,،:؛'\"«»…-")
		if clean == "" {
			continue
		}
		// كلمة فيها حرف عربي = كلمة عربية (زي «وSMB1»)، مش نص إنجليزي.
		arabic := false
		for _, r := range clean {
			if r >= 0x0600 && r <= 0x06FF {
				arabic = true
				break
			}
		}
		if arabic {
			continue
		}
		if clean == "POST" || clean == "GET" || clean == "HEAD" || clean == "PUT" || clean == "DELETE" {
			continue
		}
		// أسماء منتجات ونظام وإعدادات: المستخدم لازم يشوفها زي ما هي عشان يلاقيها.
		switch clean {
		case "Windows", "Defender", "PowerShell", "Tailscale", "LaptopToolbox", "LaptopToolbox.exe",
			"Microsoft", "Edge", "OneDrive", "BitLocker", "Secure", "Boot", "SMB1", "UEFI", "SMB",
			"Startup", "protection":
			continue
		}
		if strings.ContainsAny(clean, "\\/") {
			continue // مسار ملف
		}
		for _, r := range clean {
			if unicode.IsLetter(r) && r < 0x0600 {
				return true
			}
		}
	}
	return false
}

func TestEveryRouteSpeaksArabic(t *testing.T) {
	token = "testtoken"
	mux := newMux(8099)
	for _, rt := range auditRoutes {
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
			if w.Code == 204 || !strings.HasPrefix(rt, "/api/") {
				continue
			}
			if w.Code >= 500 {
				t.Errorf("%s %s: status %d", method, rt, w.Code)
				continue
			}
			body := w.Body.String()
			if !json.Valid([]byte(body)) {
				t.Errorf("%s %s: رد مش JSON: %.140s", method, rt, body)
				continue
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(body), &m); err != nil {
				var arr []any
				if json.Unmarshal([]byte(body), &arr) != nil {
					t.Errorf("%s %s: JSON مش كائن ولا مصفوفة: %.140s", method, rt, body)
				}
				continue
			}
			for _, k := range []string{"why", "reason", "err", "blocked"} {
				v, ok := m[k].(string)
				if !ok || strings.TrimSpace(v) == "" {
					continue
				}
				if hasLatin(v) {
					t.Errorf("%s %s: %s فيه نص إنجليزي خام: %q", method, rt, k, v)
				}
			}
			// ok=false لازم يكون معاه سبب من أي حقل سبب معروف.
			if ok, isBool := m["ok"].(bool); isBool && !ok {
				found := false
				for _, k := range []string{"why", "reason", "err", "blocked", "msg", "note"} {
					if v, _ := m[k].(string); strings.TrimSpace(v) != "" {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("%s %s: ok=false من غير سبب — المستخدم هيشوف رسالة فاضية", method, rt)
				}
			}
		}
	}
}
