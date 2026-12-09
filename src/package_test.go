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
func TestNoElevationCode(t *testing.T) {
	bad := []string{"--clean-admin", "adminChild", "-Verb RunAs", "ShellExecute", "runas"}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, pat := range bad {
			if strings.Contains(src, pat) {
				t.Fatalf("%s فيه كود رفع صلاحيات: %q", f, pat)
			}
		}
	}
}
