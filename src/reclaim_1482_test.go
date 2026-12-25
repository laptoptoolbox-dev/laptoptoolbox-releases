package main

// 1.4.82: قياس ملف الترحيل من ويندوز نفسه، والحالتين: موجود ومش موجود.
// ومفيش «تم» ولا رقم لباد مش مقاس.

import (
	"os"
	"strings"
	"testing"
)

// الحالة اللي القياس نفسه فشل فيها (مش "مفيش ملف"): سبب واضح، مش صفر كداب.
// ملاحظة: "مفيش ملف على قرص النظام" مش فشل — دي حالة مقاسة بصفر وبتتغطى في
// TestReclaimDoneWhenNothingLeft.
func TestPagefileMeasureUnknownSaysWhy(t *testing.T) {
	old, oldWin := pagefileSize, reclaimOnWindows
	t.Cleanup(func() { pagefileSize, reclaimOnWindows = old, oldWin })
	reclaimOnWindows = func() bool { return true }
	pagefileSize = func() (int64, string, bool) { return 0, "مفيش رد من ويندوز", false }
	b, m, why := reclaimMeasure("pagefile-d")
	if m || b != 0 {
		t.Fatalf("قياس فاشل لازم measured=false وصفر بايت: %d %v", b, m)
	}
	if !strings.Contains(why, "ترحيل") {
		t.Fatalf("السبب لازم يذكر ملف الترحيل: %q", why)
	}
}

// الحالة اللي على جهاز سبكي: ملف ترحيل موجود وحجمه مقاس من ويندوز.
func TestPagefileMeasureFromWindows(t *testing.T) {
	old, oldWin := pagefileSize, reclaimOnWindows
	t.Cleanup(func() { pagefileSize, reclaimOnWindows = old, oldWin })
	reclaimOnWindows = func() bool { return true }
	pagefileSize = func() (int64, string, bool) { return 2415919104, "", true }
	b, m, why := reclaimMeasure("pagefile-d")
	if !m || b != 2415919104 {
		t.Fatalf("لازم 2.25 جيجا مقاسة: %d %v %q", b, m, why)
	}
}

// التنفيذ: البند اللي قبل ما اتقاسش مايتقالش عليه رقم اتحرر من قياسه.
func TestReclaimUnmeasuredBeforeIsNotSuccessNumber(t *testing.T) {
	b, err := os.ReadFile("reclaim_1481.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	// مسار الحساب لازم يتحقق من BeforeOK الأول، وبعده فاضي القرص.
	iBefore := strings.Index(src, "case res.BeforeOK && res.Before >= res.After:")
	iFree := strings.Index(src, "case freeOK && freeAfterOK && freeAfter >= freeBefore:")
	if iBefore < 0 || iFree < 0 || iBefore > iFree {
		t.Fatal("حساب اللي اتحرر لازم يبدأ بالبند المقاس")
	}
	if !strings.Contains(src, "if !res.BeforeOK {") {
		t.Fatal("لازم يقول إن الرقم مش من قياس البند")
	}
}

// لو الفاضي على C ما اتقاسش، الـ«اتفرّج» مايتحسبش — الفرق لازم يفضل مش مقاس.
func TestReclaimFreedNeedsMeasuredFree(t *testing.T) {
	b, err := os.ReadFile("reclaim_1481.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, "res.FreedOK = false") {
		t.Fatal("لازم مسار يخلي «اتفرّج» مش مقاس")
	}
	if !strings.Contains(src, "res.BeforeOK") {
		t.Fatal("لازم يفرّق بين بند مقاس وبند مش مقاس")
	}
	if strings.Contains(src, "hiberfil.sys`)\n\t\treturn 0, true") {
		t.Fatal("قياس الإسبات لازم يفضل من الملف نفسه")
	}
}
