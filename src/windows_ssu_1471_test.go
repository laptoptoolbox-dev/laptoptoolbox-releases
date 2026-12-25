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

	// ٢) الإسبات: بنقيس، بنطفي، بنتأكد إن الملف مشي، وبعدها بنرجّعه.
	if _, err := os.Stat(letter + `:\hiberfil.sys`); err == nil {
		res := reclaimRunOne("hibernate-off")
		t.Logf("REAL-WINDOWS reclaim-run hibernate-off ok=%v before=%d after=%d freed=%d why=%q", res.OK, res.Before, res.After, res.Freed, res.Why)
		if !res.OK {
			t.Fatalf("إطفاء الإسبات فشل: %s", res.Why)
		}
		if _, err := os.Stat(letter + `:\hiberfil.sys`); !os.IsNotExist(err) {
			t.Fatalf("hiberfil.sys لسه موجود: %v", err)
		}
		if out, code := runPSRaw("powercfg /h on; 'REVERTED'", 2*time.Minute); !strings.Contains(out, "REVERTED") {
			t.Logf("تحذير: الرجوع لتفعيل الإسبات مردّش تأكيد (كود %d): %q", code, lastN(out, 120))
		}
	} else {
		t.Logf("REAL-WINDOWS reclaim-run hibernate-off skipped: مفيش hiberfil.sys على الرنر")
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
	if !res.OK {
		t.Fatalf("إعداد ملف الترحيل على D فشل: %s", res.Why)
	}
	// التحقق من ويندوز نفسه: إعداد على D، ومفيش إعداد على قرص النظام.
	out, _ := runPSRaw(`$d = @(Get-CimInstance Win32_PageFileSetting | Where-Object { $_.Name -like 'D:*' })
$c = @(Get-CimInstance Win32_PageFileSetting | Where-Object { $_.Name -like "$env:SystemDrive:*" })
"OND=" + $d.Count + " ONC=" + $c.Count`, 60*time.Second)
	t.Logf("REAL-WINDOWS pagefile-settings %q", strings.TrimSpace(out))
	// D لازم يبقى متظبط. إعداد C ممكن يفضل ظاهر لحد الريستارت — ده سلوك
	// ويندوز نفسه: إعداد الملف الشغال مايتشالش غير بعد إعادة التشغيل.
	if !strings.Contains(out, "OND=1") {
		t.Fatalf("إعداد D مش موجود بعد التنفيذ: %q", out)
	}
	if strings.Contains(out, "ONC=1") && !res.NeedsReboot {
		t.Fatalf("إعداد C لسه موجود والبرنامج ماقالش إنه محتاج ريستارت: %q", out)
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
		return true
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
