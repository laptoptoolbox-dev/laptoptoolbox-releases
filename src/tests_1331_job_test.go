package main

// 1.3.25: عملية بمعرّف وحالة بتتسأل، إلغاء شغال، سقف زمني لكل ملف، وعدّاد
// مباشر باسم الملف الحالي.

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestJobStartsAndFinishesWithResult(t *testing.T) {
	old := dataDirPath()
	setDataDir(t.TempDir())
	defer setDataDir(old)

	root := t.TempDir()
	if err := os.WriteFile(root+"/a.tmp", []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	it := cleanItem{ID: "jobtest", Name: "اختبار", Root: root}
	j := startCleanJob(it)
	if j.ID == "" || j.State != "running" {
		t.Fatalf("العملية ما بدأتش بمعرّف: %+v", j)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		s := jobSnapshot()
		if s["id"] != j.ID {
			t.Fatalf("اللقطة بمعرّف تاني: %+v", s)
		}
		if s["state"] == "done" {
			res, ok := s["result"].(*cleanRunOut)
			if !ok || res == nil {
				t.Fatalf("العملية خلصت من غير نتيجة: %+v", s)
			}
			if !res.OK && res.Reason == "" {
				t.Fatalf("العملية خلصت بنتيجة فاضية: %+v", res)
			}
			if res.Item != "jobtest" {
				t.Fatalf("النتيجة لبند تاني: %q", res.Item)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("العملية ما خلصتش في ١٠ ثواني")
}

func TestCancelFlagStopsAndResets(t *testing.T) {
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{"S-1/a.txt": "a", "S-1/b.txt": "b"})
	cleanCancel.Store(true)
	res := recycleDriveEmpty(root, nil, os.Remove)
	if !res.Cancelled {
		t.Fatal("الإلغاء مش مسجّل في نتيجة القرص")
	}
	if res.Deleted != 0 {
		t.Fatalf("بعد الإلغاء المفروض مفيش حذف، طلع %d", res.Deleted)
	}
	progStart("recycle")
	if progCancelRequested() {
		t.Fatal("بداية عملية جديدة لازم تصفّر الإلغاء")
	}
	progStop()
}

func TestSlowFileIsSkippedNotBlocking(t *testing.T) {
	slow := func(string) error { time.Sleep(200 * time.Millisecond); return nil }
	if err := removeWithTimeout(slow, "x", 20*time.Millisecond); err != errSkipSlow {
		t.Fatalf("الملف البطيء لازم يتخطى، رجع %v", err)
	}
	fast := func(string) error { return nil }
	if err := removeWithTimeout(fast, "x", 500*time.Millisecond); err != nil {
		t.Fatalf("الملف السريع ما اتمسحش: %v", err)
	}
}

func TestCancelAndProgressWired(t *testing.T) {
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(js)
	for _, want := range []string{"/api/clean/cancel", "إلغاء العملية", "بيتعامل مع: ", "الباقي تقريبًا", "اتخطى "} {
		if !strings.Contains(src, want) {
			t.Fatalf("الواجهة ناقصة «%s»", want)
		}
	}
	html, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `id="clcancel"`) {
		t.Fatal("مفيش زرار إلغاء في الصفحة")
	}
	srcGo, err := os.ReadFile("clean.go")
	if err != nil {
		t.Fatal(err)
	}
	// 1.3.26: الإلغاء بقى من نتيجة البند نفسه (progCancelStopped) مش من العلم
	// العام — العلم العام كان بيخلي النتيجة تقول «اتلغى» والتنفيذ كمّل.
	for _, want := range []string{`"/api/clean/cancel"`, "out.Cancelled = progCancelStopped()", "lastRecycleSkipped()"} {
		if !strings.Contains(string(srcGo), want) {
			t.Fatalf("السيرفر ناقص «%s»", want)
		}
	}
}

func TestProgressCarriesFileAndSkipped(t *testing.T) {
	progStart("recycle")
	progSetFile("$R4ZS2DP.appx")
	progSkip()
	snap := progSnapshot()
	if snap["file"] != "$R4ZS2DP.appx" || snap["skipped"] != 1 {
		t.Fatalf("التقدّم مش بيحمل اسم الملف والتخطي: %+v", snap)
	}
	progStop()
}
