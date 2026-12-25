package main

// 1.4.74 → 1.4.75: تحديث ويندوز بالمسار الرسمي — من جوه البرنامج، بموافقة المستخدم.
//
// قرار المرحلة ٢: البرنامج مايحقنش حزمة SSU بنفسه. المسار الرسمي هو Windows
// Update نفسه (وكيل Windows Update Agent عبر COM)، والبرنامج بيقوده من غير أي
// كتابة على النظام من غير ضغطة المستخدم.
//
// قواعد:
//   - القراءة (فيه تحديثات ولا لأ) مسموحة دايمًا، ومابتغيّرش حاجة.
//   - التثبيت بيتطلب تأكيد صريح في الطلب (confirm=1) + صلاحية مدير.
//   - موافقة ترخيص مايكروسوفت (EULA) مابتتقبلش لوحدها: لازم تبان للمستخدم
//     ويوافق عليها (eula=1)، وإلا التحديث اللي محتاجها بيتساب ويتقال عدده.
//   - العدد اللي بيتقال هو عدد النتائج المقروءة لكل تحديث (GetUpdateResult)،
//     مش عدد التحديثات اللي دخلت القائمة. كود 3 = نجاح جزئي، مش نجاح كامل.
//   - أي فشل بيتسجل بالكود والنص، ومفيش فشل صامت.
//   - مفيش أي كتابة على D، ومفيش لمس لملفات النظام من برّه ويندوز نفسه.

import (
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"time"
)

// wuState: حالة تحديث ويندوز المقروءة.
type wuState struct {
	Measured   bool     `json:"measured"`
	Service    string   `json:"service,omitempty"`
	Pending    int      `json:"pending"`
	Titles     []string `json:"titles,omitempty"`
	Eula       int      `json:"eula"` // عدد التحديثات اللي محتاجة موافقة ترخيص
	EulaTitles []string `json:"eulaTitles,omitempty"`
	Err        string   `json:"err,omitempty"`
	At         string   `json:"at"`
}

// wuStateScript: قراءة بس — مفيش تثبيت ولا تنزيل ولا موافقة على أي ترخيص.
const wuStateScript = `$ErrorActionPreference='Stop'
try {
  $svc = (Get-Service wuauserv -ErrorAction Stop).Status.ToString()
} catch { $svc = 'unknown' }
try {
  $s = New-Object -ComObject Microsoft.Update.Session
  $r = $s.CreateUpdateSearcher().Search("IsInstalled=0 and Type='Software'")
  $n = [int]$r.Updates.Count
  $t = @(); $e = 0; $et = @()
  for ($i=0; $i -lt $n; $i++) {
    $u = $r.Updates.Item($i)
    if ($i -lt 10) { $t += $u.Title }
    if (-not $u.EulaAccepted) { $e++; if ($et.Count -lt 5) { $et += $u.Title } }
  }
  $o = @{ measured = $true; service = $svc; pending = $n; titles = $t; eula = $e; eulaTitles = $et }
} catch {
  $o = @{ measured = $false; service = $svc; pending = 0; eula = 0; err = $_.Exception.Message }
}
$o | ConvertTo-Json -Compress`

// wuEulaAccept: السطر اللي بيتحط مكان %EULA% لما المستخدم يوافق على الترخيص.
const wuEulaAccept = `$u.AcceptEula() | Out-Null; $eulaNeeded++`

// wuEulaSkip: من غير موافقة صريحة، التحديث اللي محتاج ترخيص بيتساب ومبيتلمسش.
const wuEulaSkip = `$eulaNeeded++; $skipped++; continue`

// wuInstallTemplate: تثبيت التحديثات اللي ويندوز نفسه لقاها، وعدّ النتائج لكل تحديث.
const wuInstallTemplate = `$ErrorActionPreference='Stop'
try {
  $s = New-Object -ComObject Microsoft.Update.Session
  $searcher = $s.CreateUpdateSearcher()
  $r = $searcher.Search("IsInstalled=0 and Type='Software'")
  $coll = New-Object -ComObject Microsoft.Update.UpdateColl
  $eulaNeeded = 0; $skipped = 0
  foreach ($u in $r.Updates) {
    if (-not $u.EulaAccepted) { %EULA% }
    $coll.Add($u) | Out-Null
  }
  if ($coll.Count -eq 0) {
    @{ ok=$true; code=2; partial=$false; installed=0; failed=0; failedTitles=@(); eulaNeeded=$eulaNeeded; skipped=$skipped; reboot=$false } | ConvertTo-Json -Compress
    exit 0
  }
  $dl = $s.CreateUpdateDownloader(); $dl.Updates = $coll; $null = $dl.Download()
  $inst = $s.CreateUpdateInstaller(); $inst.Updates = $coll; $res = $inst.Install()
  $okN = 0; $failN = 0; $failT = @()
  for ($i=0; $i -lt $coll.Count; $i++) {
    $ur = $res.GetUpdateResult($i)
    if ($ur.ResultCode -eq 2) { $okN++ } else {
      $failN++
      $failT += ($coll.Item($i).Title + ' [' + $ur.ResultCode + ']')
    }
  }
  @{ ok = ($res.ResultCode -eq 2 -and $failN -eq 0 -and $skipped -eq 0);
     code = $res.ResultCode; partial = ($res.ResultCode -eq 3 -or $failN -gt 0 -or $skipped -gt 0);
     installed = $okN; failed = $failN; failedTitles = $failT;
     eulaNeeded = $eulaNeeded; skipped = $skipped; reboot = $res.RebootRequired } | ConvertTo-Json -Compress
} catch {
  @{ ok=$false; partial=$false; why=$_.Exception.Message } | ConvertTo-Json -Compress
  exit 1
}`

