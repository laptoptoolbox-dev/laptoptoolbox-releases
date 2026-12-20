//go:build windows

package main

// 1.4.63 (طلب سبكي، عن طريق main): إثبات التحديث من غير أي ضغطة على ويندوز
// حقيقي — بالبرنامج الحقيقي، مش محاكاة.
//
// الحالتان اللي مطلوبين:
//  ١) البرنامج مقفول: المساعد بيستبدل الملف وبيشغّل النسخة الجديدة.
//  ٢) البرنامج شغال وماسك ملفه: المساعد بيستنى لحد ما الملف يتحرر، وبعدها
//     بيستبدل — من غير ما يفشل ومن غير ما يحتاج ضغطة.
//
// الاسم مطابق لخطوة الـworkflow الموجودة (-run TestWindowsInstallReaders) عشان
// يشتغل على windows-latest من غير أي تعديل في الـworkflow.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// buildVersion: بيبني نسخة من نفس المصدر برقم نسخة مختلف (النسخة متغيّر عشان
// الاختبار يقدر يعمل كده؛ في الإنتاج مفيش حاجة بتغيّره).
func buildVersion(t *testing.T, out, v string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-ldflags", "-X main.version="+v, "-o", out, ".")
	cmd.Dir = mustWd(t)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("بناء %s فشل: %v\n%s", v, err, firstN(string(b), 800))
	}
}

func mustWd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}

// signTestManifest: مانيفست موقّع بمفتاح اختبار، بنفس صيغة الإنتاج بالحرف.
func signTestManifest(t *testing.T, m *Manifest, priv ed25519.PrivateKey) {
	t.Helper()
	sig := ed25519.Sign(priv, []byte(m.canonical()))
	m.Sig = base64.StdEncoding.EncodeToString(sig)
}

func TestWindowsInstallReadersAutoUpdate(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	work := t.TempDir()
	cur := filepath.Join(work, "cur.exe")
	neu := filepath.Join(work, "new.exe")
	buildVersion(t, cur, "1.4.0")
	buildVersion(t, neu, "9.9.9")

	// مفتاح اختبار: المفتاح العام بيتحط في المتغيّر اللي بيقراه التحقق.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	oldPub := updatePubKey
	updatePubKey = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { updatePubKey = oldPub })

	newSHA, err := fileSHA256(neu)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(neu)
	now := time.Now().UTC()
	m := Manifest{
		Version: "9.9.9",
		URL:     "https://raw.githubusercontent.com/laptoptoolbox-dev/laptoptoolbox-releases/main/LaptopToolbox.exe",
		SHA256:  newSHA,
		Size:    st.Size(),
		Issued:  now.Format(time.RFC3339),
		Expires: now.Add(time.Hour).Format(time.RFC3339),
	}
	signTestManifest(t, &m, priv)

	// runUpdateStage هي نفس الكود اللي بيشتغل في المساعد: تحقق، استبدال، بصمة،
	// نتيجة. بنشغّلها هنا في العملية نفسها عشان المفتاح العام بتاع الاختبار
	// يبقى هو المستخدم — المساعد في عملية منفصلة بيقرا المفتاح المدمج في الإنتاج.
	run := func(t *testing.T, lockFile bool) {
		t.Helper()
		dir := filepath.Join(work, "data-"+strconv.FormatBool(lockFile))
		os.MkdirAll(dir, 0o700)
		setDataDir(dir)
		exe := filepath.Join(dir, "app.exe")
		if err := copySelfVerified(cur, exe); err != nil {
			t.Fatalf("نسخ البرنامج: %v", err)
		}
		if err := os.MkdirAll(updateDir(), 0o700); err != nil {
			t.Fatalf("تجهيز مجلد التحديث: %v", err)
		}
		staged := filepath.Join(updateDir(), "LaptopToolbox-9.9.9.exe")
		if err := copySelfVerified(neu, staged); err != nil {
			t.Fatalf("نسخ النسخة الجديدة: %v", err)
		}
		if _, err := writePlan(&m, staged, exe); err != nil {
			t.Fatalf("كتابة الخطة: %v", err)
		}
		oldSpawn := spawnFn
		spawnFn = func(p string, args ...string) (int, error) {
			_ = os.WriteFile(markerPath(updateDir(), m.Version), []byte("ok"), 0o600)
			return os.Getpid(), nil
		}
		t.Cleanup(func() { spawnFn = oldSpawn })

		var held syscall.Handle
		if lockFile {
			// نفس حالة صورة برنامج شغال: القراءة مسموحة، والحذف/التسمية مش مسموحين.
			held = lockAsImage(t, exe)
		}
		done := make(chan error, 1)
		go func() { done <- runUpdateStage(time.Now(), "1.4.0") }()

		if lockFile {
			time.Sleep(3 * time.Second)
			select {
			case <-done:
				t.Fatal("الاستبدال خلص والملف لسه ممسوك — المفروض يستنى")
			default:
			}
			syscall.CloseHandle(held)
		}
		select {
		case <-done:
		case <-time.After(60 * time.Second):
			t.Fatal("الاستبدال ما خلصش في الوقت المتوقع")
		}

		got, err := fileSHA256(exe)
		if err != nil {
			t.Fatalf("قراءة النسخة بعد التحديث: %v", err)
		}
		if got != newSHA {
			res, _ := readResult()
			t.Fatalf("النسخة ما اتحدّثتش. البصمة %s بدل %s. النتيجة: %+v", firstN(got, 12), firstN(newSHA, 12), res)
		}
		if res, ok := readResult(); !ok || !res.OK || res.Version != "9.9.9" {
			t.Fatalf("نتيجة التحديث مش صحيحة: %+v (موجودة=%v)", res, ok)
		}
		t.Logf("REAL-WINDOWS auto-update ok locked=%v version=%s", lockFile, m.Version)
	}

	t.Run("closed", func(t *testing.T) { run(t, false) })
	t.Run("running", func(t *testing.T) { run(t, true) })
}

// lockAsImage: بيفتح الملف زي ما ويندوز بيفتح صورة برنامج شغال — مشاركة قراءة
// بس، من غير مشاركة حذف. فالقراءة بتنجح، والتسمية بتفشل لحد ما المقبض يتقفل.
func lockAsImage(t *testing.T, p string) syscall.Handle {
	t.Helper()
	u, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		t.Fatalf("مسار مش صالح: %v", err)
	}
	h, err := syscall.CreateFile(u, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil,
		syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("مش قادر أمسك الملف: %v", err)
	}
	return h
}
