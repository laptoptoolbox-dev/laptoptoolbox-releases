package main

// إصلاح بند «النتيجة من سجل Defender» اللي الجودة رفضت بسببه 1.3.29:
//
// أ) قراءة فاشلة كانت بتتحسب «مفيش تهديدات» فالرد يقول «اتشال» من غير قياس.
// ب) بعد إزالة ناجحة Defender بيسيب صف تاريخي بحالة «اتشال» (كود ٤) و
//    IsActive=false، وكان الكود يقراه فشل.
//
// الاختبارات دي بتشتغل على نفس دوال القرار اللي البرنامج بيناديها على ويندوز.

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// TestThreatReportEmptyOutputOnlyWhenReadSucceeded: مخرَج فاضي بعد أمر ناجح =
// «مفيش تهديدات»؛ مخرَج فاضي بعد أمر فاشل = قراءة فاشلة، مش نجاح.
func TestThreatReportEmptyOutputOnlyWhenReadSucceeded(t *testing.T) {
	okRep := threatReportFrom([]byte(""), []byte(""), nil, time.Now())
	if !okRep.OK {
		t.Fatalf("سجل فاضي بأمر ناجح لازم يكون مقروء: %+v", okRep)
	}
	if okRep.Count != 0 || !strings.Contains(okRep.Why, "مفيش تهديد") && !strings.Contains(okRep.Why, "مفيهوش أي تهديد") {
		t.Fatalf("السجل الفاضي لازم يقول مفيش تهديد مسجل: %+v", okRep)
	}
	bad := threatReportFrom([]byte(""), []byte(""), errors.New("powershell exited 1"), time.Now())
	if bad.OK {
		t.Fatalf("قراءة فاشلة اتحسبت نجاح: %+v", bad)
	}
	if !strings.Contains(bad.Why, "مش قادر أقرا") {
		t.Fatalf("السبب مش واضح: %q", bad.Why)
	}
}

// TestThreatRemovalVerdict: القرار بعد أمر الإزالة.
func TestThreatRemovalVerdict(t *testing.T) {
	// 1) القراءة فشلت → مش معروف، ومش «اتشال».
	v := threatRemovalVerdict(42, threatReport{OK: false, Why: "الأمر فشل"})
	if v["ok"] == true {
		t.Fatalf("قراءة فاشلة رجّعت نجاح: %v", v)
	}
	if v["unknown"] != true || !strings.Contains(v["why"].(string), "اقرا السجل تاني") {
		t.Fatalf("الرد لازم يقول مش معروف: %v", v)
	}

	// 2) صف تاريخي بعد إزالة ناجحة: اتشال (4) ومش نشط → نجاح.
	v = threatRemovalVerdict(42, threatReport{OK: true, Rows: []threatRow{
		{ThreatID: 42, StatusID: 4, Status: "اتشال", Active: false}}})
	if v["ok"] != true || v["gone"] != true {
		t.Fatalf("الصف التاريخي اتحسب فشل: %v", v)
	}
	if !strings.Contains(v["msg"].(string), "اتشال") {
		t.Fatalf("الرسالة لازم تقول الحالة من السجل: %v", v)
	}

	// 3) الصف موجود بس IsActive=false والحالة قديمة → نجاح كذلك.
	v = threatRemovalVerdict(42, threatReport{OK: true, Rows: []threatRow{
		{ThreatID: 42, StatusID: 1, Status: "متعرّف عليه (نشط)", Active: false}}})
	if v["ok"] != true {
		t.Fatalf("صف غير نشط اتحسب فشل: %v", v)
	}

	// 4) اتنضّف (2) → نجاح.
	v = threatRemovalVerdict(42, threatReport{OK: true, Rows: []threatRow{
		{ThreatID: 42, StatusID: 2, Status: "اتنضّف", Active: true}}})
	if v["ok"] != true {
		t.Fatalf("حالة «اتنضّف» اتحسبت فشل: %v", v)
	}

	// 5) لسه نشط فعلاً → فشل صريح بالحالة والكود.
	v = threatRemovalVerdict(42, threatReport{OK: true, Rows: []threatRow{
		{ThreatID: 42, StatusID: 1, Status: "متعرّف عليه (نشط)", Active: true}}})
	if v["ok"] == true || v["stillThere"] != true {
		t.Fatalf("تهديد نشط اتحسب اتشال: %v", v)
	}
	if !strings.Contains(v["why"].(string), "كود 1") {
		t.Fatalf("السبب لازم يجيب الكود: %v", v)
	}

	// 6) التهديد مش في السجل خالص (قراءة ناجحة) → اتشال.
	v = threatRemovalVerdict(42, threatReport{OK: true, Rows: []threatRow{{ThreatID: 7}}})
	if v["ok"] != true || v["gone"] != true {
		t.Fatalf("تهديد مش موجود في سجل مقروء اتحسب فشل: %v", v)
	}
}

// TestThreatRemoveRouteUsesSingleItemSession: الجلسة بتتقفل بعد البند الواحد،
// زي ما سبكي طلب — مش تفضل مفتوحة ١٠ دقايق.
func TestThreatRemoveRouteUsesSingleItemSession(t *testing.T) {
	src := readFileOrFail(t, "threat_remove_route.go")
	if !strings.Contains(src, "helperStart(true, 60*time.Second)") {
		t.Fatal("المسار لازم يفتح جلسة بند واحد")
	}
	if strings.Contains(src, "helperStart(false") {
		t.Fatal("لسه بيفتح جلسة مش بند واحد")
	}
	win := readFileOrFail(t, "threats_ps_windows.go")
	if !strings.Contains(win, "threatReportFrom([]byte(det), []byte(thr), rerr, now)") {
		t.Fatal("قراءة السجل لازم تمرّر فشل الأمر، وإلا الفاضي يتحسب نجاح")
	}
	rm := readFileOrFail(t, "threats_remove_windows.go")
	if !strings.Contains(rm, "threatRemovalVerdict(id, readThreatHistory(now))") {
		t.Fatal("قرار الإزالة لازم يبقى من السجل")
	}
}
