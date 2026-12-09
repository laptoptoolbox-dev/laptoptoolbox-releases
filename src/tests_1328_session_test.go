package main

// qa-1328: بعد التحديث/الاستيلاء التوكن بيتغيّر والصفحة القديمة تفضل مفتوحة،
// فكل طلب بيرجع 403. اللوحة لازم تجدد الجلسة وتعيد المحاولة، وتعرض السبب
// الحقيقي، وتعرض أسباب الفشل والجدول.

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestPostRenewsSessionAndRetriesOnce(t *testing.T) {
	b, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	for _, want := range []string{
		"/api/session/refresh",
		"r.status === 403",
		"الجلسة اتجددت",
		"j.reason = j.why",
	} {
		if !strings.Contains(js, want) {
			t.Fatalf("الواجهة مش بتعمل «%s» — يعني الفشل هيفضل بلا سبب", want)
		}
	}
	// المحاولة تتعاد مرة واحدة بس، مش حلقة.
	if strings.Count(js, "sessionRenewed = true") != 1 {
		t.Fatal("التجديد مش محدود بمحاولة واحدة")
	}
}

func TestPanelSessionRefreshRouteExists(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, `"/api/session/refresh"`) {
		t.Fatal("مفيش نقطة تجديد جلسة في السيرفر")
	}
	if !strings.Contains(src, `http.SetCookie(w, &http.Cookie{Name: "lc", Value: token`) {
		t.Fatal("نقطة التجديد مش بتعيد ضبط كوكي الجلسة")
	}
}

func TestOfficialEmptyFailureCountsAsFailed(t *testing.T) {
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{"S-1-5-21-1001/x.txt": "abc"})
	res := recycleDriveEmpty(root, func(string) error { return errors.New("access is denied") }, os.Remove)
	if res.Failed != 1 {
		t.Fatalf("فشل أمر ويندوز الرسمي لازم يتعدّ في «فشل»، طلع %d", res.Failed)
	}
	if len(res.Fails) != 1 || !strings.Contains(res.Fails[0].Reason, "مفيش صلاحية") {
		t.Fatalf("سبب فشل الأمر الرسمي مش مسجّل: %+v", res.Fails)
	}
}

func TestUnknownErrorBecomesFixedCode(t *testing.T) {
	why := recycleErrArabic(errors.New(`open C:\Users\soboky\Desktop\secret.docx: something odd`))
	if strings.Contains(why, `C:\`) || strings.Contains(why, "secret") {
		t.Fatalf("السبب فيه مسار أو اسم ملف: %q", why)
	}
	if !strings.Contains(why, "كود R-01") {
		t.Fatalf("الخطأ المجهول مش متحوّل لكود ثابت: %q", why)
	}
}
