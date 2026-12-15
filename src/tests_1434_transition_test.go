package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// 1) المانيفست المدمج لازم يطابق app.manifest — أي مستوى، مش requireAdministrator
// بالذات. 1.4.34 انتقالية بـasInvoker (عشان 1.4.31 يقدر يشغّلها)، و1.4.35
// بترجّع requireAdministrator — والقاعدة واحدة في الحالتين.
func TestEmbeddedManifestMatchesTextFile(t *testing.T) {
	man, err := os.ReadFile("app.manifest")
	if err != nil {
		t.Fatal(err)
	}
	want := manifestLevel(string(man))
	if want == "" {
		t.Fatal("app.manifest مفيهوش requestedExecutionLevel")
	}
	for _, f := range []string{"resource_windows_386.syso", "resource_windows_amd64.syso",
		"resource_windows_arm.syso", "resource_windows_arm64.syso"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if got := manifestLevel(string(b)); got != want {
			t.Fatalf("%s: المستوى المدمج %q مش زي app.manifest %q", f, got, want)
		}
	}
}

func manifestLevel(s string) string {
	i := strings.Index(s, `requestedExecutionLevel level="`)
	if i < 0 {
		return ""
	}
	rest := s[i+len(`requestedExecutionLevel level="`):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return ""
	}
	return rest[:j]
}

// 2) 1.4.34 لازم تبقى asInvoker — ده سبب وجودها. لو رجعت مرفوعة، مسار
// التحديث من 1.4.31 بيتكسر تاني بخطأ 740.
func TestTransitionalVersionIsAsInvoker(t *testing.T) {
	man, err := os.ReadFile("app.manifest")
	if err != nil {
		t.Fatal(err)
	}
	if manifestLevel(string(man)) != "asInvoker" {
		t.Fatal("1.4.34 لازم تكون asInvoker عشان 1.4.31 يقدر يشغّلها")
	}
}

// 3) قاعدة الرفع: مرة واحدة بس، ومفيش حلقة.
func TestShouldSelfElevateMatrix(t *testing.T) {
	cases := []struct{ elevated, attempted, want bool }{
		{false, false, true}, // عادي وأول محاولة: ارفع
		{true, false, false}, // مرفوع أصلًا: مفيش حاجة
		{false, true, false}, // محاولة اتمّت ولسه عادي (UAC اترفض): مفيش تانية
		{true, true, false},  // مرفوع: خلاص
	}
	for _, c := range cases {
		if got := shouldSelfElevate(c.elevated, c.attempted); got != c.want {
			t.Fatalf("elevated=%v attempted=%v: النتيجة %v مش %v", c.elevated, c.attempted, got, c.want)
		}
	}
}

// 4) لو الرفع فشل، البرنامج بيفضل شغال — مفيش خروج ولا إغلاق صامت.
func TestElevationFailureKeepsProgramRunning(t *testing.T) {
	b, err := os.ReadFile("selfelevate_1434.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if strings.Contains(src, "os.Exit") {
		t.Fatal("ملف الرفع فيه os.Exit — يعني إغلاق صامت لو UAC اترفض")
	}
	mb, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	msrc := string(mb)
	if !strings.Contains(msrc, "if maybeSelfElevate() {\n\t\treturn\n\t}") {
		t.Fatal("main مش بيخرج بعد ما يطلب النسخة المرفوعة")
	}
}

// 5) علامة «النسخة الجديدة قامت» بتتكتب بدري — من غيرها 1.4.31 بيعمل rollback
// لأنها بتستنى العلامة ٣٠ ثانية وإحنا بنقوم ونخرج عشان نرفع نفسنا.
func TestEarlyStartupMarkerWritten(t *testing.T) {
	dir := t.TempDir()
	old := dataDirPath()
	setDataDir(dir)
	defer setDataDir(old)
	if err := os.MkdirAll(updateDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	man, _ := json.Marshal(Manifest{Version: version})
	pl, _ := json.Marshal(updatePlan{Manifest: man, CurExe: "x", NewExe: "y"})
	if err := os.WriteFile(planPath(), pl, 0o600); err != nil {
		t.Fatal(err)
	}
	writeEarlyStartupMarker()
	if _, err := os.Stat(markerPath(updateDir(), version)); err != nil {
		t.Fatalf("العلامة مكتتبتش: %v", err)
	}
	// وخطة لإصدار تاني مش بتكتب علامة بالغلط.
	_ = os.Remove(markerPath(updateDir(), version))
	man2, _ := json.Marshal(Manifest{Version: "0.0.1"})
	pl2, _ := json.Marshal(updatePlan{Manifest: man2, CurExe: "x", NewExe: "y"})
	if err := os.WriteFile(planPath(), pl2, 0o600); err != nil {
		t.Fatal(err)
	}
	writeEarlyStartupMarker()
	if _, err := os.Stat(markerPath(updateDir(), version)); err == nil {
		t.Fatal("علامة اتكتبت لخطة إصدار مختلف")
	}
}
