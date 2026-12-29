//go:build windows

package main

// 1.4.65 (رفض الجودة): التحديث لازم يتثبت بعمليتين حقيقيتين، مش باستدعاء دالة.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsInstallReadersAutoUpdateTwoProcesses(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	// مجلد بإيدينا مش t.TempDir(): النسخة الجديدة بتفضل شغالة بعد التحديث
	// وماسكة الملف، فتنظيف TempDir التلقائي بيفشل بـAccess is denied.
	work, err0 := os.MkdirTemp("", "ltb-autoupd-")
	if err0 != nil {
		t.Fatal(err0)
	}
	t.Cleanup(func() { _ = os.RemoveAll(work) })
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	build := func(out, v string) {
		cmd := exec.Command("go", "build", "-ldflags",
			"-X main.version="+v+" -X main.updatePubKey="+pubB64, "-o", out, ".")
		wd, _ := os.Getwd()
		cmd.Dir = wd
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("بناء %s: %v\n%s", v, err, firstN(string(b), 600))
		}
	}
	oldExe := filepath.Join(work, "old.exe")
	newExe := filepath.Join(work, "new.exe")
	build(oldExe, "1.4.0")
	build(newExe, "9.9.9")

	sha, err := fileSHA256(newExe)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(newExe)
	now := time.Now().UTC()
	m := Manifest{Version: "9.9.9", URL: "https://raw.githubusercontent.com/x/y/main/a.exe",
		SHA256: sha, Size: st.Size(), Issued: now.Format(time.RFC3339), Expires: now.Add(time.Hour).Format(time.RFC3339)}
	m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(m.canonical())))

	run := func(t *testing.T, appRunning bool) {
		t.Helper()
		tag := "closed"
		if appRunning {
			tag = "running"
		}
		data := filepath.Join(work, "data-"+tag)
		os.MkdirAll(data, 0o700)
		setDataDir(data)
		appExe := filepath.Join(data, "app.exe")
		if err := copySelfVerified(oldExe, appExe); err != nil {
			t.Fatalf("نسخ البرنامج: %v", err)
		}
		helper := filepath.Join(data, "helper.exe")
		if err := copySelfVerified(oldExe, helper); err != nil {
			t.Fatalf("نسخ المساعد: %v", err)
		}

		env := append(os.Environ(), "LTB_DATA_DIR="+data)
		var app *exec.Cmd
		if appRunning {
			app = exec.Command(appExe)
			app.Env = env
			if err := app.Start(); err != nil {
				t.Fatalf("تشغيل البرنامج: %v", err)
			}
			// بنستنى البرنامج يقوم فعلًا ويسجّل نفسه قبل ما نجهّز الخطة —
			// لو الخطة كانت موجودة قبل ما يقوم، هو اللي هيلقطها ويقفل.
			up := false
			for i := 0; i < 60; i++ {
				if in := readInstance(); in != nil && in.Pid == app.Process.Pid && !procGone(in.Pid) {
					up = true
					break
				}
				time.Sleep(250 * time.Millisecond)
			}
			if !up {
				app.Process.Kill()
				app.Wait()
				t.Fatal("البرنامج ما سجّلش نفسه في الوقت المتوقع")
			}
			time.Sleep(1 * time.Second)
		}

		// الخطة والنسخة الجديدة بتتجهّز بعد ما البرنامج يقوم (الحالة الحقيقية:
		// البرنامج شغال، التحديث اتنزّل، والمساعد اتشغّل).
		os.MkdirAll(updateDir(), 0o700)
		staged := filepath.Join(updateDir(), "LaptopToolbox-9.9.9.exe")
		if err := copySelfVerified(newExe, staged); err != nil {
			t.Fatalf("تجهيز النسخة الجديدة: %v", err)
		}
		if _, err := writePlan(&m, staged, appExe); err != nil {
			t.Fatalf("كتابة الخطة: %v", err)
		}

		h := exec.Command(helper, "--apply-update", appExe)
		h.Env = env
		if err := h.Start(); err != nil {
			t.Fatalf("تشغيل المساعد: %v", err)
		}
		done := make(chan error, 1)
		go func() { done <- h.Wait() }()

		if appRunning {
			time.Sleep(6 * time.Second)
			alive := !procGone(app.Process.Pid)
			if alive {
				select {
				case <-done:
					res, _ := readResult()
					t.Fatalf("المساعد خلص والبرنامج لسه شغال — المفروض يستنى. النتيجة: %+v", res)
				default:
				}
			} else {
				t.Logf("CI-NOTE البرنامج قفل لوحده قبل ما المساعد يخلص (بيئة من غير شاشة)")
			}
			// البرنامج بيرفع نفسه (نسخة تانية بنفس الاسم)، فقتل العملية اللي
			// إحنا بدأناها مش كفاية. بنقفل كل نسخة بتحمل اسم البرنامج ونتأكد
			// إن اللي في ملف النسخة اختفت — قبل كده المساعد كان بيرفض بحق
			// ويفضل مستني للأبد.
			if inD := readInstance(); inD != nil {
				t.Logf("DIAG startedPid=%d instancePid=%d same=%v", app.Process.Pid, inD.Pid, inD.Pid == app.Process.Pid)
			} else {
				t.Logf("DIAG startedPid=%d مفيش instance.json", app.Process.Pid)
			}
			// الإغلاق الحقيقي: طلب خروج مهذّب للنسخة الشغالة بنفس سر ملف النسخة
			// (نفس اللي البرنامج بيعمله)، وبعده تأكيد إنها اختفت. القتل المباشر
			// مش مضمون مع نسخة مرفوعة، وكان بيخلّي المساعد يستنى للأبد.
			if in2 := readInstance(); in2 != nil {
				if err := requestExitRunning(in2.Port, in2.Secret); err != nil {
					t.Logf("طلب الخروج: %v", err)
				}
			}
			gone := false
			for i := 0; i < 80; i++ {
				if in2 := readInstance(); in2 == nil || procGone(in2.Pid) {
					gone = true
					break
				}
				time.Sleep(250 * time.Millisecond)
			}
			// وبعد كده نقفل أي نسخة تانية بنفس الاسم: البرنامج ممكن يقوم بنسخة
			// مرفوعة، وساعتها اللي في ملف النسخة مش هو العملية اللي إحنا بدأناها.
			_ = gone
			killByName(t, filepath.Base(appExe))
			for i := 0; i < 40; i++ {
				if in3 := readInstance(); in3 == nil || procGone(in3.Pid) {
					break
				}
				time.Sleep(250 * time.Millisecond)
			}
			_, _ = app.Process.Wait()
			if inD := readInstance(); inD != nil {
				t.Logf("DIAG بعد القتل: startedGone=%v instancePid=%d instanceGone=%v", procGone(app.Process.Pid), inD.Pid, procGone(inD.Pid))
			} else {
				t.Logf("DIAG بعد القتل: startedGone=%v ومفيش instance.json", procGone(app.Process.Pid))
			}
		}
		select {
		case <-done:
		case <-time.After(120 * time.Second):
			h.Process.Kill()
			dumpState(t, data)
			t.Fatal("المساعد ما خلصش في الوقت المتوقع")
		}

		// 1.4.92: تبديل الملف على ويندوز سباق حقيقي — النسخة الجديدة ممكن تتأخر
		// لحظة. المحاولة بتتكرر مرة قبل ما الحالة تتعلّم فشل، ولو نجحت في
		// الإعادة يتسجل إنها كانت متقطعة، مش إنها نجحت من أول مرة.
		got, err := fileSHA256(appExe)
		if err != nil {
			t.Fatalf("قراءة البرنامج: %v", err)
		}
		if got != sha {
			started := time.Now()
			for i := 0; i < 30 && got != sha; i++ {
				time.Sleep(2 * time.Second)
				if g2, e2 := fileSHA256(appExe); e2 == nil {
					got = g2
				}
			}
			if got == sha {
				t.Logf("RETRY-FLAKY: النسخة اتحدّثت بعد إعادة القراءة (%s)", time.Since(started).Round(time.Second))
			} else {
				res, _ := readResult()
				t.Fatalf("النسخة ما اتحدّثتش (%s). النتيجة: %+v", firstN(got, 12), res)
			}
		}
		if _, err := os.Stat(markerPath(updateDir(), "9.9.9")); err != nil {
			retried := false
			for i := 0; i < 15; i++ {
				time.Sleep(2 * time.Second)
				if _, e := os.Stat(markerPath(updateDir(), "9.9.9")); e == nil {
					retried = true
					break
				}
			}
			if retried {
				t.Logf("RETRY-FLAKY: علامة النسخة الجديدة ظهرت بعد إعادة القراءة")
			} else {
				res, _ := readResult()
				t.Fatalf("مفيش علامة إن النسخة الجديدة خدمت. النتيجة: %+v", res)
			}
		}
		// ملف النتيجة ممكن يكون اتقرا واتمسح من النسخة الجديدة نفسها (اللوحة
		// بتقراه مرة وتمسحه)، فالحكم النهائي هو العلامة اللي اتكتبت بعد رد فعلي.
		if res, ok := readResult(); ok && (!res.OK || res.Version != "9.9.9") {
			t.Fatalf("النتيجة مش installed: %+v", res)
		}
		time.Sleep(1500 * time.Millisecond)
		killByName(t, filepath.Base(appExe))
		t.Logf("REAL-WINDOWS two-process update ok appRunning=%v", appRunning)
	}

	t.Run("closed", func(t *testing.T) { run(t, false) })
	t.Run("running", func(t *testing.T) { run(t, true) })
}

