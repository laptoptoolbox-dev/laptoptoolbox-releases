package main

// 1.4.83: حراسة فعلية للكتابة على D + كارت الموافقة اللي بيوصف الخطوة + فلتر الترحيل.

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

// الحراسة الحقيقية: الأوامر والمسارات اللي هتتنفّذ فعلًا. أي "D:" في غير
// ملف الترحيل = فشل. الاختبار ده بيتكسر لو حد زوّد Remove-Item على D في
// سكربت الإسبات أو MSOCache.
func TestReclaimNoDriveDExceptPagefile(t *testing.T) {
	for _, a := range reclaimActionsList() {
		plan := reclaimPlanFor(a.ID)
		all := append(append([]string{}, plan.Commands...), plan.Paths...)
		for _, piece := range all {
			if strings.Contains(strings.ToUpper(piece), `D:\`) && a.ID != "pagefile-d" {
				t.Fatalf("%s بيلمس D: %q", a.ID, piece)
			}
		}
		if a.ID == "pagefile-d" {
			found := false
			for _, piece := range all {
				if strings.Contains(strings.ToUpper(piece), `D:\PAGEFILE.SYS`) {
					found = true
				}
			}
			if !found {
				t.Fatal("ملف الترحيل لازم يكون هو اللي على D")
			}
		}
		// ومفيش مسار ثابت C — لازم حرف قرص النظام.
		for _, piece := range all {
			if strings.Contains(piece, `C:\`) && !strings.Contains(piece, sysDriveLetter()+`:\`) {
				t.Fatalf("%s فيه مسار C ثابت: %q", a.ID, piece)
			}
		}
	}
}

// كارت الموافقة لازم يوصف الخطوة بالحرف: اسمها، وحجمها، وتحذيرها.
func TestReclaimCardDescribesTheStep(t *testing.T) {
	for _, a := range reclaimActionsList() {
		c := &command{Cmd: "reclaim-apply", Arg: a.ID}
		preview := pendingPreview(c)
		content := pendingContent(c)
		if preview == "reclaim-apply" || content == "reclaim-apply" {
			t.Fatalf("%s: الكارت فاضي من المعنى", a.ID)
		}
		if !strings.Contains(preview, a.Name) {
			t.Fatalf("%s: المعاينة مش فيها اسم الخطوة: %q", a.ID, preview)
		}
		if !strings.Contains(preview, a.Warn) && !strings.Contains(content, a.Warn) {
			t.Fatalf("%s: التحذير مش ظاهر في الكارت", a.ID)
		}
		if !strings.Contains(content, a.Name) {
			t.Fatalf("%s: المحتوى مش فيه اسم الخطوة: %q", a.ID, content)
		}
	}
	// التحذيرات الحرجة لازم تكون بالحرف.
	ms, _ := reclaimFind("msocache")
	if !strings.Contains(pendingContent(&command{Cmd: "reclaim-apply", Arg: ms.ID}), "نهائي") {
		t.Fatal("كارت MSOCache لازم يقول إن الحذف نهائي")
	}
	pf, _ := reclaimFind("pagefile-d")
	pfCard := pendingContent(&command{Cmd: "reclaim-apply", Arg: pf.ID})
	if !strings.Contains(pfCard, "D") || !strings.Contains(pfCard, "ريستارت") {
		t.Fatalf("كارت الترحيل لازم يقول D وريستارت: %q", pfCard)
	}
	hb, _ := reclaimFind("hibernate-off")
	if !strings.Contains(pendingPreview(&command{Cmd: "reclaim-apply", Arg: hb.ID}), "البدء السريع") {
		t.Fatal("كارت الإسبات لازم يقول إنه بيوقف البدء السريع")
	}
}

// فلتر ملف الترحيل: بيقرا من قرص النظام بالاسم، ومابياخدش ملف D على إنه C.
func TestPagefileFilterUsesSystemDrive(t *testing.T) {
	src := readGoSource(t, "reclaim_1481.go")
	if !strings.Contains(src, "$_.Name -like") {
		t.Fatal("القياس لازم يفلتر على الاسم")
	}
	if !strings.Contains(src, "sysDriveLetter()") {
		t.Fatal("الفلتر لازم ياخد حرف قرص النظام")
	}
}

// البند المقاس بصفر = منفّذ، مش «هيتنفّذ» — والاختبار بيتأكد من بند الترحيل نفسه،
// مش من أي "done":true في الرد.
func TestReclaimDoneWhenNothingLeft(t *testing.T) {
	old, oldWin := pagefileSize, reclaimOnWindows
	t.Cleanup(func() { pagefileSize, reclaimOnWindows = old, oldWin })
	reclaimOnWindows = func() bool { return true }
	pagefileSize = func() (int64, string, bool) { return 0, "", true } // مفيش ملف ترحيل على قرص النظام
	mux := http.NewServeMux()
	registerReclaim(mux)
	code, body := guardedGet(t, mux, "/api/reclaim/list")
	if code != 200 {
		t.Fatalf("رد %d", code)
	}
	var out struct {
		Items []struct {
			ID       string `json:"id"`
			Done     bool   `json:"done"`
			Measured bool   `json:"measured"`
			Bytes    int64  `json:"bytes"`
			Why      string `json:"measureWhy"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("الرد مش JSON: %v", err)
	}
	var pf *struct {
		ID       string `json:"id"`
		Done     bool   `json:"done"`
		Measured bool   `json:"measured"`
		Bytes    int64  `json:"bytes"`
		Why      string `json:"measureWhy"`
	}
	for i := range out.Items {
		if out.Items[i].ID == "pagefile-d" {
			pf = &out.Items[i]
		}
	}
	if pf == nil {
		t.Fatal("بند الترحيل مش في الرد")
	}
	if !pf.Done {
		t.Fatalf("بند الترحيل لازم يكون done بعد النقل: %+v", *pf)
	}
	if !pf.Measured || pf.Bytes != 0 {
		t.Fatalf("لازم صفر مقاس مش فشل قراءة: %+v", *pf)
	}
	if pf.Why != "" {
		t.Fatalf("مفيش سبب فشل لما الحالة سليمة: %q", pf.Why)
	}
}

// الشاشة لازم تعرض «معمولة» ومتعرضش زرار نفّذ لبند منفّذ.
func TestReclaimUIDoneIsVisible(t *testing.T) {
	extra := readUIFile(t, "extra.js")
	if !strings.Contains(extra, "it.done") {
		t.Fatal("الواجهة مش بتقرا done")
	}
	if !strings.Contains(extra, "معمولة") {
		t.Fatal("الواجهة مش بتقول إن الخطوة معمولة")
	}
	if !strings.Contains(extra, "if (it.done)") {
		t.Fatal("لازم تمنع زرار نفّذ للبند المنفّذ")
	}
}

func readGoSource(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("قراءة %s: %v", name, err)
	}
	return string(b)
}
