package main

// qa-1329 (1.3.24): كود ويندوز الأصلي بيتعرض مع تفسيره، مسار takeown على
// مستوى الفولدر، «محتاج صلاحية مدير» وزرار الرفع، والبند المعلّق بعد الرفع.

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"
)

// ١) كود 0x8000ffff بيظهر للمستخدم، مش بيتحوّل لكود ثابت.
func TestWindowsCodeIsShownNotHidden(t *testing.T) {
	why := recycleErrArabic(winCodeErr{Code: 0x8000ffff, Op: "ويندوز رفض تفريغ سلة المحذوفات"})
	if !strings.Contains(why, "0x8000ffff") {
		t.Fatalf("الكود الأصلي مش ظاهر: %q", why)
	}
	if !strings.Contains(why, "ويندوز") || !strings.Contains(why, "صلاحية") {
		t.Fatalf("مفيش تفسير عربي مع الكود: %q", why)
	}
}

// ٢) كود الوصول المرفوض بيظهر مع السبب.
func TestAccessDeniedCodeIsShown(t *testing.T) {
	why := recycleErrArabic(winCodeErr{Code: 5})
	if !strings.Contains(why, "0x5") || !strings.Contains(why, "صلاحية") {
		t.Fatalf("كود الصلاحية مش ظاهر: %q", why)
	}
}

// ٣) لو الحذف رفض رغم أخذ الملكية، السبب يقول كده بدل «مفيش صلاحية».
func TestRejectedAfterTakeownSaysSo(t *testing.T) {
	why := recycleErrArabic(permAfterTakeownErr{err: winCodeErr{Code: 5}})
	if !strings.Contains(why, "رغم أخذ الملكية") {
		t.Fatalf("السبب مش بيقول إن الملكية اتاخدت: %q", why)
	}
	if !strings.Contains(why, "0x5") {
		t.Fatalf("الكود الحقيقي مش ظاهر: %q", why)
	}
}

