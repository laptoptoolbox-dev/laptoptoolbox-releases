package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// حزمة التسليم ما فيهاش نواتج تشغيل: إعدادات، تقارير، أو حالة تشخيص.
func TestRepoHasNoRuntimeArtifacts(t *testing.T) {
	forbidden := []string{"config.json", "diag-last.json", "update-state.json", "device-memory.json", "app.log", "reports", "update", "tls"}
	for _, f := range forbidden {
		if _, err := os.Stat(filepath.Join(".", f)); err == nil {
			t.Fatalf("ملف تشغيل اتساب في جذر المشروع: %s", f)
		}
	}
}

// TestMain: كل الاختبارات بتكتب في مجلد مؤقت، مش في مجلد المشروع.
func TestMain(m *testing.M) {
	// مفتاح اختبار واحد للتشغيل كله، بدل المفتاح المثبّت في البرنامج.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err == nil {
		testPriv = priv
		updatePubKey = base64.StdEncoding.EncodeToString(pub)
	}
	// س١: مفتاح تاني مستقل لأوامر القناة — مش نفس مفتاح التحديث.
	// 1.3.8: المفتاح العام للقناة مش في الكود؛ في التشغيل بييجي من المانيفست،
	// وفي الاختبارات بنحطه في المتغير ده.
	cpub, cpriv, cerr := ed25519.GenerateKey(rand.Reader)
	if cerr == nil {
		testCmdPriv = cpriv
		chanPubTest = base64.StdEncoding.EncodeToString(cpub)
	}
	dir, err := os.MkdirTemp("", "ltb-test-*")
	if err == nil {
		setDataDir(dir)
	}
	code := m.Run()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}

// ممنوع يرجع أي كود رفع صلاحيات أو تشغيل ابن بصلاحية مدير.
// 1.3.17: رفع الصلاحية بقى مسموح، لكن بشروط: مفيش رفع تلقائي، والرفع بيحصل
// بضغطة المستخدم على زر واحد بس، وبواجهة ويندوز الرسمية (runas).
func TestElevationOnlyThroughUserClick(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	callers := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, pat := range []string{"-Verb RunAs", "adminChild", "--clean-admin"} {
			if strings.Contains(src, pat) {
				t.Fatalf("%s بيرفع الصلاحية بطريقة تانية غير runas: %q", f, pat)
			}
		}
		callers += strings.Count(src, "relaunchElevatedDetailed(exe, os.Args[1:])")
	}
	if callers != 1 {
		t.Fatalf("عدد أماكن استدعاء رفع الصلاحية %d، لازم 1 (جوه elevateSelf)", callers)
	}
	reg, err := os.ReadFile("startup_register.go")
	if err != nil {
		t.Fatal(err)
	}
	// 1.4.32: المسار موجود للتوافق، بس مابيفتحش نسخة تانية — بيرد بسبب واضح.
	if !strings.Contains(string(reg), `"/api/elevate"`) {
		t.Fatal("مفيش رد واضح على /api/elevate")
	}
	if strings.Contains(string(reg), "elevateSelf()") {
		t.Fatal("مسار /api/elevate لسه بيفتح نسخة مرفوعة تانية")
	}
	mainSrc, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mainSrc), "elevateSelf()") {
		t.Fatal("البرنامج بيرفع نفسه تلقائي عند بدء التشغيل — لازم ضغطة المستخدم")
	}
}
