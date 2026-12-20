//go:build windows

package main

// 1.4.58 (مراجعة QA): إثبات حقيقي على ويندوز — مش اختبار شكلي.
// بيتبني على windows-latest في GitHub Actions (workflows/cleaner-windows.yml).
//
// بيعمل شجرة مؤقتة بأحجام معروفة، بينضّفها بالكود نفسه، وبيتأكد:
//  ١) الفاضي بالبايت = مجموع أحجام الملفات بالظبط (مش صفر).
//  ٢) ملف ماسكه عملية تانية بيتخطى وبيتسجل، ومابيتحذفش.
//  ٣) تنظيف تاني في نفس الوقت بيترفض باسم المورد.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanerRealWindows(t *testing.T) {
	runCleanerRealWindows(t)
}

// runCleanerRealWindows: بيتنده من TestCleanerRealWindows وكمان من
// TestWindowsInstallReaders (اللي بيتشغّل في الوركفلاو الحالية على
// windows-latest)، عشان الإثبات يطلع من عدّاء ويندوز حقيقي.
func runCleanerRealWindows(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	tmp := filepath.Join(home, "AppData", "Local", "Temp")
	if err := os.MkdirAll(filepath.Join(tmp, "nested", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	setTempAll(t, tmp)

	const mb = 1024 * 1024
	mk := func(rel string, size int) string {
		p := filepath.Join(tmp, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mk("a.tmp", 1*mb)
	mk("b.tmp", 2*mb)
	mk(filepath.Join("nested", "deep", "c.tmp"), 3*mb)

	// ملف مفتوح بمشاركة صفر: محدش يقدر يفتحه ولا يمسحه، فبيتخطى وبيتسجل.
	// ملف في مجلد البرنامج نفسه جوه TEMP (تنزيل تحديث) — لازم يفضل موجود.
	cab := mk(filepath.Join("LaptopToolbox-updates", "windows-lcu.cab"), 1*mb)

	locked := mk("locked.tmp", 1*mb)
	h, herr := lockFileExclusive(locked)
	if herr != nil {
		t.Fatalf("مقدرتش أفتح الملف بمشاركة صفر: %v", herr)
	}
	defer closeLocked(h)

	it, ok := findItem("usertemp")
	if !ok {
		t.Fatal("بند usertemp مش موجود")
	}

	// تنظيف متزامن تاني بيترفض.
	held := cleanOpToken()
	if err := resClaim("clean-apply", held); err != nil {
		t.Fatalf("الحجز الأول فشل: %v", err)
	}
	second := runCleanItemOwned(it, cleanOpToken())
	resRelease("clean-apply", held)
	if second.OK || !strings.Contains(second.Reason, "المورد") {
		t.Fatalf("تنظيف متزامن ماترفضش: ok=%v reason=%q", second.OK, second.Reason)
	}

	out := runCleanItem(it)
	t.Logf("MEASURED freed=%d deleted=%d skipped=%d left=%d fails=%v", out.Freed, out.Deleted, out.Failed, out.Left, out.Fails)
	const want = int64(6 * mb) // a + b + c فقط
	if out.Freed == 0 {
		t.Fatalf("التنظيف رجّع صفر بايت — العيب الأصلي لسه موجود")
	}
	if out.Freed != want {
		t.Fatalf("الفاضي %d بايت، والمتوقع %d", out.Freed, want)
	}
	if out.Deleted != 3 {
		t.Fatalf("اتمسح %d ملف، والمتوقع ٣", out.Deleted)
	}
	// 1.4.58: المتوقع تخطي ملفين — المفتوح، وملف تنزيل التحديث جوه مجلد البرنامج.
	if out.Failed != 2 {
		t.Fatalf("اتخطى %d ملف، والمتوقع ٢ (المفتوح + مجلد البرنامج)", out.Failed)
	}
	if _, err := os.Stat(cab); err != nil {
		t.Fatalf("ملف تنزيل التحديث اتمسح — المفروض يتخطى")
	}
	if _, err := os.Stat(locked); err != nil {
		t.Fatalf("الملف المفتوح اتمسح — المفروض يتخطى")
	}
	t.Logf("REAL-WINDOWS freed=%d deleted=%d skipped=%d reasons=%v", out.Freed, out.Deleted, out.Failed, out.Fails)
}
