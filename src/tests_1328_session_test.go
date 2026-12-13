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

// qa-1329: QA رفض تجديد الجلسة التلقائي لأنه بيدّي جلسة كاملة لأي عملية محلية.
// البديل: مفيش نقطة تجديد، والرسالة بتقول للمستخدم يقفل اللوحة ويفتحها.
func TestNoAutoSessionRefreshAnywhere(t *testing.T) {
	b, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	if strings.Contains(js, "/api/session/refresh") || strings.Contains(js, "sessionRenewed") {
		t.Fatal("الواجهة لسه بتجدّد الجلسة تلقائيًا — ده توسيع وصول مرفوض")
	}
	for _, want := range []string{"انتهت جلسة اللوحة", "اقفل اللوحة وافتحها", "sessionExpired"} {
		if !strings.Contains(js, want) {
			t.Fatalf("الواجهة مش بتقول «%s»", want)
		}
	}
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), `"/api/session/refresh"`) {
		t.Fatal("نقطة تجديد الجلسة لسه موجودة في السيرفر")
	}
}

// 1.3.24: فشل أمر ويندوز الرسمي (0x8000ffff) مش فشل نهائي — لو الحذف المباشر
// نجح، البند ناجح، والعدّاد بيحسب بس الملفات اللي فضلت.
func TestOfficialFailureThenDirectDeleteIsSuccess(t *testing.T) {
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{"S-1-5-21-1001/x.txt": "abc"})
	official := winCodeErr{Code: 0x8000ffff, Op: "ويندوز رفض تفريغ سلة المحذوفات"}
	res := recycleDriveEmpty(root, func(string) error { return official }, os.Remove)
	if res.Failed != 0 {
		t.Fatalf("الملفات كلها اتمسحت، فالفشل لازم يكون صفر، طلع %d", res.Failed)
	}
	if res.Deleted != 1 {
		t.Fatalf("المتوقع ملف واحد اتمسح، طلع %d", res.Deleted)
	}
	if res.OfficialErr == "" || !strings.Contains(res.OfficialErr, "0x8000ffff") {
		t.Fatalf("فشل الأمر الرسمي وكوده مش مسجّل: %q", res.OfficialErr)
	}
	rows := recycleTableResult([]recycleDriveResult{res})
	if len(rows) == 0 || !strings.Contains(rows[0].Reason, "واتمسح بالحذف المباشر") {
		t.Fatalf("الجدول مش بيقول إن الحذف المباشر كمّل: %+v", rows)
	}
}

// ولو الملفات فضلت، العدّاد يحسب الملفات بس — مش +1 للأمر الرسمي.
func TestOfficialFailureCountsOnlyLeftFiles(t *testing.T) {
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{"S-1-5-21-1001/x.txt": "abc", "S-1-5-21-1001/y.txt": "de"})
	fail := func(string) error { return os.ErrPermission }
	res := recycleDriveEmpty(root, func(string) error { return errors.New("access is denied") }, fail)
	if res.Failed != 2 {
		t.Fatalf("الفشل لازم يساوي عدد الملفات اللي فضلت (٢)، طلع %d", res.Failed)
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