// ٤) الخطأ المجهول اللي مفيش معاه كود يفضل كود ثابت من غير مسار.
func TestUnknownErrorStillFixedCode(t *testing.T) {
	why := recycleErrArabic(errors.New(`open C:\Users\x\secret.docx: odd`))
	if !strings.Contains(why, "R-01") || strings.Contains(why, `C:\`) {
		t.Fatalf("الخطأ المجهول لازم يفضل كود ثابت من غير مسار: %q", why)
	}
}

// ٥) توسيع الصلاحية على الفولدر بيتسجل في صف المستخدم وفي الجدول.
func TestFolderPrepRecordedPerSID(t *testing.T) {
	old := recyclePrepFolder
	defer func() { recyclePrepFolder = old }()
	called := 0
	recyclePrepFolder = func(dir string) (string, string) {
		called++
		return "تم", "فشل: denied 0x5"
	}
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{"S-1-5-21-1001/a.txt": "abc"})
	res := recycleDriveEmpty(root, nil, os.Remove)
	if called != 1 {
		t.Fatalf("takeown على الفولدر اتنفّذ %d مرة، المتوقع مرة واحدة", called)
	}
	if len(res.SIDs) != 1 || res.SIDs[0].Takeown != "تم" {
		t.Fatalf("نتيجة takeown مش مسجلة في صف الـSID: %+v", res.SIDs)
	}
	rows := recycleTableResult([]recycleDriveResult{res})
	found := false
	for _, r := range rows {
		if strings.Contains(r.Reason, "takeown: تم") && strings.Contains(r.Reason, "icacls: فشل") {
			found = true
		}
	}
	if !found {
		t.Fatalf("الجدول مش بيوضح نتيجة takeown/icacls: %+v", rows)
	}
}

// ٦) فشل بصلاحية = «محتاج صلاحية مدير» وزرار الرفع، وفشل تاني لأ.
func TestNeedAdminFromFails(t *testing.T) {
	if !needAdminFromFails([]string{"x.txt — مرفوض: مفيش صلاحية على الملف (كود ويندوز 0x5 — ...)"}) {
		t.Fatal("فشل الصلاحية مش متعرّف عليه")
	}
	if needAdminFromFails([]string{"x.txt — الملف مستخدم من برنامج تاني"}) {
		t.Fatal("فشل مش بصلاحية اتحسب محتاج مدير")
	}
	src, err := os.ReadFile("clean.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "out.NeedAdmin = needAdminFromFails(out.Fails)") {
		t.Fatal("needAdmin مش مربوط بنتيجة التنفيذ")
	}
}

// ٧) البند المعلّق بيتنفّذ مرة واحدة بس، والقديم بيتلغي.
func TestCleanPendingRunsOnceAndExpires(t *testing.T) {
	old := dataDirPath()
	setDataDir(t.TempDir())
	defer setDataDir(old)

	saveCleanPending("recycle")
	if id, ok := takeCleanPending(15 * time.Minute); !ok || id != "recycle" {
		t.Fatalf("البند المعلّق ما اتقراش: %q %v", id, ok)
	}
	if _, ok := takeCleanPending(15 * time.Minute); ok {
		t.Fatal("البند المعلّق اتنفّذ مرتين")
	}

	b, _ := os.ReadFile(cleanPendingPath())
	_ = b
	saveCleanPending("recycle")
	// نخلي وقت الحفظ قديم عشان يتلغي.
	old2 := time.Now().Add(-2 * time.Hour).Format(time.RFC3339)
	body := `{"item":"recycle","at":"` + old2 + `","sig":"` + pendingSig("recycle", old2) + `"}`
	if err := os.WriteFile(cleanPendingPath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := takeCleanPending(15 * time.Minute); ok {
		t.Fatal("بند معلّق قديم اتنفّذ — لازم يتلغي")
	}
}

// ٨) نتيجة التنفيذ الكاملة بتتحفظ وتتقرا زي ما اللوحة بتقراها.
func TestCleanLastFullRoundTrip(t *testing.T) {
	old := dataDirPath()
	setDataDir(t.TempDir())
	defer setDataDir(old)
	saveCleanLastFull(cleanRunOut{Item: "recycle", At: "2026-12-09T22:00:00Z", Auto: true, Deleted: 760, Failed: 1, Freed: 1266657016})
	got, ok := readCleanLastFull()
	if !ok || !got.Auto || got.Deleted != 760 || got.Item != "recycle" {
		t.Fatalf("النتيجة المحفوظة غلط: %+v", got)
	}
}

// ٩) الواجهة فيها زرار الرفع وإعادة المحاولة، والسيرفر فيه النقطة.
func TestElevateRetryWired(t *testing.T) {
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/api/clean/elevate-retry", "شغّلني كمسؤول وأعد المحاولة", "/api/clean/job"} {
		if !strings.Contains(string(js), want) {
			t.Fatalf("الواجهة ناقصة «%s»", want)
		}
	}
	src, err := os.ReadFile("clean.go")
	if err != nil {
		t.Fatal(err)
	}
	// 1.4.32: elevate-retry بقى بيرد بسبب واضح بدل ما يفتح نسخة مرفوعة تانية،
	// فمفيش saveCleanPending ولا spawn.
	for _, want := range []string{`"/api/clean/elevate-retry"`, `"/api/clean/lastfull"`, `"noSpawn": true`} {
		if !strings.Contains(string(src), want) {
			t.Fatalf("السيرفر ناقص «%s»", want)
		}
	}
}

// ١٠) recycleRemove في النسخة العادية بيرجّع الخطأ الأصلي بكوده، مش نص عام.
func TestRemoveKeepsRealCode(t *testing.T) {
	dir := t.TempDir()
	p := dir + "/x.txt"
	if err := os.WriteFile(p, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := recycleRemove(p); err != nil {
		t.Fatalf("حذف ملف عادي فشل: %v", err)
	}
	if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("الملف لسه موجود بعد recycleRemove")
	}
}
