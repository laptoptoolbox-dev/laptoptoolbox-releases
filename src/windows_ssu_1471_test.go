//go:build windows

package main

// 1.4.71: قراءة الـSSU على ويندوز حقيقي — الفحص لازم يشتغل فعلًا على الجهاز،
// مش يعدّي وهو مش قادر يقرا.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestWindowsInstallReadersSSURead(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	v, ok := ssuCurrent()
	if !ok {
		t.Fatal("مش قادر أقرا نسخة الـServicing Stack من الريجستري على ويندوز")
	}
	b, rev, parsed := parseSSU(v)
	if !parsed || b == 0 || rev == 0 {
		t.Fatalf("نسخة الـSSU مش مفهومة: %q", v)
	}
	gateOK, why, got := ssuGate(lcuDefaultKB)
	if got != v {
		t.Fatalf("البوابة قرأت %q والقراءة المباشرة %q", got, v)
	}
	if !gateOK {
		t.Fatalf("البوابة وقفت التثبيت على جهاز حديث: %s", why)
	}
	t.Logf("REAL-WINDOWS ssu ok version=%s build=%d revision=%d gate=pass", v, b, rev)
}

// 1.4.72: المسارات نفسها على ويندوز حقيقي — قراءة الحالة، وزرار الفتح بيرد.
func TestWindowsInstallReadersSSUApi(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	mux := http.NewServeMux()
	registerSSU(mux)
	code, body := guardedGet(t, mux, "/api/ssu")
	if code != 200 {
		t.Fatalf("/api/ssu رد %d", code)
	}
	var st map[string]any
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatalf("رد /api/ssu مش JSON: %v", err)
	}
	if st["measured"] != true {
		t.Fatalf("القراءة مش مقاسة على ويندوز: %s", string(body))
	}
	if st["requirementKnown"] != true {
		t.Fatalf("الحزمة الافتراضية لازم يكون لها رقم شرط: %s", string(body))
	}
	needs, _ := st["needsWindowsUpdate"].(bool)
	t.Logf("SSU-API ssu=%v required=%v needs=%v", st["ssu"], st["required"], needs)

	// الزرار: POST لازم يرد JSON بحقل ok (فتح الإعدادات نفسه بيعتمد على جلسة سطح مكتب).
	r := httptest.NewRequest("POST", "/api/windows/update-settings", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("زرار Windows Update رد %d", w.Code)
	}
	var btn map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &btn); err != nil {
		t.Fatalf("رد الزرار مش JSON: %v", err)
	}
	if _, ok := btn["ok"]; !ok {
		t.Fatalf("رد الزرار مالوش ok: %s", w.Body.String())
	}
	t.Logf("REAL-WINDOWS ssu-button ok=%v why=%v", btn["ok"], btn["why"])
}

// 1.4.73: القرار لازم يطلع على ويندوز حقيقي، ومتسق مع الأرقام المقاسة.
func TestWindowsInstallReadersNextStep(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	old := dataDirPath()
	setDataDir(t.TempDir())
	defer setDataDir(old)
	if _, err := writeSpaceReport1469(); err != nil {
		t.Fatalf("تقرير المساحة: %v", err)
	}
	mux := http.NewServeMux()
	registerNextStep(mux)
	code, body := guardedGet(t, mux, "/api/nextstep")
	if code != 200 {
		t.Fatalf("/api/nextstep رد %d", code)
	}
	var ns map[string]any
	if err := json.Unmarshal(body, &ns); err != nil {
		t.Fatalf("رد القرار مش JSON: %v", err)
	}
	id, _ := ns["id"].(string)
	switch id {
	case "windows-update", "free-space", "install", "none":
	default:
		t.Fatalf("قرار مش معروف: %q", id)
	}
	if why, _ := ns["why"].(string); why == "" {
		t.Fatal("القرار من غير سبب مكتوب")
	}
	t.Logf("REAL-WINDOWS next-step id=%s percent=%v title=%v", id, ns["percent"], ns["title"])
}

