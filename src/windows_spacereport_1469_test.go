//go:build windows

package main

// 1.4.69: تقرير المساحة لازم يطلع لوحده في أول تشغيل على ويندوز حقيقي — من غير
// أي ضغطة ومن غير القناة. الاختبار بيشغّل البرنامج على مجلد بيانات فاضي،
// وبيتأكد إن الملف اتكتب بأرقام مقيسة (مش أصفار) وإن السجل فيه space-report.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsInstallReadersSpaceReport(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	work := t.TempDir()
	data := filepath.Join(work, "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	oldDir := dataDirPath()
	setDataDir(data)
	t.Cleanup(func() { setDataDir(oldDir) })
	killByName(t, "LaptopToolbox.exe")
	killByName(t, "app.exe")

	app := filepath.Join(data, "app.exe")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	_ = self
	build := filepath.Join(work, "probe.exe")
	cmd := exec.Command("go", "build", "-ldflags", "-X main.version=1.4.69", "-o", build, ".")
	wd, _ := os.Getwd()
	cmd.Dir = wd
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("بناء البرنامج: %v\n%s", err, firstN(string(b), 500))
	}
	if err := copySelfVerified(build, app); err != nil {
		t.Fatalf("تحضير البرنامج: %v", err)
	}

	proc := exec.Command(app)
	proc.Env = append(os.Environ(), "LTB_DATA_DIR="+data)
	if err := proc.Start(); err != nil {
		t.Fatalf("تشغيل البرنامج: %v", err)
	}
	t.Cleanup(func() {
		killByName(t, "app.exe")
		_ = proc.Process.Kill()
		_, _ = proc.Process.Wait()
		time.Sleep(2 * time.Second)
	})

	rep := filepath.Join(data, "space-report.json")
	var raw []byte
	for i := 0; i < 240; i++ {
		if b, err := os.ReadFile(rep); err == nil && len(b) > 0 {
			raw = b
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if raw == nil {
		t.Fatal("تقرير المساحة ما اتكتبش في أول تشغيل")
	}
	var r spaceReport1469
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatalf("تقرير المساحة مش JSON سليم: %v", err)
	}
	if len(r.Drives) < 2 {
		t.Fatalf("التقرير مالوش قرصين: %+v", r.Drives)
	}
	c, d := r.Drives[0], r.Drives[1]
	if !c.Measured || c.Total <= 0 || c.Free <= 0 || c.Free > c.Total {
		t.Fatalf("قراءة C مش سليمة: %+v", c)
	}
	if !d.Measured || d.Total <= 0 {
		t.Logf("SPACE-D not measured (قد يكون مفيش قرص D على الرنر): %+v", d)
	}
	measured := 0
	for _, it := range r.Items {
		if it.Measured {
			measured++
		}
	}
	if !r.NeededMeasured || !r.ShortMeasured {
		t.Fatalf("C مقاس على الرنر، فلازم needed/short يكونوا مقاسين: %+v", r)
	}
	if measured < 2 {
		t.Fatalf("بنود مقيسة قليلة جدًا (%d) — التقرير مش بيعمل حاجة", measured)
	}
	if r.Moveable < 0 {
		t.Fatalf("مجموع النقل سالب")
	}
	t.Logf("SPACE-REPORT c_free=%d c_total=%d d_free=%d d_total=%d items=%d measured=%d moveable=%d needed=%d short=%d",
		c.Free, c.Total, d.Free, d.Total, len(r.Items), measured, r.Moveable, r.Needed, r.Short)

	// والسجل لازم يقول إن التقرير اتعمل.
	logPath := filepath.Join(data, "app.log")
	found := false
	if b, err := os.ReadFile(logPath); err == nil {
		found = len(b) > 0 && strings.Contains(string(b), "space-report")
	}
	if !found {
		t.Fatal("السجل مافيهوش سطر space-report")
	}
	t.Logf("REAL-WINDOWS space-report ok c_free_gb=%.2f moveable_gb=%.2f short_gb=%.2f",
		float64(c.Free)/(1<<30), float64(r.Moveable)/(1<<30), float64(r.Short)/(1<<30))
}
