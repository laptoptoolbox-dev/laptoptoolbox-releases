package main

// 1.4.66: الحكم في مسار التحديث من سطر الأوامر لازم يكون على دليل مقيس.
// الاختبارات دي بتفشل على الكود القديم: كان بيرجّع bool واحد، فمكانش بيفرّق
// بين «المساعد رجّع فشل وسببه معروف» و«المساعد ما قامش خالص»، وكان بيحكم
// بالفشل قبل ما يبص على النتيجة.

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// «على أحدث إصدار» لازم يطلع برسالة صريحة وكود صفر، مش فشل.
func TestUpdateCLIUpToDateSaysUpToDate(t *testing.T) {
	code, line := cliManifestVerdict(fmt.Errorf("%w: الإصدار %s والذي يعمل عندك %s", errNotNewer, "1.4.65", "1.4.65"))
	if code != 0 {
		t.Fatalf("كود الخروج لازم 0، طلع %d", code)
	}
	want := "UPDATE-CLI up-to-date version=" + version
	if line != want {
		t.Fatalf("السطر لازم %q، طلع %q", want, line)
	}
}

// مانيفست مرفوض لازم يقول السبب بالعربي ويكون كوده 4، ومش ساكت.
func TestUpdateCLIRejectedManifestKeepsReason(t *testing.T) {
	code, line := cliManifestVerdict(errors.New("المانيفست انتهت صلاحيته (2026-01-01T00:00:00Z)"))
	if code != 4 {
		t.Fatalf("كود الخروج لازم 4، طلع %d", code)
	}
	if line == "" {
		t.Fatal("سطر الفشل فاضي — ممنوع الفشل الصامت")
	}
}

func withTempDataDir(t *testing.T) string {
	t.Helper()
	old := dataDirPath()
	d := t.TempDir()
	setDataDir(d)
	t.Cleanup(func() { setDataDir(old) })
	return d
}

// المساعد خلص بنجاح: الحكم يبقى نجاح فورًا، من غير انتظار إشارة ولا مهلة.
func TestAwaitHelperAcceptsMeasuredSuccess(t *testing.T) {
	withTempDataDir(t)
	writeResult(updateResult{OK: true, Version: "1.4.66"})
	start := time.Now()
	out, res := awaitHelper(3*time.Second, "1.4.66")
	if out != helperDone || !res.OK || res.Version != "1.4.66" {
		t.Fatalf("لازم helperDone، طلع %v %+v", out, res)
	}
	if el := time.Since(start); el > time.Second {
		t.Fatalf("الحكم اتأخر %v — المفروض فورًا", el)
	}
}

// المساعد قام وفشل ورجّع السبب: لازم helperFailed بسبب مقروء، ومش «ما قامش».
func TestAwaitHelperReportsHelperFailure(t *testing.T) {
	withTempDataDir(t)
	const why = "لم تعمل النسخة الجديدة، فعُدنا إلى القديمة"
	writeResult(updateResult{OK: false, Version: "1.4.65", Why: why, State: "old_running"})
	start := time.Now()
	out, res := awaitHelper(3*time.Second, "1.4.66")
	if out != helperFailed {
		t.Fatalf("لازم helperFailed، طلع %v", out)
	}
	if res.Why != why {
		t.Fatalf("السبب لازم يوصل زي ما هو، طلع %q", res.Why)
	}
	if el := time.Since(start); el > time.Second {
		t.Fatalf("الحكم اتأخر %v — المفروض فورًا بعد ما النتيجة اتكتبت", el)
	}
}

// مفيش إشارة ومفيش نتيجة: بس هنا نقول «ما قامش».
func TestAwaitHelperSilentOnlyWithoutEvidence(t *testing.T) {
	withTempDataDir(t)
	out, _ := awaitHelper(150*time.Millisecond, "1.4.66")
	if out != helperSilent {
		t.Fatalf("لازم helperSilent من غير دليل، طلع %v", out)
	}
}