// 1.4.74: المسار الرسمي لتحديث ويندوز على ويندوز حقيقي — قراءة بس.
func TestWindowsInstallReadersWindowsUpdateState(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	mux := http.NewServeMux()
	registerWindowsUpdate(mux)
	code, body := guardedGet(t, mux, "/api/windows-update/state")
	if code != 200 {
		t.Fatalf("state رد %d", code)
	}
	var st map[string]any
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatalf("الرد مش JSON: %v", err)
	}
	measured, _ := st["measured"].(bool)
	t.Logf("REAL-WINDOWS wu-state measured=%v service=%v pending=%v eula=%v err=%v", measured, st["service"], st["pending"], st["eula"], st["err"])
	if !measured {
		if s, _ := st["err"].(string); s == "" {
			t.Fatalf("قراءة فاشلة من غير سبب مكتوب: %s", string(body))
		}
	}
	r := httptest.NewRequest("POST", "/api/windows-update/install", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("من غير تأكيد لازم 400، رد %d", w.Code)
	}
}

// 1.4.76: خطة التفضية على ويندوز حقيقي — قراءة بس، والأرقام بتتسجل زي ما هي.
func TestWindowsInstallReadersSpacePlan(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	mux := http.NewServeMux()
	registerSpacePlan(mux)
	code, body := guardedGet(t, mux, "/api/space/plan")
	if code != 200 {
		t.Fatalf("space/plan رد %d", code)
	}
	var p spacePlan
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("الرد مش JSON: %v", err)
	}
	t.Logf("REAL-WINDOWS space-plan freeC=%d freeCok=%v items=%d totalFreed=%d totalOk=%v projected=%d enough=%v short=%d decision=%v",
		p.FreeC, p.FreeCOK, len(p.Items), p.TotalFreed, p.TotalOK, p.Projected, p.Enough, p.Short, p.NeedsDecision)
	for _, it := range p.Items {
		t.Logf("REAL-WINDOWS plan-item id=%s bytes=%d measured=%v after=%d ok=%v reversible=%v",
			it.ID, it.Bytes, it.Measured, it.After, it.AfterOK, it.Reversible)
	}
	if len(p.Items) == 0 {
		t.Fatal("الخطة فاضية")
	}
	if !p.FreeCOK {
		t.Fatal("مفيش قراءة فاضي على C على ويندوز")
	}
	if p.Verdict == "" {
		t.Fatal("مفيش حكم مكتوب")
	}
}

// 1.4.80: أمر space على ويندوز حقيقي — نفس المسار اللي القناة بتنفّذه.
func TestWindowsInstallReadersSpaceCmd(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	r := buildSpaceCmdReply()
	js := spaceCmdJSON(r)
	t.Logf("REAL-WINDOWS space-cmd %s", js)
	if !r.FreeCMeasured {
		t.Fatalf("مفيش قراءة فاضي على %s: %s", r.Drive, js)
	}
	if len(r.Items) == 0 {
		t.Fatalf("مفيش بنود: %s", js)
	}
	if r.Recycle.Drive != r.Drive {
		t.Fatalf("السلة على %s والحكم على %s", r.Recycle.Drive, r.Drive)
	}
	// السلة في الرد = بند السلة في الخطة.
	for _, it := range r.Items {
		if it.ID == "recycle" && it.Bytes != r.Recycle.Bytes {
			t.Fatalf("رقمين للسلة: بند=%d رد=%d", it.Bytes, r.Recycle.Bytes)
		}
	}
	t.Logf("REAL-WINDOWS space-cmd-text %s", spaceCmdText(r)[:minInt(len(spaceCmdText(r)), 120)])
}

