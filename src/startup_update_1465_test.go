package main

// 1.4.65 (رفض الجودة): بداية التحديث لازم تستلم اللوحة، مش تسلّمها للنسخة القديمة.
// الاختبار ده بيفشل على الكود القديم: كان بيرجّع actExitFocused (تسليم) حتى لو
// إحنا بداية تحديث، فالنسخة الجديدة كانت تنسحب قبل ما تكتب العلامة.

import (
	"path/filepath"
	"testing"
	"time"
)

func TestUpdateStartupTakesPanelInsteadOfHandingOff(t *testing.T) {
	answers := func() (bool, string, bool) { return true, "1.4.0", true }
	notElevated := func() bool { return false }

	// تشغيل عادي والنسخة القديمة بترد: بنسلّم ونقفل (السلوك الصح، مالوش تغيير).
	if act := planStartupForUpdate(false, false, true, answers, notElevated); act != actExitFocused {
		t.Fatalf("التشغيل العادي بقى %v بدل ما يسلّم اللوحة", act)
	}
	// بداية تحديث والنسخة القديمة بترد: بنستلم.
	if act := planStartupForUpdate(true, false, true, answers, notElevated); act != actTakeOver {
		t.Fatalf("بداية التحديث %v — سلّمت اللوحة للنسخة القديمة، وده اللي بيرجّع التحديث كل مرة", act)
	}
	// بداية تحديث والقفل معانا أصلًا: بنخدم عادي.
	if act := planStartupForUpdate(true, true, true, answers, notElevated); act != actServe {
		t.Fatalf("بداية تحديث والقفل معانا رجّعت %v بدل actServe", act)
	}
}

func TestUpdateStartupServesWhenOldIsGone(t *testing.T) {
	// بداية تحديث والنسخة القديمة خلصت: بنخدم على طول، مش بنحاول نستلم من ميت.
	answers := func() (bool, string, bool) { return false, "", false }
	if act := planStartupForUpdate(true, false, false, answers, func() bool { return false }); act != actServe {
		t.Fatalf("بداية تحديث من غير نسخة قديمة رجّعت %v بدل actServe", act)
	}
}

func TestUpdateStartupReadsPlanForOwnVersion(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	t.Cleanup(func() { setDataDir(old) })
	if updateStartup() {
		t.Fatal("مفيش خطة، وبرضه قال إنه بداية تحديث")
	}
	now := time.Now().UTC()
	m := Manifest{Version: version, URL: "https://x/y.exe", SHA256: "ab", Size: 1,
		Issued: now.Format(time.RFC3339), Expires: now.Add(time.Hour).Format(time.RFC3339)}
	if _, err := writePlan(&m, filepath.Join(updateDir(), "new.exe"), filepath.Join(dir, "app.exe")); err != nil {
		t.Fatal(err)
	}
	if !updateStartup() {
		t.Fatal("خطة نسختها = نسختنا، وبرضه ما اعترفش إنه بداية تحديث")
	}
	m.Version = "0.0.1"
	if _, err := writePlan(&m, filepath.Join(updateDir(), "new.exe"), filepath.Join(dir, "app.exe")); err != nil {
		t.Fatal(err)
	}
	if updateStartup() {
		t.Fatal("خطة نسخة تانية، وبرضه قال إنه بداية تحديث")
	}
}
