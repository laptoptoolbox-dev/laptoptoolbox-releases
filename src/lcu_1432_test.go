package main

import (
	"strings"
	"testing"
)

// 1.4.32: فحص المساحة لازم يحسب قمّة الاستهلاك (تنزيل + نسخة + فك الحزمة)،
// مش حجم الملف بس. الحزمة الحقيقية KB5143583 حجمها 1,033,700,528 بايت.
func TestLCUPeakNeedCoversDownloadCopyAndExpand(t *testing.T) {
	const pkg = int64(1033700528)
	// ملاحظة البوابة: الرقم الواحد المتحفظ (4× + جيجا = 4.85 جيجا) كان هيرفض
	// تحديث ويندوز على أي جهاز أقل من كده، والرفض مش مبرر. بقى فيه رقمين:
	// حد أدنى للبدء، وقمّة للتحذير.
	minNeed := lcuMinNeed(pkg)
	peak := lcuPeakNeed(pkg)
	if minNeed < pkg+(512<<20) {
		t.Fatalf("الحد الأدنى أقل من حجم الحزمة + هامش: %d", minNeed)
	}
	if minNeed >= peak {
		t.Fatalf("الحد الأدنى مش أصغر من القمّة: %d / %d", minNeed, peak)
	}
	if peak > 4*pkg {
		t.Fatalf("القمّة رجعت للرقم المتحفظ القديم: %d", peak)
	}
	// البوابة: التست كان بيمرّ لو الحد الأدنى رجع 1×. الأرقام مثبّتة بالصيغة
	// بالظبط، مش بمدى.
	if want := 2*pkg + (512 << 20); minNeed != want {
		t.Fatalf("الحد الأدنى لازم 2x + 512 ميجا = %d، عندنا %d", want, minNeed)
	}
	if want := 3*pkg + (512 << 20); peak != want {
		t.Fatalf("القمة لازم 3x + 512 ميجا = %d، عندنا %d", want, peak)
	}
	if len(lcuSpaceDirs("C:/Windows/Temp/x.msu")) < 1 {
		t.Fatal("مفيش مكان بيتقاس")
	}
}

// تحذير المساحة لازم يوصل للمستخدم في نص القناة، مش يتخزن في الحالة وبس.
func TestLCUSpaceNoteReachesChannelText(t *testing.T) {
	sum := map[string]any{"spaceNote": "المساحة الفاضية 3.2 جيجا، والتحديث ممكن يحتاج 3.6 جيجا"}
	got := lcuSpaceNote(sum)
	if !strings.Contains(got, "3.2") || !strings.Contains(got, "3.6") {
		t.Fatalf("التحذير مش واصل بالنص: %q", got)
	}
	if lcuSpaceNote(map[string]any{}) != "" {
		t.Fatal("تحذير فاضي بيطلع لما مفيش تحذير")
	}
	lcuSet(func(s *lcuState) { s.SpaceNote = "مساحة ضيقة: 3.2 من 3.6 جيجا" })
	p := lcuProgressPayload()
	if note, _ := p["spaceNote"].(string); !strings.Contains(note, "3.6") {
		t.Fatalf("lcu-progress مش بيرجّع التحذير: %v", p["spaceNote"])
	}
	lcuSet(func(s *lcuState) { s.SpaceNote = "" })
}
