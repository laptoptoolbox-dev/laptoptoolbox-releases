package main

// 1.4.83: حراسة فعلية للكتابة على D + كارت الموافقة اللي بيوصف الخطوة + فلتر الترحيل.

import (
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

// البند المقاس بصفر = منفّذ، مش «هيتنفّذ».
func TestReclaimDoneWhenNothingLeft(t *testing.T) {
	old, oldWin := pagefileSize, reclaimOnWindows
	t.Cleanup(func() { pagefileSize, reclaimOnWindows = old, oldWin })
	reclaimOnWindows = func() bool { return true }
	pagefileSize = func() (int64, string, bool) { return 0, "", false } // مفيش ملف ترحيل على قرص النظام
	mux := http.NewServeMux()
	registerReclaim(mux)
	code, body := guardedGet(t, mux, "/api/reclaim/list")
	if code != 200 {
		t.Fatalf("رد %d", code)
	}
	if !strings.Contains(string(body), `"done":true`) {
		t.Fatalf("لازم يبان إن الخطوة معمولة: %s", body)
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

// سكربت النقل ممنوع يستخدم -Filter بمسار ويندوز: WQL بيفسّر \ غلط
// (الخطأ الحقيقي اللي ظهر في الـCI: Invalid query). المقارنة بـWhere-Object.
func TestPagefileScriptAvoidsWQLFilter(t *testing.T) {
	sc := pagefileMoveScript()
	if strings.Contains(sc, `-Filter "Name=`) || strings.Contains(sc, `-Filter 'Name=`) {
		t.Fatal("ممنوع -Filter بمسار: بيطلع Invalid query")
	}
	if !strings.Contains(sc, "Where-Object") {
		t.Fatal("لازم Where-Object للمقارنة على المسار")
	}
	if !strings.Contains(sc, "ERR:") {
		t.Fatal("لازم يطلّع سبب الفشل")
	}
}
