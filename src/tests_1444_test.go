package main

// 1.4.44: تفعيل حماية النظام، وسطر ملخص التشخيص اللي بيوصل في القناة.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// سياسة المجموعة بتوقف التفعيل: القيم بتترجع كدليل، ومفيش أي محاولة تفعيل.
func Test1444PolicyBlocksEnable(t *testing.T) {
	if !policyBlocked("1", "غير موجود") {
		t.Fatal("DisableSR=1 لازم يتعامل كقفل سياسة")
	}
	if !policyBlocked("غير موجود", "1") {
		t.Fatal("DisableConfig=1 لازم يتعامل كقفل سياسة")
	}
	if policyBlocked("0", "0") || policyBlocked("غير موجود", "غير موجود") {
		t.Fatal("صفر أو مش موجود مش سياسة")
	}
}

// على غير ويندوز: فشل سريع بسبب عربي، والحالة failed.
func Test1444EnableFailsCleanlyOffWindows(t *testing.T) {
	withDataDir(t)
	out, err := restoreEnableCmd(nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if out["started"] != true {
		t.Fatalf("المفروض يبدأ: %+v", out)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && restoreEnableSnapshot().Phase != "failed" {
		time.Sleep(20 * time.Millisecond)
	}
	s := restoreEnableSnapshot()
	if s.Phase != "failed" || s.Why == "" {
		t.Fatalf("لازم يفشل بسبب عربي: %+v", s)
	}
	if !strings.Contains(restoreEnableLine(), "فشل") {
		t.Fatalf("السطر لازم يقول فشل: %q", restoreEnableLine())
	}
	restoreEnableSet(func(st *restoreEnableState) { *st = restoreEnableState{Phase: "idle"} })
}

// سطر الملخص بقى فيه كود dism وآخر SSU — عشان التشخيص يوصل في القناة.
func Test1444DiagSummaryCarriesNumbers(t *testing.T) {
	c := &command{Cmd: "update-diag", ID: "abc123"}
	sum := map[string]any{
		"failCode": 50,
		"failText": "Error: 50 The operation is not supported",
		"failAt":   "2026-12-15 20:43",
		"ssu":      "Package_for_ServicingStack_6693",
		"ssuWhen":  "12/15/2025 2:58 PM",
		"packages": 128,
	}
	s := summaryText(c, sum, true, "")
	for _, want := range []string{"كود dism 50", "ServicingStack_6693", "12/15/2025", "حزم: 128"} {
		if !strings.Contains(s, want) {
			t.Fatalf("الملخص ناقص %q: %s", want, s)
		}
	}
	// من غير بيانات: مفيش كود مخترع، والملخص بيقول إن التفاصيل على الشاشة.
	s2 := summaryText(c, map[string]any{}, true, "")
	if strings.Contains(s2, "كود dism 0") {
		t.Fatalf("كود مخترع: %s", s2)
	}
	if !strings.Contains(s2, "مش مقروء") {
		t.Fatalf("من غير بيانات لازم يقول مش مقروء: %s", s2)
	}
}

// الأمر محتاج موافقة على الشاشة (مش قراءة).
func Test1444EnableNeedsClick(t *testing.T) {
	if readOnly["restore-enable"] {
		t.Fatal("تفعيل حماية النظام مش قراءة")
	}
	if !approvalCmds["restore-enable"] || !mutating["restore-enable"] {
		t.Fatal("لازم يبقى في أوامر الموافقة")
	}
	if cmdNeedsApproval("restore-enable") == false {
		t.Fatal("لازم يطلب موافقة")
	}
}

// مسار /api/restore (اللوحة) لسه شغال زي ما هو.
func Test1444PanelRestoreStillWorks(t *testing.T) {
	withDataDir(t)
	mux := http.NewServeMux()
	registerRestoreUI(mux)
	req := httptest.NewRequest("GET", "/api/restore", nil)
	req.Host = "127.0.0.1:8099"
	req.RemoteAddr = "127.0.0.1:5555"
	req.AddCookie(&http.Cookie{Name: "lc", Value: token})
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("الرد %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "line") {
		t.Fatalf("الرد ناقص السطر: %s", rr.Body.String())
	}
}
