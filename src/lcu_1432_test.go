package main

import "testing"

// 1.4.32: فحص المساحة لازم يحسب قمّة الاستهلاك (تنزيل + نسخة + فك الحزمة)،
// مش حجم الملف بس. الحزمة الحقيقية KB5143583 حجمها 1,033,700,528 بايت.
func TestLCUPeakNeedCoversDownloadCopyAndExpand(t *testing.T) {
	const pkg = int64(1033700528)
	need := lcuPeakNeed(pkg)
	if need <= 3*pkg {
		t.Fatalf("الحساب مش مغطي التنزيل + النسخة + الفك: محتاج %d مقابل %d", need, 3*pkg)
	}
	if need < pkg+(1<<30) {
		t.Fatalf("الحساب أقل من حجم الملف + هامش جيجا: %d", need)
	}
	// 1.4.31 كان بيحسب حجم الملف + ٥١٢ ميجا — الحساب ده كان بيعدّي والجهاز
	// بيفضل بمساحة مش كفاية. لازم يبقى أكبر منه بفرق واضح.
	oldNeed := pkg + (512 << 20)
	if need-oldNeed < 2*pkg {
		t.Fatalf("الفرق عن حساب 1.4.31 صغير: %d", need-oldNeed)
	}
	if len(lcuSpaceDirs("C:/Windows/Temp/x.msu")) < 1 {
		t.Fatal("مفيش مكان بيتقاس")
	}
}
