package main

// 1.4.40: ثلاث نقط من الفحص المستقل على 1.4.39.
//  ١) الموافقة لازم تبدأ الجدولة في نفس اللحظة، مش بعد إعادة تشغيل.
//  ٢) نص التقرير ما يشيلش أسماء برامج (ذيل السبب ثابت بالعربي).
//  ٣) POST على /api/autoreport قبل أي GET يقرا الافتراضي بدل ما يرمي خطأ.
//
// الاختبارات دي بتفشل لو أي واحدة من التلاتة رجعت زي الأول.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// autoPost: نفس اللي الواجهة بتعمله — POST على /api/autoreport بتوكن اللوحة.
func autoPost(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	registerAutoReport(mux)
	req := httptest.NewRequest("POST", "/api/autoreport", strings.NewReader(body))
	req.Host = "127.0.0.1:8099"
	req.RemoteAddr = "127.0.0.1:5555"
	req.AddCookie(&http.Cookie{Name: "lc", Value: token})
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	return rr
}

// أول تشغيل: مفيش جدولة خالص، ومفيش سر اقتران.
func Test1440FirstRunHasNoSchedule(t *testing.T) {
	dir := withDataDir(t)
	defer stopAutoReport()

	// مسار بدء البرنامج نفسه.
	startAutoReport(true)
	if autoSchedRunning() {
		t.Fatal("أول تشغيل: الجدولة اشتغلت والتقرير لسه مقفول")
	}
	if _, err := os.Stat(autoSecretPath()); err == nil {
		t.Fatal("أول تشغيل: اتولّد سر اقتران قبل أي موافقة")
	}
	if on, _, _ := autoState(); on {
		t.Fatal("أول تشغيل: التقرير طلع مفعّل")
	}
	_ = dir
}

// الموافقة بتبدأ الجدولة فورًا من غير إعادة تشغيل، والإيقاف بيوقفها.
func Test1440ConsentStartsScheduleImmediately(t *testing.T) {
	withDataDir(t)
	defer stopAutoReport()

	if rr := autoPost(t, `{"Enabled":true}`); rr.Code != 200 {
		t.Fatalf("الموافقة فشلت: %d %s", rr.Code, rr.Body.String())
	}
	if !autoSchedRunning() {
		t.Fatal("بعد الموافقة مفيش جدولة شغالة — ده بالظبط عيب 1.4.39")
	}
	if on, _, _ := autoState(); !on {
		t.Fatal("الموافقة ما اتحفظتش")
	}

	// إيقاف: الجدولة تقف وترجع تقف لو اتنادت تاني (مفيش جدولتين).
	if rr := autoPost(t, `{"Enabled":false}`); rr.Code != 200 {
		t.Fatalf("الإيقاف فشل: %d %s", rr.Code, rr.Body.String())
	}
	if autoSchedRunning() {
		t.Fatal("بعد الإيقاف الجدولة لسه شغالة")
	}
	// الإيقاف لازم يوقف الحلقة نفسها، مش العلم بس: مفيش goroutine فاضلة بتصحى بعدين.
	if !autoSchedExited(2 * time.Second) {
		t.Fatal("حلقة الجدولة ما وقفتش بعد الإيقاف")
	}

	// موافقة تانية: جدولة واحدة بس، مش اتنين.
	if rr := autoPost(t, `{"Enabled":true}`); rr.Code != 200 {
		t.Fatalf("الموافقة التانية فشلت: %d %s", rr.Code, rr.Body.String())
	}
	startAutoReport(false) // نداء زيادة عن اللزوم: ميفتحش جدولة تانية
	if !autoSchedRunning() {
		t.Fatal("الجدولة ما رجعتش بعد الموافقة التانية")
	}
	// موافقة → إيقاف → موافقة: حلقة واحدة شغالة في الآخر.
	if rr := autoPost(t, `{"Enabled":false}`); rr.Code != 200 {
		t.Fatalf("الإيقاف التاني فشل: %d %s", rr.Code, rr.Body.String())
	}
	if !autoSchedExited(2 * time.Second) {
		t.Fatal("الحلقة التانية ما وقفتش")
	}
	if rr := autoPost(t, `{"Enabled":true}`); rr.Code != 200 {
		t.Fatalf("الموافقة التالتة فشلت: %d %s", rr.Code, rr.Body.String())
	}
	if !autoSchedRunning() {
		t.Fatal("الجدولة ما رجعتش في الآخر")
	}
}

// POST قبل أي GET (ملف الإعدادات لسه ما اتكتبش) = 200 وافتراضي مقفول.
func Test1440PostBeforeGetReadsDefaults(t *testing.T) {
	withDataDir(t)
	defer stopAutoReport()

	if _, err := os.Stat(autoSettingsPath()); err == nil {
		t.Fatal("المفروض مفيش ملف إعدادات في الأول")
	}
	rr := autoPost(t, `{"CodeShown":true}`)
	if rr.Code != 200 {
		t.Fatalf("POST قبل أي GET المفروض ينجح بالافتراضي، رجع %d: %s", rr.Code, rr.Body.String())
	}
	st, err := readAutoSettings()
	if err != nil {
		t.Fatalf("ملف الإعدادات ما اتكتبش: %v", err)
	}
	if st.Enabled {
		t.Fatal("الافتراضي لازم يكون مقفول")
	}
	if autoSchedRunning() {
		t.Fatal("POST من غير تفعيل شغّل جدولة")
	}
}

// ذيل سبب الفشل في التقرير ثابت بالعربي: مفيش اسم أداة ولا مسار ولا إنجليزي.
func Test1440ReportReasonHasNoProgramNames(t *testing.T) {
	f := autoFacts{
		At:    time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC),
		Disks: []autoDisk{{Letter: "C:", Total: 100, Free: 40}},
		Probes: []autoProbe{
			{Name: "قايمة الأقراص", OK: false, Why: "Get-PhysicalDisk : The term 'Get-PhysicalDisk' is not recognized in C:\\Windows\\System32"},
			{Name: "الفحوصات", OK: false, Why: "استغرق أكثر من 45 ثانية فأُوقف"},
			{Name: "قايمة الأقراص", OK: false, Why: "رد فاضي"},
		},
	}
	txt := buildAutoReport(f)
	for _, bad := range []string{"Get-PhysicalDisk", "PowerShell", "powershell", "C:\\", "The term"} {
		if strings.Contains(txt, bad) {
			t.Fatalf("التقرير فيه %q:\n%s", bad, txt)
		}
	}
	for _, want := range []string{"الأمر رجع خطأ", "انتهت المهلة", "مفيش بيانات راجعة"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("التقرير ناقص %q:\n%s", want, txt)
		}
	}
	if autoWhyFixed("استغرق أكثر من 45 ثانية فأُوقف") != "انتهت المهلة" {
		t.Fatal("سبب المهلة لازم يبقى كلمة ثابتة")
	}
}
