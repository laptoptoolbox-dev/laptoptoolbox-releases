//go:build windows

package main

// 1.4.67: البناء لازم يبقى قابل للتكرار — نفس الشجرة + نفس الـtoolchain = نفس
// البصمة بالحرف. الاختبار بيبني مرتين: مرة في مجلد الشجرة، ومرة في نسخة من
// الشجرة في مسار مطلق مختلف، وبيفشل لو البصمتين اختلفوا. وبيتأكد إن الـtoolchain
// المثبّت في go.mod هو اللي بيبني فعلًا.

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// toolchainFromGoMod: بيقرا سطر toolchain من go.mod.
func toolchainFromGoMod(s string) string {
	for _, ln := range strings.Split(s, "\n") {
		f := strings.Fields(strings.TrimSpace(ln))
		if len(f) == 2 && f[0] == "toolchain" {
			return f[1]
		}
	}
	return ""
}

// copyTree: بينسخ الشجرة كلها (من غير .git و.github والملفات التنفيذية) في
// مسار مطلق مختلف — عشان يبان لو البناء بيتأثر بمكان الشجرة.
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		base := filepath.Base(p)
		if info.IsDir() {
			if base == ".git" || base == ".github" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if strings.HasSuffix(strings.ToLower(base), ".exe") {
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(filepath.Join(dst, rel))
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
	if err != nil {
		t.Fatalf("نسخ الشجرة: %v", err)
	}
}

func buildReleaseExe(t *testing.T, dir, out string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags",
		"-s -w -H=windowsgui -X main.defaultUpdateManifest="+releaseManifestURL, "-o", out, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=windows", "GOARCH=amd64")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("البناء في %s: %v\n%s", dir, err, firstN(string(b), 800))
	}
}

func goTool(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, firstN(string(b), 400))
	}
	return strings.TrimSpace(string(b))
}

// releaseManifestURL: عنوان المانيفست الحي. ثابت في الاختبار لأن الـtest binary
// نفسه مبنيش بـ-X، فـupdateManifestURL() بيرجع فاضي جواه.
const releaseManifestURL = "https://raw.githubusercontent.com/laptoptoolbox-dev/laptoptoolbox-releases/main/manifest.json"

func TestWindowsInstallReadersReproducibleBuild(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(wd, "go.mod"))
	if err != nil {
		t.Fatalf("قراءة go.mod: %v", err)
	}
	pin := toolchainFromGoMod(string(raw))
	got := goTool(t, wd, "env", "GOVERSION")
	if pin == "" {
		t.Fatalf("go.mod مفيهوش سطر toolchain — البناء مش مثبّت على أداة واحدة")
	}
	if got != pin {
		t.Fatalf("البناء شغّال بـ%s والـgo.mod مثبّت %s — التثبيت مش سارٍ", got, pin)
	}
	t.Logf("REPRO-TOOLCHAIN pinned=%s running=%s", pin, got)

	work := t.TempDir()
	first := filepath.Join(work, "a.exe")
	buildReleaseExe(t, wd, first)
	shaA, err := fileSHA256(first)
	if err != nil {
		t.Fatal(err)
	}

	tree := filepath.Join(work, "tree-elsewhere")
	if err := os.MkdirAll(tree, 0o755); err != nil {
		t.Fatal(err)
	}
	copyTree(t, wd, tree)
	second := filepath.Join(work, "b.exe")
	buildReleaseExe(t, tree, second)
	shaB, err := fileSHA256(second)
	if err != nil {
		t.Fatal(err)
	}

	st, _ := os.Stat(first)
	st2, _ := os.Stat(second)
	idA := goTool(t, wd, "tool", "buildid", first)
	idB := goTool(t, wd, "tool", "buildid", second)
	t.Logf("REPRO-A sha=%s size=%d buildid=%s", shaA, st.Size(), idA)
	t.Logf("REPRO-B sha=%s size=%d buildid=%s", shaB, st2.Size(), idB)
	if shaA != shaB {
		t.Fatalf("البناء مش قابل للتكرار: بصمتين مختلفتين لنفس الشجرة (%s ≠ %s)، الحجم %d ≠ %d، buildid %s ≠ %s",
			shaA, shaB, st.Size(), st2.Size(), idA, idB)
	}
	t.Logf("REAL-WINDOWS reproducible-build ok sha=%s size=%d toolchain=%s", shaA, st.Size(), pin)
}