// 1.4.81: خطوات التفضية على ويندوز حقيقي — قياس بس، مفيش تنفيذ.
func TestWindowsInstallReadersReclaimList(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	mux := http.NewServeMux()
	registerReclaim(mux)
	code, body := guardedGet(t, mux, "/api/reclaim/list")
	if code != 200 {
		t.Fatalf("reclaim/list رد %d", code)
	}
	var out struct {
		Drive string          `json:"drive"`
		Items []reclaimAction `json:"items"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("الرد مش JSON: %v", err)
	}
	for _, it := range out.Items {
		t.Logf("REAL-WINDOWS reclaim id=%s bytes=%d measured=%v reboot=%v writesD=%v why=%q",
			it.ID, it.Bytes, it.Measured, it.NeedsReboot, it.WritesD, it.MeasureWhy)
	}
	if len(out.Items) != 3 {
		t.Fatalf("لازم 3 خطوات، طلع %d", len(out.Items))
	}
	// 1.4.82: قياس ملف الترحيل من ويندوز نفسه — الحالتين لازم يتقالوا صح.
	n, why, ok := pagefileSizeNow()
	t.Logf("REAL-WINDOWS pagefile allocated=%d measured=%v why=%q", n, ok, why)
	if ok {
		// مقاس: يا فيه ملف بحجم موجب، يا مفيش ملف على قرص النظام (صفر مقاس).
		if n < 0 {
			t.Fatalf("حجم سالب: %d", n)
		}
		if n == 0 && why != "" {
			t.Fatalf("صفر مقاس ومعاه سبب فشل: %q", why)
		}
	} else {
		// مش مقاس: لازم سبب مكتوب.
		if why == "" {
			t.Fatalf("قياس فاشل من غير سبب: n=%d", n)
		}
	}
}

// 1.4.83: تنفيذ مسار التفضية فعلًا على ويندوز حقيقي — مش قايمة بس.
// بيتشغّل في نفس الوظيفة (LTB_WIN_READERS=1)، وكل خطوة بترجع حالتها الأصلية.
func TestWindowsInstallReadersReclaimMutate(t *testing.T) {
	if os.Getenv("LTB_WIN_READERS") != "1" {
		t.Skip("بيتشغّل بس مع LTB_WIN_READERS=1")
	}
	if !isElevated() {
		t.Skip("محتاج صلاحية مدير")
	}
	letter := sysDriveLetter()

	// ١) MSOCache: بنعمل مجلد بمحتوياته ونتأكد إن البند بيمسحه فعلًا.
	msPath := letter + `:\MSOCache`
	if _, err := os.Stat(msPath); os.IsNotExist(err) {
		if err := os.MkdirAll(msPath+`\fake`, 0o755); err == nil {
			_ = os.WriteFile(msPath+`\fake\a.bin`, make([]byte, 4096), 0o644)
			res := reclaimRunOne("msocache")
			t.Logf("REAL-WINDOWS reclaim-run msocache ok=%v before=%d after=%d freed=%d why=%q", res.OK, res.Before, res.After, res.Freed, res.Why)
			if !res.OK {
				t.Fatalf("مسح MSOCache فشل: %s", res.Why)
			}
			if _, err := os.Stat(msPath); !os.IsNotExist(err) {
				t.Fatalf("المجلد لسه موجود بعد التنفيذ: %v", err)
			}
		}
	}

	// ٢) الإسبات: بنحاول نفعّله عشان الملف يتخلق فعلًا، وبعدها البند لازم يشيله.
	// 1.4.89: لو الرنر مابيدعمش الإسبات (S4 مش متاح في الـVM)، الاختبار مابيسكتش
	// ومابيقولش تم — بيثبت إن البند نفسه مابيدّعيش نجاح ولا مساحة في الحالة دي،
	// وبيسجّل سبب ويندوز بالحرف.
	enableOut, _ := runPSRaw(`$o = (powercfg /h on 2>&1 | Out-String); 'CODE=' + $LASTEXITCODE + ' OUT=' + $o`, 2*time.Minute)
	t.Logf("REAL-WINDOWS hibernate-enable %q", lastN(strings.TrimSpace(enableOut), 400))
	hib := letter + `:\hiberfil.sys`
	if strings.Contains(enableOut, "CODE=0") {
		deadline := time.Now().Add(90 * time.Second)
		var hibSize int64
		for {
			if st, err := os.Stat(hib); err == nil && st.Size() > 0 {
				hibSize = st.Size()
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("hiberfil.sys ماتخلقش بعد powercfg /h on — مسار الإسبات مااتجرّبش")
			}
			time.Sleep(2 * time.Second)
		}
		t.Logf("REAL-WINDOWS hiberfil before=%d", hibSize)
		hb := reclaimRunOne("hibernate-off")
		t.Logf("REAL-WINDOWS reclaim-run hibernate-off ok=%v before=%d beforeMeasured=%v after=%d afterMeasured=%v freed=%d why=%q",
			hb.OK, hb.Before, hb.BeforeOK, hb.After, hb.AfterOK, hb.Freed, hb.Why)
		if !hb.OK {
			t.Fatalf("إطفاء الإسبات فشل: %s", hb.Why)
		}
		if !hb.BeforeOK || hb.Before <= 0 {
			t.Fatalf("الحجم قبل الإطفاء مش مقاس: before=%d measured=%v", hb.Before, hb.BeforeOK)
		}
		if !hb.AfterOK || hb.After != 0 {
			t.Fatalf("الحجم بعد الإطفاء مش مقاس أو مش صفر: after=%d measured=%v", hb.After, hb.AfterOK)
		}
		if _, err := os.Stat(hib); !os.IsNotExist(err) {
			t.Fatalf("hiberfil.sys لسه موجود: %v", err)
		}
		if out, code := runPSRaw("powercfg /h on; 'REVERTED'", 2*time.Minute); !strings.Contains(out, "REVERTED") {
			t.Logf("تحذير: الرجوع لتفعيل الإسبات مردّش تأكيد (كود %d): %q", code, lastN(out, 120))
		}
	} else {
		// الإسبات مش مدعوم على الرنر: البند ممنوع يقول «تم» ولا يدّعي مساحة،
		// ولازم يقول السبب.
		hb := reclaimRunOne("hibernate-off")
		t.Logf("REAL-WINDOWS reclaim-run hibernate-off (no-hibernate runner) ok=%v before=%d after=%d freed=%d freedMeasured=%v why=%q steps=%v",
			hb.OK, hb.Before, hb.After, hb.Freed, hb.FreedOK, hb.Why, hb.Steps)
		if hb.FreedOK || hb.Freed != 0 {
			t.Fatalf("البند ادّعى مساحة على رنر مفيهوش إسبات: freed=%d measured=%v", hb.Freed, hb.FreedOK)
		}
		if hb.OK && !strings.Contains(strings.Join(hb.Steps, " | "), "مفيش ملف إسبات") {
			t.Fatalf("البند قال تم من غير ما يقول إن مفيش حاجة اتشالت: %v", hb.Steps)
		}
		if !hb.OK && hb.Why == "" {
			t.Fatal("البند فشل من غير سبب")
		}
	}

	// ٣) ملف الترحيل: الرنر مالوش D، فبنعمل VHD ونركّبه كـD: وننفّذ عليه
	// بجد، وبعدها بنرجّع كل حاجة ونفصله. لو الـVHD نفسه مش ممكن، بنسجّل السبب
	// ونفشل — مش بنقول تم.
	before, _, okBefore := pagefileSizeNow()
	t.Logf("REAL-WINDOWS pagefile before=%d measured=%v", before, okBefore)
	haveD := ensureDriveD(t)
	if !haveD {
		t.Fatal("مقدرتش أجهّز قرص D على الرنر، فمسار ملف الترحيل مااتجرّبش")
	}
	res := reclaimRunOne("pagefile-d")
	t.Logf("REAL-WINDOWS reclaim-run pagefile-d ok=%v before=%d after=%d why=%q steps=%v", res.OK, res.Before, res.After, res.Why, res.Steps)
	if res.OK {
		// النقل نجح: التحقق من المصدرين لازم يعدي، ومفيش ادّعاء مساحة قبل الريستارت.
		if err := pagefileVerdict(strings.Join(res.Steps, "\n")); err != nil {
			t.Fatalf("البند قال تم والتحقق مش نضيف: %v (%v)", err, res.Steps)
		}
		if !res.NeedsReboot {
			t.Fatal("نقل ملف الترحيل لازم يقول إنه محتاج ريستارت")
		}
		// قبل الريستارت مفيش مساحة بتتحرر: صفر مقاس مسموح، وأي رقم أكبر مرفوض.
		if res.Freed != 0 {
			t.Fatalf("ادّعى مساحة قبل الريستارت: freed=%d measured=%v", res.Freed, res.FreedOK)
		}
	} else {
		// الرنر مابيقبلش ملف ترحيل على D (بيئة VM): البند ممنوع يقول تم ولا
		// يدّعي مساحة، ولازم يقول السبب. المسار السعيد بيتثبت على جهاز سبكي.
		probe, _ := runPSRaw(`$p='D:\pagefile.sys'
if (-not (Get-CimInstance Win32_PageFileSetting | Where-Object { $_.Name -eq $p })) {
  New-CimInstance -ClassName Win32_PageFileSetting -Property @{Name=$p; InitialSize=[uint32]0; MaximumSize=[uint32]0} | Out-Null
}
'OND=' + @(Get-CimInstance Win32_PageFileSetting | Where-Object { $_.Name -like 'D:*' }).Count`, 90*time.Second)
		t.Logf("REAL-WINDOWS pagefile-d probe %q", strings.TrimSpace(probe))
		if strings.TrimSpace(probe) != "OND=0" {
			t.Fatalf("الرنر بيقبل إعداد D والبند فشل: %s (%v)", res.Why, res.Steps)
		}
		if res.Why == "" {
			t.Fatal("البند فشل من غير سبب")
		}
		if res.FreedOK || res.Freed != 0 {
			t.Fatalf("بند فشل ادّعى مساحة: freed=%d measured=%v", res.Freed, res.FreedOK)
		}
		t.Logf("REAL-WINDOWS pagefile-d: الرنر مابيقبلش ملف ترحيل على D — البند رفض بسبب: %s", res.Why)
	}
	// الرجوع: إدارة تلقائية تاني، وإزالة إعداد D، وفصل الـVHD.
	if out, code := runPSRaw(`$cs = Get-CimInstance Win32_ComputerSystem
if (-not $cs.AutomaticManagedPagefile) { $cs | Set-CimInstance -Property @{AutomaticManagedPagefile=$true} }
Get-CimInstance Win32_PageFileSetting | Where-Object { $_.Name -like 'D:*' } | Remove-CimInstance -ErrorAction SilentlyContinue
'REVERTED'`, 2*time.Minute); !strings.Contains(out, "REVERTED") {
		t.Logf("تحذير: رجوع إعدادات ملف الترحيل مردّش تأكيد (كود %d): %q", code, lastN(out, 120))
	}
	detachDriveD(t)
}

// ensureDriveD: بيرجّع true لو فيه D: قرص ثابت قابل للكتابة. لو لأ (زي رنر
// فيه D: للـCD)، بيحوّل الـCD لحرف Z وبيعمل VHD ويركّبه كـD:.
func ensureDriveD(t *testing.T) bool {
	t.Helper()
	usable := func() bool {
		p := `D:\ltb-write-test.tmp`
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			return false
		}
		_ = os.Remove(p)
		// 1.4.89: الكتابة مش كفاية — ويندوز بيرفض ملف ترحيل على قرص مش ثابت
		// (DriveType 3)، فالـVHD لازم يتركّب لما D مش ثابت.
		out, _ := runPSRaw(`(Get-CimInstance Win32_LogicalDisk -Filter "DeviceID='D:'").DriveType`, 60*time.Second)
		return strings.TrimSpace(out) == "3"
	}
	if usable() {
		t.Logf("REAL-WINDOWS vhd-d skip: D: موجود وقابل للكتابة")
		return true
	}
	vhd := os.Getenv("TEMP") + `\ltb-d.vhd`
	script := `$ErrorActionPreference='Stop'
try {
  # لو D محجوز لـCD/DVD، بنحوله لحرف تاني عشان نفضل نستخدم D للـVHD.
  $cd = Get-CimInstance Win32_CDROMDrive | Where-Object { $_.Drive -eq 'D:' }
  if ($cd) {
    $vol = Get-CimInstance Win32_Volume | Where-Object { $_.DriveLetter -eq 'D:' }
    if ($vol) { Set-CimInstance -InputObject $vol -Property @{DriveLetter='Z:'} }
  }
  $vhd = '` + vhd + `'
  if (Test-Path $vhd) { Remove-Item $vhd -Force }
  New-VHD -Path $vhd -SizeBytes 2GB -Dynamic -ErrorAction Stop | Out-Null
  $m = Mount-VHD -Path $vhd -Passthru -ErrorAction Stop
  $d = $m | Get-Disk
  Initialize-Disk -Number $d.Number -PartitionStyle MBR -ErrorAction Stop
  $null = New-Partition -DiskNumber $d.Number -UseMaximumSize -DriveLetter D -ErrorAction Stop
  Format-Volume -DriveLetter D -FileSystem NTFS -Confirm:$false -Force -ErrorAction Stop | Out-Null
  'D_OK'
} catch { 'ERR:' + $_.Exception.Message }`
	out, code := runPSRaw(script, 6*time.Minute)
	t.Logf("REAL-WINDOWS vhd-d setup code=%d out=%q", code, lastN(strings.TrimSpace(out), 400))
	if !strings.Contains(out, "D_OK") {
		return false
	}
	return usable()
}

// detachDriveD: بيفصل الـVHD اللي عملناه (لو موجود).
func detachDriveD(t *testing.T) {
	t.Helper()
	vhd := os.Getenv("TEMP") + `\ltb-d.vhd`
	out, _ := runPSRaw(`$vhd = '`+vhd+`'
try { Dismount-VHD -Path $vhd -ErrorAction SilentlyContinue; Remove-Item $vhd -Force -ErrorAction SilentlyContinue; 'DETACHED' } catch { 'ERR:' + $_.Exception.Message }`, 3*time.Minute)
	t.Logf("REAL-WINDOWS vhd-d detach %q", lastN(strings.TrimSpace(out), 200))
}
