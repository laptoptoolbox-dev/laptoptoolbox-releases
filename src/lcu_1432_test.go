package main

import "testing"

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
	if minNeed > int64(3.5*float64(pkg)) {
		t.Fatalf("الحد الأدنى لسه بيمنع أجهزة معقولة: %d", minNeed)
	}
	if len(lcuSpaceDirs("C:/Windows/Temp/x.msu")) < 1 {
		t.Fatal("مفيش مكان بيتقاس")
	}
}
