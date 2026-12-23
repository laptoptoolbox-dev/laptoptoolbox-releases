package main

// 1.4.72: زرار «افتح Windows Update» في اللوحة — يظهر بس لما الحالة تقول إن
// الجهاز محتاج تحديث، ومابيظهرش في الحالة العادية.
//
// الاختبار بيقيس حاجتين: إن الزرار موجود ومربوط فعلًا بالمسارات الصح في الواجهة
// (لو حد شاله أو فصل الربط، الاختبار بيفشل)، وإن المسار بيرد صح على الجهاز.

import (
	"net/http"
	"strings"
	"testing"
)

func TestSSUButtonWiredInPanel(t *testing.T) {
	html := readUIFile(t, "index.html")
	if !strings.Contains(html, `id="bwuset"`) {
		t.Fatal("زرار «افتح Windows Update» مش موجود في اللوحة")
	}
	if !strings.Contains(html, `id="ssurow"`) || !strings.Contains(html, `id="ssuwarn"`) {
		t.Fatal("صف/تحذير الـSSU مش موجود في اللوحة")
	}
	// مخفي افتراضيًا: يظهر بس لما الحالة تقول محتاج تحديث.
	i := strings.Index(html, `id="ssurow"`)
	if i < 0 || !strings.Contains(html[max0(i-80):i+40], "hidden") {
		t.Fatal("صف الزرار لازم يبدأ مخفي (hidden) — مش يظهر دايم")
	}

	extra := readUIFile(t, "extra.js")
	if !strings.Contains(extra, "'/api/ssu'") {
		t.Fatal("الواجهة مش بتقرا /api/ssu")
	}
	if !strings.Contains(extra, "'/api/windows/update-settings'") {
		t.Fatal("الزرار مش مربوط بمسار فتح Windows Update")
	}
	if !strings.Contains(extra, "needsWindowsUpdate") {
		t.Fatal("الواجهة مش بتتحقق من needsWindowsUpdate قبل ما تظهر الزرار")
	}
	if !strings.Contains(extra, "window.ssuLoad") {
		t.Fatal("مفيش دالة بتحدّث حالة الزرار")
	}

	app := readUIFile(t, "app.js")
	if !strings.Contains(app, "window.ssuLoad") {
		t.Fatal("فتح تاب التسطيب مش بينادي تحديث حالة الـSSU")
	}
}

func max0(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

func TestSSUUpdateSettingsRouteMethodGuard(t *testing.T) {
	mux := http.NewServeMux()
	registerSSU(mux)
	// GET مرفوض — الفتح فعل، لازم POST.
	if code, _ := guardedGet(t, mux, "/api/windows/update-settings"); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET لازم يرد 405، رد %d", code)
	}
}