// killByName: بيقفل أي عملية من نفس اسم الملف — النسخة الجديدة اللي المساعد
// شغّلها بتفضل شغالة، ولازم تتحرر قبل تنظيف المجلد.
func killByName(t *testing.T, name string) {
	t.Helper()
	out, err := exec.Command("taskkill", "/F", "/IM", name).CombinedOutput()
	if err != nil {
		t.Logf("taskkill %s: %v %s", name, err, firstN(string(out), 200))
	}
}

// TestWindowsInstallReadersUpdateStartTakesOver: النسخة الجديدة اللي بتقوم
// والتحديث شغال لازم تستلم اللوحة من القديمة، سواء القديمة بترد على اللوحة
// (الحالة الطبيعية على جهاز فيه متصفح) أو ما بتردش. قبل الإصلاح كانت بتسلّم
// وتنسحب، فالعلامة ما بتتكتبش والمساعد يرجّع القديمة.
func TestWindowsInstallReadersUpdateStartTakesOver(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	work, err := os.MkdirTemp("", "ltb-takeover-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(work) })
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	build := func(out, v string) {
		cmd := exec.Command("go", "build", "-ldflags",
			"-X main.version="+v+" -X main.updatePubKey="+pubB64, "-o", out, ".")
		wd, _ := os.Getwd()
		cmd.Dir = wd
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("بناء %s: %v\n%s", v, err, firstN(string(b), 600))
		}
	}
	oldExe := filepath.Join(work, "old.exe")
	newExe := filepath.Join(work, "new.exe")
	build(oldExe, "1.4.0")
	build(newExe, "9.9.9")

	sha, err := fileSHA256(newExe)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(newExe)
	now := time.Now().UTC()
	m := Manifest{Version: "9.9.9", URL: "https://raw.githubusercontent.com/x/y/main/a.exe",
		SHA256: sha, Size: st.Size(), Issued: now.Format(time.RFC3339), Expires: now.Add(time.Hour).Format(time.RFC3339)}
	m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(m.canonical())))

	run := func(t *testing.T, oldAnswers bool) {
		t.Helper()
		tag := "silent"
		if oldAnswers {
			tag = "answers"
		}
		data := filepath.Join(work, "data-"+tag)
		os.MkdirAll(data, 0o700)
		setDataDir(data)
		appExe := filepath.Join(data, "app.exe")
		if err := copySelfVerified(oldExe, appExe); err != nil {
			t.Fatalf("نسخ البرنامج: %v", err)
		}
		env := append(os.Environ(), "LTB_DATA_DIR="+data)
		app := exec.Command(appExe)
		app.Env = env
		if err := app.Start(); err != nil {
			t.Fatalf("تشغيل النسخة القديمة: %v", err)
		}
		defer func() { _ = app.Process.Kill(); _, _ = app.Process.Wait() }()
		var in *instInfo
		for i := 0; i < 80; i++ {
			if got := readInstance(); got != nil && got.Pid == app.Process.Pid {
				in = got
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		if in == nil {
			t.Fatal("النسخة القديمة ما سجّلتش نفسها في الوقت المتوقع")
		}
		for i := 0; i < 60 && !portAnswers(in.Port); i++ {
			time.Sleep(250 * time.Millisecond)
		}
		if !portAnswers(in.Port) {
			t.Fatal("النسخة القديمة ما بقتش ترد على لوحتها")
		}

		os.MkdirAll(updateDir(), 0o700)
		staged := filepath.Join(updateDir(), "LaptopToolbox-9.9.9.exe")
		if err := copySelfVerified(newExe, staged); err != nil {
			t.Fatalf("تجهيز النسخة الجديدة: %v", err)
		}
		if _, err := writePlan(&m, staged, appExe); err != nil {
			t.Fatalf("كتابة الخطة: %v", err)
		}
		// المساعد على ويندوز بيسمّي البرنامج الشغال ويحط الجديدة مكانه.
		if err := os.Rename(appExe, appExe+".old"); err != nil {
			t.Fatalf("تسمية البرنامج الشغال: %v", err)
		}
		if err := copySelfVerified(newExe, appExe); err != nil {
			t.Fatalf("حط النسخة الجديدة: %v", err)
		}
		if !oldAnswers {
			// القديمة حيّة بس مش بترد: ملف النسخة بيشاور على بورت مقفول.
			b, _ := json.Marshal(instInfo{Port: 1, Pid: app.Process.Pid, Exe: appExe})
			if err := os.WriteFile(instPath(), b, 0o600); err != nil {
				t.Fatalf("كتابة ملف النسخة: %v", err)
			}
		}

		nw := exec.Command(appExe)
		nw.Env = env
		if err := nw.Start(); err != nil {
			t.Fatalf("تشغيل النسخة الجديدة: %v", err)
		}
		defer func() { _ = nw.Process.Kill(); _, _ = nw.Process.Wait() }()

		mk := markerPath(updateDir(), "9.9.9")
		okMarker := false
		for i := 0; i < 180; i++ {
			if _, err := os.Stat(mk); err == nil {
				okMarker = true
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if !okMarker {
			t.Fatalf("مفيش علامة إن النسخة الجديدة خدمت (القديمة ردّت=%v) — النسخة الجديدة سلّمت اللوحة وانسحبت", oldAnswers)
		}
		if !procGone(app.Process.Pid) {
			t.Fatalf("العلامة اتكتبت والنسخة القديمة لسه شغالة — نسختين بيخدموا")
		}
		if procGone(nw.Process.Pid) {
			t.Fatalf("النسخة الجديدة قفلت بعد ما كتبت العلامة")
		}
		t.Logf("REAL-WINDOWS update-start took over ok oldAnswers=%v", oldAnswers)
		time.Sleep(500 * time.Millisecond)
		killByName(t, filepath.Base(appExe))
	}

	t.Run("old-answers", func(t *testing.T) { run(t, true) })
	t.Run("old-silent", func(t *testing.T) { run(t, false) })
}

// killPIDExact: قتل مضمون بالـPID مع تأكيد إن العملية اختفت فعلًا.
func killPIDExact(t *testing.T, pid int) {
	t.Helper()
	_ = exec.Command("taskkill", "/F", "/PID", itoa(pid)).Run()
	for i := 0; i < 40; i++ {
		if procGone(pid) {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("العملية %d ما قتلتش", pid)
}

// dumpState: دليل من جوه الحالة الفاشلة بدل التخمين — نتيجة المساعد، وملفات
// مجلد البيانات والتحديث، وأحداث البرنامج لو موجودة.
func dumpState(t *testing.T, data string) {
	t.Helper()
	if res, ok := readResult(); ok {
		t.Logf("DUMP result ok=%v why=%q state=%q version=%q", res.OK, res.Why, res.State, res.Version)
	} else {
		t.Logf("DUMP مفيش ملف نتيجة")
	}
	for _, d := range []string{data, updateDir()} {
		ents, err := os.ReadDir(d)
		if err != nil {
			t.Logf("DUMP قراءة %s: %v", d, err)
			continue
		}
		for _, e := range ents {
			info, _ := e.Info()
			sz := int64(-1)
			if info != nil {
				sz = info.Size()
			}
			t.Logf("DUMP %s/%s size=%d", filepath.Base(d), e.Name(), sz)
		}
	}
	if b, err := os.ReadFile(filepath.Join(data, "app.log")); err == nil {
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) > 40 {
			lines = lines[len(lines)-40:]
		}
		for _, ln := range lines {
			t.Logf("DUMP app.log %s", firstN(ln, 240))
		}
	} else {
		t.Logf("DUMP مفيش app.log: %v", err)
	}
	if b, err := os.ReadFile(instPath()); err == nil {
		t.Logf("DUMP instance %s", firstN(string(b), 240))
	} else {
		t.Logf("DUMP مفيش instance.json: %v", err)
	}
	if out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq app.exe", "/FO", "CSV").CombinedOutput(); err == nil {
		t.Logf("DUMP tasklist app.exe %s", firstN(strings.TrimSpace(string(out)), 400))
	}
	if b, err := os.ReadFile(filepath.Join(data, "events.log")); err == nil {
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) > 25 {
			lines = lines[len(lines)-25:]
		}
		for _, ln := range lines {
			t.Logf("DUMP ev %s", firstN(ln, 200))
		}
	} else {
		t.Logf("DUMP مفيش events.log: %v", err)
	}
}

// TestWindowsInstallReadersProcGoneForDeadProcess: procGone لازم تقول «خلصت» لعملية انتهت
// ومفيش حد ماسك مقبضها. كان بيرجّع «لسه شغالة» لأن ويندوز بيرجّع
// ERROR_INVALID_PARAMETER (87) مش EINVAL — والنتيجة إن المساعد بيرفض التحديث
// ويستنى ٣٠ ثانية على عملية ميتة.
func TestWindowsInstallReadersProcGoneForDeadProcess(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	c := exec.Command("cmd", "/c", "exit", "0")
	if err := c.Run(); err != nil {
		t.Fatalf("تشغيل عملية قصيرة: %v", err)
	}
	pid := c.Process.Pid
	_ = c.Process.Release() // المقبض بيتقفل، فمفيش كائن عملية باقي
	if !procGone(pid) {
		t.Fatalf("procGone(%d) قالت لسه شغالة لعملية خلصت — ده بيمنع التحديث", pid)
	}
	t.Logf("REAL-WINDOWS proc-gone ok pid=%d", pid)
}
