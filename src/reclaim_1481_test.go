package main

// 1.4.81: تفضية المساحة الكبيرة — تلات خطوات بس، كل واحدة بموافقة، وقبل/بعد بأرقام.

import (
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestReclaimListIsExactlyThree(t *testing.T) {
	items := reclaimActionsList()
	if len(items) != 3 {
		t.Fatalf("لازم 3 خطوات بس، طلع %d", len(items))
	}
	byID := map[string]reclaimAction{}
	for _, a := range items {
		byID[a.ID] = a
	}
	h, ok := byID["hibernate-off"]
	if !ok || h.NeedsReboot || h.WritesD {
		t.Fatalf("الإسبات: %+v", h)
	}
	if !strings.Contains(h.Warn, "البدء السريع") {
		t.Fatalf("تحذير الإسبات لازم يذكر البدء السريع: %q", h.Warn)
	}
	m, ok := byID["msocache"]
	if !ok || m.NeedsReboot || m.WritesD {
		t.Fatalf("MSOCache: %+v", m)
	}
	p, ok := byID["pagefile-d"]
	if !ok || !p.NeedsReboot || !p.WritesD {
		t.Fatalf("ملف الترحيل: %+v", p)
	}
	if !strings.Contains(p.Warn, "ريستارت") {
		t.Fatalf("تحذير الترحيل لازم يقول إن التغيير بعد ريستارت: %q", p.Warn)
	}
}

// مفيش أي خطوة بتكتب على D غير ملف الترحيل.
func TestReclaimOnlyPagefileTouchesD(t *testing.T) {
	b, err := os.ReadFile("reclaim_1481.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, a := range reclaimActionsList() {
		if a.WritesD && a.ID != "pagefile-d" {
			t.Fatalf("%s بيكتب على D ومش ملف الترحيل", a.ID)
		}
	}
	if !strings.Contains(src, `D:\pagefile.sys`) {
		t.Fatal("سكربت ملف الترحيل مش موجود")
	}
	// مسارات MSOCache والإسبات بتاخد الحرف من قرص النظام، مش C ثابت.
	if strings.Contains(src, `C:\MSOCache`) || strings.Contains(src, `C:\hiberfil.sys`) {
		t.Fatal("مسار ثابت على C — لازم sysDriveLetter")
	}
	if strings.Contains(src, "os.RemoveAll") && !strings.Contains(src, `MSOCache`) {
		t.Fatal("حذف مجلد مش معروف")
	}
}

// من غير موافقة صريحة: مرفوض. وبند غير معروف: مرفوض.
func TestReclaimRunNeedsConfirm(t *testing.T) {
	mux := http.NewServeMux()
	registerReclaim(mux)
	code, body := postGuarded(t, mux, "/api/reclaim/run")
	if code != http.StatusBadRequest {
		t.Fatalf("من غير تأكيد لازم 400، رد %d: %s", code, body)
	}
	if code, _ := guardedGet(t, mux, "/api/reclaim/run"); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET لازم 405، رد %d", code)
	}
}

// على غير ويندوز: مفيش تنفيذ ومفيش «تم» كداب، والقياس مش مقاس بسبب.
func TestReclaimNotWindowsSaysWhy(t *testing.T) {
	if runtimeIsWindows() {
		t.Skip("الاختبار ده لغير ويندوز")
	}
	res := reclaimRunOne("hibernate-off")
	if res.OK {
		t.Fatal("على غير ويندوز ممنوع يقول تم")
	}
	if res.Why == "" {
		t.Fatal("لازم سبب مكتوب")
	}
	b, m, why := reclaimMeasure("msocache")
	if m || b != 0 || why == "" {
		t.Fatalf("قياس غير ويندوز لازم مش مقاس بسبب: %d %v %q", b, m, why)
	}
}

// القايمة بترد بالحقول اللي الواجهة بتقراها، والواجهة مربوطة.
func TestReclaimRouteAndUI(t *testing.T) {
	mux := http.NewServeMux()
	registerReclaim(mux)
	code, body := guardedGet(t, mux, "/api/reclaim/list")
	if code != 200 {
		t.Fatalf("/api/reclaim/list رد %d", code)
	}
	for _, k := range []string{`"items"`, `"needsReboot"`, `"writesD"`, `"measured"`, `"freeMeasured"`} {
		if !strings.Contains(string(body), k) {
			t.Fatalf("الرد ناقص %s: %s", k, body)
		}
	}
	html := readUIFile(t, "index.html")
	for _, id := range []string{`id="breclaim"`, `id="reclaimlist"`} {
		if !strings.Contains(html, id) {
			t.Fatalf("الواجهة ناقصة %s", id)
		}
	}
	extra := readUIFile(t, "extra.js")
	if !strings.Contains(extra, "'/api/reclaim/list'") || !strings.Contains(extra, "/api/reclaim/run") {
		t.Fatal("الخطوات مش مربوطة بالواجهة")
	}
	if !strings.Contains(extra, "Confirmed: true") {
		t.Fatal("التنفيذ مش بموافقة صريحة")
	}
}

func runtimeIsWindows() bool { return runtime.GOOS == "windows" }
