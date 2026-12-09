package main

// قسم التهديدات: قراءة سجل Defender. الاختبارات دي بتشتغل على مخرجات حقيقية
// بشكل PowerShell (كائن واحد، مصفوفة، سلسلة فاضية) ومابتلمسش الجهاز.

import (
	"strings"
	"testing"
	"time"
)

const detOne = `{"ThreatID":2147722,"DetectionID":1234,"InitialDetectionTime":"2026-12-09T18:02:11.000Z","ProcessName":"C:\\Users\\a\\Downloads\\setup.exe","Resources":["file:_C:\\Users\\a\\Downloads\\worm.exe"],"ThreatStatusID":4,"CleaningActionID":3,"CurrentThreatExecutionStatusID":1,"ActionSuccess":true}`

const thrOne = `{"ThreatID":2147722,"ThreatName":"Worm:MSIL/Autorun","SeverityID":4,"IsActive":false,"Resources":["file:_C:\\Users\\a\\Downloads\\worm.exe"]}`

// الحالة الشائعة: PowerShell بيرجّع كائن واحد مش مصفوفة.
func TestThreatHistorySingleObject(t *testing.T) {
	rep := threatReportFrom([]byte(detOne), []byte(thrOne), nil, time.Now())
	if !rep.OK || rep.Count != 1 {
		t.Fatalf("تقرير غلط: %+v", rep)
	}
	r := rep.Rows[0]
	if r.Name != "Worm:MSIL/Autorun" {
		t.Fatalf("الاسم: %q", r.Name)
	}
	if r.Status != "اتشال" || r.StatusID != 4 {
		t.Fatalf("الحالة: %q (%d)", r.Status, r.StatusID)
	}
	if r.Severity != "شديدة" || r.SeverityID != 4 {
		t.Fatalf("الخطورة: %q (%d)", r.Severity, r.SeverityID)
	}
	if r.Action != "إزالة" {
		t.Fatalf("الإجراء: %q", r.Action)
	}
	if r.Source != `C:\Users\a\Downloads\setup.exe` {
		t.Fatalf("المصدر: %q", r.Source)
	}
	if len(r.Paths) != 1 || !strings.Contains(r.Paths[0], "worm.exe") {
		t.Fatalf("المسارات: %v", r.Paths)
	}
}

// لو Defender مش سجّل العملية اللي شغّلت الملف: بنقولها صريح.
func TestThreatSourceNotLoggedIsSaidPlainly(t *testing.T) {
	det := `[{"ThreatID":5,"ThreatStatusID":3,"CleaningActionID":2,"Resources":["file:_C:\\x\\y.dll"]}]`
	thr := `[{"ThreatID":5,"ThreatName":"Trojan:Win32/X","SeverityID":3,"IsActive":true}]`
	rep := threatReportFrom([]byte(det), []byte(thr), nil, time.Now())
	if !rep.OK || rep.Count != 1 {
		t.Fatalf("تقرير غلط: %+v", rep)
	}
	if rep.Rows[0].Source != "المصدر غير مسجل" {
		t.Fatalf("المصدر المفروض «غير مسجل»: %q", rep.Rows[0].Source)
	}
	if rep.Rows[0].Status != "في الحجر" {
		t.Fatalf("الحالة: %q", rep.Rows[0].Status)
	}
	if rep.Active != 1 {
		t.Fatalf("العدّاد النشط: %d", rep.Active)
	}
}

// كود مش معروف مايتخمّنش: بيتقال «كود غير معروف» والرقم بيفضل معروض.
func TestUnknownCodesAreNotGuessed(t *testing.T) {
	det := `[{"ThreatID":9,"ThreatStatusID":77,"CleaningActionID":55}]`
	thr := `[{"ThreatID":9,"ThreatName":"Something","SeverityID":9}]`
	rep := threatReportFrom([]byte(det), []byte(thr), nil, time.Now())
	r := rep.Rows[0]
	if r.Status != "كود غير معروف" || r.StatusID != 77 {
		t.Fatalf("الحالة: %q (%d)", r.Status, r.StatusID)
	}
	if r.Severity != "كود غير معروف" || r.SeverityID != 9 {
		t.Fatalf("الخطورة: %q (%d)", r.Severity, r.SeverityID)
	}
	if r.Action != "كود غير معروف" || r.ActionID != 55 {
		t.Fatalf("الإجراء: %q (%d)", r.Action, r.ActionID)
	}
}

// سجل فاضي: مفيش تهديدات — وبنقولها كده مش «آمن».
func TestEmptyHistorySaysNoRecordNotSafe(t *testing.T) {
	rep := threatReportFrom([]byte(""), []byte(""), nil, time.Now())
	if !rep.OK {
		t.Fatalf("سجل فاضي مش خطأ: %+v", rep)
	}
	if rep.Count != 0 || rep.History {
		t.Fatalf("لازم يبقى فاضي: %+v", rep)
	}
	if !strings.Contains(rep.Why, "مفيهوش أي تهديد") {
		t.Fatalf("النص لازم يقول الحقيقة: %q", rep.Why)
	}
	if strings.Contains(rep.Why, "آمن") || strings.Contains(rep.Why, "سليم") {
		t.Fatalf("ممنوع حكم تطمين من سجل فاضي: %q", rep.Why)
	}
}