// wuInstallScriptFor: السكربت اللي بيتنفّذ. allowEula=false معناها إن المستخدم
// ماشافش/ماوافقش على ترخيص مايكروسوفت، فالتحديثات اللي محتاجاه بتتساب.
func wuInstallScriptFor(allowEula bool) string {
	line := wuEulaSkip
	if allowEula {
		line = wuEulaAccept
	}
	return strings.Replace(wuInstallTemplate, "%EULA%", line, 1)
}

// runPSRaw: بينفّذ PowerShell ويرجّع المخرج وكود الخروج.
// مفيش -ExecutionPolicy هنا: ده سكربت inline بـ-Command، وسياسة التنفيذ
// بتخص ملفات .ps1 مش الأوامر المباشرة — فمفيش داعي نلتفّ عليها.
func runPSRaw(script string, timeout time.Duration) (string, int) {
	if runtime.GOOS != "windows" {
		return "", -1
	}
	res := runCmdTimeout("powershell", []string{"-NoProfile", "-NonInteractive", "-Command", script}, nil, timeout)
	return decodeCmdOut(res.Out), res.Code
}

// readWUState: بيقرا حالة التحديثات — قراءة بس.
func readWUState() wuState {
	st := wuState{At: time.Now().Format(time.RFC3339)}
	out, code := runPSRaw(wuStateScript, 90*time.Second)
	out = strings.TrimSpace(out)
	if out == "" {
		st.Err = "مفيش رد من ويندوز (" + itoa(code) + ")"
		return st
	}
	var parsed struct {
		Measured   bool     `json:"measured"`
		Service    string   `json:"service"`
		Pending    int      `json:"pending"`
		Titles     []string `json:"titles"`
		Eula       int      `json:"eula"`
		EulaTitles []string `json:"eulaTitles"`
		Err        string   `json:"err"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		st.Err = "رد ويندوز مش مفهوم"
		return st
	}
	st.Measured, st.Service, st.Pending, st.Titles = parsed.Measured, parsed.Service, parsed.Pending, parsed.Titles
	st.Eula, st.EulaTitles, st.Err = parsed.Eula, parsed.EulaTitles, parsed.Err
	return st
}

// errNotElevated: خطوة تغيّر النظام ومحتاجة صلاحية مدير.
var errNotElevated = "الخطوة دي بتحتاج صلاحية مدير. افتح البرنامج كمسؤول وجرّب تاني."

// wuInstallOutcome: نتيجة التثبيت بأعداد مقروءة، مش عدد القائمة.
type wuInstallOutcome struct {
	OK           bool     `json:"ok"`
	Partial      bool     `json:"partial"`
	Code         int      `json:"code"`
	Installed    int      `json:"installed"`
	Failed       int      `json:"failed"`
	FailedTitles []string `json:"failedTitles,omitempty"`
	EulaNeeded   int      `json:"eulaNeeded"`
	Skipped      int      `json:"skipped"`
	Reboot       bool     `json:"reboot"`
	Why          string   `json:"why,omitempty"`
}

// parseWUInstall: بيفكّ رد ويندوز. بيرجّع (النتيجة، اتقريت ولا لأ).
func parseWUInstall(out string) (wuInstallOutcome, bool) {
	var o wuInstallOutcome
	if strings.TrimSpace(out) == "" {
		return o, false
	}
	if err := json.Unmarshal([]byte(out), &o); err != nil {
		return wuInstallOutcome{}, false
	}
	// حماية من رد قديم/ناقص: كود 3 أو فشل جزئي مايتقالش عليه نجاح كامل.
	if o.Code == 3 {
		o.Partial = true
		o.OK = false
	}
	if o.Failed > 0 {
		o.Partial = true
		o.OK = false
	}
	return o, true
}

// wuInstallText: الشرح اللي المستخدم بيقراه — بعدد اللي اتثبت واللي فشل.
func wuInstallText(o wuInstallOutcome) string {
	if o.EulaNeeded > 0 && o.Skipped > 0 && o.Installed == 0 && o.Failed == 0 {
		return "فيه " + itoa(o.EulaNeeded) + " تحديث محتاج موافقة ترخيص مايكروسوفت، ولسه ماتوافقش عليها."
	}
	if o.Partial {
		s := "نجح جزئي: اتثبت " + itoa(o.Installed) + " وفشل " + itoa(o.Failed)
		if o.Skipped > 0 {
			s += "، و" + itoa(o.Skipped) + " محتاج موافقة ترخيص مايكروسوفت"
		}
		s += "."
		if len(o.FailedTitles) > 0 {
			s += " الفاشل: " + strings.Join(o.FailedTitles, " · ")
		}
		if o.Reboot {
			s += " ومحتاج إعادة تشغيل."
		}
		return s
	}
	if !o.OK {
		if o.Why != "" {
			return o.Why
		}
		return "ويندوز رفض التثبيت (كود " + itoa(o.Code) + ")"
	}
	s := "اتثبت " + itoa(o.Installed) + " تحديث"
	if o.Installed > 1 {
		s = "اتثبت " + itoa(o.Installed) + " تحديثات"
	}
	if o.Reboot {
		s += "، ومحتاج إعادة تشغيل."
	} else {
		s += "."
	}
	return s
}

// installWindowsUpdates: المسار الرسمي للتثبيت. allowEula بيحدد هل المستخدم
// وافق على ترخيص مايكروسوفت (بيتبان له في الواجهة قبل الضغط).
func installWindowsUpdates(allowEula bool) (wuInstallOutcome, string) {
	if runtime.GOOS != "windows" {
		return wuInstallOutcome{}, "المسار ده لويندوز بس."
	}
	if !isElevated() {
		return wuInstallOutcome{}, errNotElevated
	}
	out, code := runPSRaw(wuInstallScriptFor(allowEula), 60*time.Minute)
	o, ok := parseWUInstall(out)
	if !ok {
		logEv("wu-install-badjson", map[string]any{"code": code, "out": lastN(out, 400)})
		if strings.TrimSpace(out) == "" {
			return wuInstallOutcome{}, "ويندوز ماردّش على طلب التثبيت (كود " + itoa(code) + ")."
		}
		return wuInstallOutcome{}, "رد ويندوز على التثبيت مش مفهوم."
	}
	logEv("wu-install", map[string]any{"ok": o.OK, "partial": o.Partial, "code": o.Code,
		"installed": o.Installed, "failed": o.Failed, "skipped": o.Skipped,
		"eula": o.EulaNeeded, "eulaAllowed": allowEula, "reboot": o.Reboot,
		"why": lastN(o.Why, 300)})
	return o, wuInstallText(o)
}

// registerWindowsUpdate: مسارات تحديث ويندوز الرسمي في اللوحة.
func registerWindowsUpdate(mux *http.ServeMux) {
	mux.HandleFunc("/api/windows-update/state", guard(func(w http.ResponseWriter, r *http.Request) {
		st := readWUState()
		js(w, map[string]any{"ok": true, "measured": st.Measured, "service": st.Service,
			"pending": st.Pending, "titles": st.Titles, "eula": st.Eula, "eulaTitles": st.EulaTitles,
			"err": st.Err, "at": st.At, "elevated": isElevated()})
	}))
	mux.HandleFunc("/api/windows-update/install", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		// خطوة بتغيّر ملفات النظام — لازم تأكيد صريح من الواجهة بعد ما
		// المستخدم يقرا إنها هتثبت تحديثات ويندوز.
		if r.URL.Query().Get("confirm") != "1" {
			jerr(w, http.StatusBadRequest, "التثبيت ده بيغيّر ملفات النظام. لازم تأكيد صريح الأول.")
			return
		}
		// ترخيص مايكروسوفت: مابيتقبلش من نفسه. من غير eula=1 التحديثات اللي
		// محتاجة ترخيص بتتساب، والرد بيقول عددها للمستخدم.
		allowEula := r.URL.Query().Get("eula") == "1"
		o, why := installWindowsUpdates(allowEula)
		logEv("wu-install-request", map[string]any{"ok": o.OK, "partial": o.Partial,
			"eulaAllowed": allowEula, "why": lastN(why, 300)})
		js(w, map[string]any{"ok": o.OK, "partial": o.Partial, "installed": o.Installed,
			"failed": o.Failed, "failedTitles": o.FailedTitles, "eulaNeeded": o.EulaNeeded,
			"skipped": o.Skipped, "reboot": o.Reboot, "code": o.Code, "why": why})
	}))
}
