package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCleanCanApplyIsHonest: «قابل للتنفيذ» معناها البرنامج يقدر يقيسه ويحذفه فعلًا.
func TestCleanCanApplyIsHonest(t *testing.T) {
	// بند مؤقتاته متحوّلة لمكان خطر (جوه المستندات): مش قابل للتنفيذ، والسبب مكتوب.
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("TMPDIR", filepath.Join(home, "Documents", "Temp"))
	danger, ok := findItem("usertemp")
	if !ok {
		t.Fatal("بند المؤقتات مش موجود")
	}
	if can, why := cleanCanApply(danger, true); can || why == "" {
		t.Fatalf("بند بمسار خطر اتقال عنه قابل للتنفيذ: can=%v why=%q", can, why)
	}
	// البند القياسي (%LOCALAPPDATA%\Temp): قابل للتنفيذ.
	lad := t.TempDir()
	t.Setenv("LOCALAPPDATA", lad)
	t.Setenv("TMPDIR", filepath.Join(lad, "Temp"))
	if err := os.MkdirAll(filepath.Join(lad, "Temp"), 0o755); err != nil {
		t.Fatal(err)
	}
	std, ok := findItem("usertemp")
	if !ok {
		t.Fatal("بند المؤقتات مش موجود")
	}
	if can, why := cleanCanApply(std, true); !can {
		t.Fatalf("البند القياسي اترفض: %q (المسار %q)", why, std.Root)
	}
	// الإداري من غير رفع: مرفوض بسببه.
	if can, why := cleanCanApply(cleanItem{ID: "wintemp", Name: "w", Root: "/x/y/z", Admin: true}, false); can || !strings.Contains(why, "صلاحية") {
		t.Fatalf("بند إداري من غير رفع: can=%v why=%q", can, why)
	}
	// السلة: غير قابلة للتراجع.
	if can, why := cleanCanApply(cleanItem{ID: "recycle", Special: "recycle", Strong: true}, true); can || why == "" {
		t.Fatalf("السلة: can=%v why=%q", can, why)
	}
	// Windows.old: ممنوعة من القناة نهائيًا.
	if can, why := cleanCanApply(cleanItem{ID: "windowsold", Root: "/x/Windows.old", Admin: true, WholeDir: true, Strong: true}, true); can || !strings.Contains(why, "داخل البرنامج") {
		t.Fatalf("Windows.old: can=%v why=%q", can, why)
	}
}

// TestBigItemsGetLongerCap: التلاتة الكبيرة سقفها ٦٠ ثانية، والباقي ٢٥.
func TestBigItemsGetLongerCap(t *testing.T) {
	for _, id := range []string{"windowsold", "bt", "delivopt"} {
		if got := cleanItemCap(cleanItem{ID: id}); got != cleanCapBig {
			t.Fatalf("%s سقفه %v", id, got)
		}
	}
	for _, id := range []string{"usertemp", "wintemp", "swdist", "recycle"} {
		if got := cleanItemCap(cleanItem{ID: id}); got != cleanCapDefault {
			t.Fatalf("%s سقفه %v", id, got)
		}
	}
}

// TestScanWhyUnknownNamesPermission: فشل القياس على بند إداري بيقول صلاحية، مش «مفيش مجلد».
func TestScanWhyUnknownNamesPermission(t *testing.T) {
	admin := cleanItem{ID: "wintemp", Admin: true}
	if got := scanWhyUnknown(admin, true); !strings.Contains(got, "صلاحية") {
		t.Fatalf("سبب فشل القياس على بند إداري: %q", got)
	}
	if got := scanWhyUnknown(admin, false); !strings.Contains(got, "مش موجود") {
		t.Fatalf("سبب بند مش موجود: %q", got)
	}
	if got := scanWhyUnknown(cleanItem{ID: "usertemp"}, true); strings.Contains(got, "صلاحية") {
		t.Fatalf("بند عادي اتقال عنه صلاحية: %q", got)
	}
}

// TestDelivoptIsUnitItem: Delivery Optimization بيتشال كوحدة واحدة زي Windows.old.
func TestDelivoptIsUnitItem(t *testing.T) {
	src, err := os.ReadFile("clean.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), `out.Unit = it.WholeDir || it.Special == "delivopt"`) {
		t.Fatal("Delivery Optimization مش داخل في علم الوحدة")
	}
	_ = time.Now()
}

// TestRealTempPathIsUsed: مسار TEMP الفعلي على الجهاز بيتقاس ويتحذف،
// طالما آمن — مش لازم يبقى %LOCALAPPDATA%\Temp بالحرف.
func TestRealTempPathIsUsed(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "MyOwnTemp")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOCALAPPDATA", filepath.Join(base, "AppData", "Local"))
	t.Setenv("TMPDIR", real)
	it, ok := findItem("usertemp")
	if !ok {
		t.Fatal("بند المؤقتات مش موجود")
	}
	if !strings.EqualFold(filepath.Clean(it.Root), filepath.Clean(real)) {
		t.Fatalf("البند بياخد مسار %q بدل المسار الفعلي %q", it.Root, real)
	}
	if can, why := cleanCanApply(it, true); !can {
		t.Fatalf("مسار TEMP الفعلي اترفض: %q", why)
	}
}

// TestTempPathSafetyRefusesDangerous: المسار الفعلي بيتقبل، بس مش أي مسار.
func TestTempPathSafetyRefusesDangerous(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("SystemRoot", filepath.Join(home, "Windows"))
	for _, bad := range []string{
		"C:\\",
		"C:\\Temp", // مستوى واحد تحت القرص
		filepath.Join(home, "Documents", "Temp"),
		filepath.Join(home, "Downloads"),
		filepath.Join(home, "OneDrive", "Temp"),
		filepath.Join(home, "Windows"),
		home,
	} {
		if tempPathSafe(bad) {
			t.Fatalf("مسار خطر اتقبل: %q", bad)
		}
	}
	if !tempPathSafe(filepath.Join(home, "AppData", "Local", "Temp")) {
		t.Fatal("المسار القياسي اترفض")
	}
}