// تهديد معروف عند Defender وملهوش اكتشاف مسجّل: بيتعرض مش يختفي.
func TestKnownThreatWithoutDetectionStillShows(t *testing.T) {
	det := `[{"ThreatID":11,"ThreatStatusID":4}]`
	thr := `[{"ThreatID":11,"ThreatName":"PUA:Win32/Y","SeverityID":1},{"ThreatID":12,"ThreatName":"PUA:Win32/Z","SeverityID":2}]`
	rep := threatReportFrom([]byte(det), []byte(thr), nil, time.Now())
	if rep.Count != 2 {
		t.Fatalf("لازم يظهر الاتنين: %d", rep.Count)
	}
	found := false
	for _, r := range rep.Rows {
		if r.ThreatID == 12 {
			found = true
			if r.Status != "مفيش اكتشاف مسجل" {
				t.Fatalf("حالة ١٢: %q", r.Status)
			}
		}
	}
	if !found {
		t.Fatal("التهديد ١٢ اختفى من التقرير")
	}
}

// مخرجات مش مفهومة = خطأ صريح، مش قائمة فاضية.
func TestBrokenJSONIsAnError(t *testing.T) {
	rep := threatReportFrom([]byte("not json"), []byte(""), nil, time.Now())
	if rep.OK {
		t.Fatalf("لازم يفشل: %+v", rep)
	}
	if rep.Why == "" {
		t.Fatal("لازم سبب واضح")
	}
}

// الواجهة: القسم موجود في الصحة، بيقرا من /api/threats، وبينطق «غير مسجل»،
// ومفيش فيه أي كلمة تطمين.
func TestThreatsSectionInPanel(t *testing.T) {
	html := readFileOrFail(t, "ui/index.html")
	for _, want := range []string{`id="threatscard"`, `id="bthreats"`, `id="threatslist"`, "سجل Defender المحلي"} {
		if !strings.Contains(html, want) {
			t.Fatalf("الصفحة ناقصة «%s»", want)
		}
	}
	js := readFileOrFail(t, "ui/app.js")
	for _, want := range []string{"/api/threats", "المصدر غير مسجل", "غير مسجل"} {
		if !strings.Contains(js, want) {
			t.Fatalf("الواجهة ناقصة «%s»", want)
		}
	}
	if strings.Contains(js, "آمن") && strings.Contains(js, "threats") {
		// ممنوع أي حكم تطمين في مسار التهديدات.
		start := strings.Index(js, "bthreats")
		if start > 0 && strings.Contains(js[start:start+2000], "آمن") {
			t.Fatal("مسار التهديدات فيه حكم تطمين")
		}
	}
}

// «امسحه»: بيظهر بس لو الملف لسه موجود، التأكيد جوه الصفحة، والنتيجة بتتقري
// من السجل بعد الأمر مش من نجاح الأمر.
func TestThreatRemovePathIsHonest(t *testing.T) {
	js := readFileOrFail(t, "ui/app.js")
	if !strings.Contains(js, "/api/threats/remove") {
		t.Fatal("الواجهة مش بتضرب endpoint الإزالة")
	}
	if !strings.Contains(js, "if (t.exists)") {
		t.Fatal("الزرار لازم يظهر بس لو الملف لسه موجود")
	}
	if !strings.Contains(js, "تأكيد إزالة التهديد") || !strings.Contains(js, "نعم، امسحه") {
		t.Fatal("التأكيد جوه الصفحة ناقص")
	}
	// ممنوع دايالوج متصفح في مسار الإزالة.
	start := strings.Index(js, "bthreats")
	if start < 0 {
		t.Fatal("مساحة التهديدات مش موجودة")
	}
	seg := js[start : start+4000]
	if strings.Contains(seg, "window.confirm") {
		t.Fatal("دايالوج المتصفح رجع في مسار إزالة التهديد")
	}
	// السيرفر: بيرفض من غير موافقة، وبيحتاج مدير، وبيتحقق من السجل بعد الأمر.
	src := readFileOrFail(t, "main.go")
	if !strings.Contains(src, "/api/threats/remove") {
		t.Fatal("مفيش endpoint للإزالة")
	}
	// 1.3.29: الصلاحية بقت بتمشي على جلسة المساعدة بأمر موقّع (اختباراتها في
	// tests_1329)، لكن الموافقة الصريحة شرط في المسار نفسه.
	route := readFileOrFail(t, "threat_remove_route.go")
	if !strings.Contains(route, "in.ThreatID <= 0 || !in.Confirmed") {
		t.Fatal("حماية الإزالة ناقصة (موافقة صريحة)")
	}
	if !strings.Contains(route, "if !isElevated()") || !strings.Contains(route, "helperRemoveThreat(") {
		t.Fatal("الإزالة من غير صلاحية لازم تمشي على جلسة موقّعة")
	}
	rm := readFileOrFail(t, "threats_remove_windows.go")
	if !strings.Contains(rm, "readThreatHistory(now)") {
		t.Fatal("النتيجة لازم تتقري من السجل بعد الأمر، مش من نجاح الأمر")
	}
	if !strings.Contains(rm, "Remove-MpThreat -ThreatID ") {
		t.Fatal("أمر الإزالة مش موجود")
	}
}
