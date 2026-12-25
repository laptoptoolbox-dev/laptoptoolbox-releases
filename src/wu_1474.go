package main

// 1.4.74: تحديث ويندوز بالمسار الرسمي — من جوه البرنامج، بموافقة المستخدم.
//
// قرار المرحلة ٢: البرنامج مايحقنش حزمة SSU بنفسه. المسار الرسمي هو Windows
// Update نفسه (وكيل Windows Update Agent عبر COM)، والبرنامج بيقوده من غير أي
// كتابة على النظام من غير ضغطة المستخدم.
//
// قواعد:
//   - القراءة (فيه تحديثات ولا لأ) مسموحة دايمًا، ومابتغيّرش حاجة.
//   - التثبيت بيتطلب تأكيد صريح في الطلب (confirm=true) + صلاحية مدير.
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
	Measured bool     `json:"measured"`
	Service  string   `json:"service,omitempty"`
	Pending  int      `json:"pending"`
	Titles   []string `json:"titles,omitempty"`
	Err      string   `json:"err,omitempty"`
	At       string   `json:"at"`
}

// wuStateScript: قراءة بس — مفيش تثبيت ولا تنزيل.
const wuStateScript = `$ErrorActionPreference='Stop'
try {
  $svc = (Get-Service wuauserv -ErrorAction Stop).Status.ToString()
} catch { $svc = 'unknown' }
try {
  $s = New-Object -ComObject Microsoft.Update.Session
  $r = $s.CreateUpdateSearcher().Search("IsInstalled=0 and Type='Software'")
  $n = [int]$r.Updates.Count
  $t = @()
  for ($i=0; $i -lt [Math]::Min($n,10); $i++) { $t += $r.Updates.Item($i).Title }
  $o = @{ measured = $true; service = $svc; pending = $n; titles = $t }
} catch {
  $o = @{ measured = $false; service = $svc; pending = 0; err = $_.Exception.Message }
}
$o | ConvertTo-Json -Compress`

// wuInstallScript: تثبيت التحديثات اللي ويندوز نفسه لقاها. بيرجّع الأكواد.
const wuInstallScript = `$ErrorActionPreference='Stop'
try {
  $s = New-Object -ComObject Microsoft.Update.Session
  $searcher = $s.CreateUpdateSearcher()
  $r = $searcher.Search("IsInstalled=0 and Type='Software'")
  if ($r.Updates.Count -eq 0) { @{ ok=$true; installed=0; reboot=$false } | ConvertTo-Json -Compress; exit 0 }
  $coll = New-Object -ComObject Microsoft.Update.UpdateColl
  foreach ($u in $r.Updates) { if (-not $u.EulaAccepted) { $u.AcceptEula() }; $coll.Add($u) | Out-Null }
  $dl = $s.CreateUpdateDownloader(); $dl.Updates = $coll; $dlResult = $dl.Download()
  $inst = $s.CreateUpdateInstaller(); $inst.Updates = $coll; $res = $inst.Install()
  @{ ok = ($res.ResultCode -eq 2 -or $res.ResultCode -eq 3); code = $res.ResultCode; reboot = $res.RebootRequired; installed = $coll.Count } | ConvertTo-Json -Compress
} catch {
  @{ ok=$false; why=$_.Exception.Message } | ConvertTo-Json -Compress
  exit 1
}`

// runPSRaw: بينفّذ PowerShell ويرجّع المخرج وكود الخروج.
func runPSRaw(script string, timeout time.Duration) (string, int) {
	if runtime.GOOS != "windows" {
		return "", -1
	}
	res := runCmdTimeout("powershell", []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script}, nil, timeout)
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
		Measured bool     `json:"measured"`
		Service  string   `json:"service"`
		Pending  int      `json:"pending"`
		Titles   []string `json:"titles"`
		Err      string   `json:"err"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		st.Err = "رد ويندوز مش مفهوم"
		return st
	}
	st.Measured, st.Service, st.Pending, st.Titles, st.Err = parsed.Measured, parsed.Service, parsed.Pending, parsed.Titles, parsed.Err
	return st
}

// errNotElevated: خطوة تغيّر النظام ومحتاجة صلاحية مدير.
var errNotElevated = "الخطوة دي بتحتاج صلاحية مدير. افتح البرنامج كمسؤول وجرّب تاني."

// installWindowsUpdates: المسار الرسمي للتثبيت. بيرجّع (نجح، شرح).
func installWindowsUpdates() (bool, string) {
	if runtime.GOOS != "windows" {
		return false, "المسار ده لويندوز بس."
	}
	if !isElevated() {
		return false, errNotElevated
	}
	out, code := runPSRaw(wuInstallScript, 60*time.Minute)
	out = strings.TrimSpace(out)
	if out == "" {
		logEv("wu-install-empty", map[string]any{"code": code})
		return false, "ويندوز ماردّش على طلب التثبيت (كود " + itoa(code) + ")."
	}
	var res struct {
		OK        bool   `json:"ok"`
		Code      int    `json:"code"`
		Reboot    bool   `json:"reboot"`
		Installed int    `json:"installed"`
		Why       string `json:"why"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		logEv("wu-install-badjson", map[string]any{"out": lastN(out, 400)})
		return false, "رد ويندوز على التثبيت مش مفهوم."
	}
	logEv("wu-install", map[string]any{"ok": res.OK, "code": res.Code, "reboot": res.Reboot, "installed": res.Installed, "why": lastN(res.Why, 300)})
	if !res.OK {
		why := res.Why
		if why == "" {
			why = "ويندوز رفض التثبيت (كود " + itoa(res.Code) + ")"
		}
		return false, why
	}
	if res.Reboot {
		return true, "اتثبت " + itoa(res.Installed) + " تحديث، ومحتاج إعادة تشغيل."
	}
	return true, "اتثبت " + itoa(res.Installed) + " تحديث."
}

// registerWindowsUpdate: مسارات تحديث ويندوز الرسمي في اللوحة.
func registerWindowsUpdate(mux *http.ServeMux) {
	mux.HandleFunc("/api/windows-update/state", guard(func(w http.ResponseWriter, r *http.Request) {
		st := readWUState()
		js(w, map[string]any{"ok": true, "measured": st.Measured, "service": st.Service,
			"pending": st.Pending, "titles": st.Titles, "err": st.Err, "at": st.At,
			"elevated": isElevated()})
	}))
	mux.HandleFunc("/api/windows-update/install", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		// 1.4.74: خطوة بتغيّر ملفات النظام — لازم تأكيد صريح من الواجهة بعد ما
		// المستخدم يقرا إنها هتثبت تحديثات ويندوز.
		if r.URL.Query().Get("confirm") != "1" {
			jerr(w, http.StatusBadRequest, "التثبيت ده بيغيّر ملفات النظام. لازم تأكيد صريح الأول.")
			return
		}
		ok, why := installWindowsUpdates()
		logEv("wu-install-request", map[string]any{"ok": ok, "why": lastN(why, 300)})
		js(w, map[string]any{"ok": ok, "why": why})
	}))
}
