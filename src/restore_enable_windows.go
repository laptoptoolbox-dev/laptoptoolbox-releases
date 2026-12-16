//go:build windows

package main

// 1.4.44: تفعيل حماية النظام على قرص النظام، والتأكد بأرقام ويندوز نفسه.

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// enableScript: قراءة السياسة، التفعيل، وبعدها قراءة المساحة المخصّصة من WMI
// (أرقام بايت، مش نص مترجم). أي خطأ بيرجع JSON بسبب، مش نص حر.
const enableScript = `$ErrorActionPreference='Stop'
$pol=$null
try { $pol=Get-ItemProperty -Path 'HKLM:\SOFTWARE\Policies\Microsoft\Windows NT\SystemRestore' -ErrorAction Stop } catch { $pol=$null }
$sr='غير موجود'; $cfg='غير موجود'
if($pol -ne $null){
  if($pol.PSObject.Properties.Name -contains 'DisableSR'){ $sr=[string]$pol.DisableSR }
  if($pol.PSObject.Properties.Name -contains 'DisableConfig'){ $cfg=[string]$pol.DisableConfig }
}
if($sr -eq '1' -or $cfg -eq '1'){
  [pscustomobject]@{ok=$false; policy=$true; sr=$sr; cfg=$cfg; why='policy'}|ConvertTo-Json -Compress; exit 0
}
try { Enable-ComputerRestore -Drive 'C:\' -ErrorAction Stop } catch {
  [pscustomobject]@{ok=$false; policy=$false; sr=$sr; cfg=$cfg; why=[string]$_.Exception.Message}|ConvertTo-Json -Compress; exit 0
}
$alloc=[int64]0; $max=[int64]0; $found=$false
try {
  $stores=@(Get-CimInstance -ClassName Win32_ShadowStorage -ErrorAction Stop)
  foreach($s in $stores){ if([int64]$s.AllocatedSpace -gt $alloc){ $alloc=[int64]$s.AllocatedSpace; $max=[int64]$s.MaxSpace; $found=$true } }
} catch { }
[pscustomobject]@{ok=$true; policy=$false; sr=$sr; cfg=$cfg; found=$found; alloc=$alloc; max=$max}|ConvertTo-Json -Compress`

func enableSystemRestore() (restoreEnableResult, error) {
	res := restoreEnableResult{PolicySR: "غير مقروء", PolicyCf: "غير مقروء"}
	if !isElevated() {
		return res, errors.New("البرنامج مش مرفوع بصلاحية مسؤول، وتفعيل حماية النظام محتاج الصلاحية دي")
	}
	r := runCmdTimeout("powershell.exe",
		[]string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", psUTF8 + enableScript},
		nil, 4*time.Minute)
	if r.TimedOut {
		return res, errors.New("تفعيل حماية النظام خد وقت أطول من المسموح فوقفت")
	}
	var m struct {
		OK     bool   `json:"ok"`
		Policy bool   `json:"policy"`
		SR     string `json:"sr"`
		Cfg    string `json:"cfg"`
		Why    string `json:"why"`
		Found  bool   `json:"found"`
		Alloc  int64  `json:"alloc"`
		Max    int64  `json:"max"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(r.Out)), &m); err != nil {
		if r.Err != "" {
			return res, errors.New("ويندوز رفض تفعيل حماية النظام: " + firstN(scrubOut(r.Err), 200))
		}
		return res, errors.New("رد غير مفهوم من ويندوز وأنا بفعّل حماية النظام")
	}
	res.PolicySR, res.PolicyCf = m.SR, m.Cfg
	if m.Policy {
		return res, errors.New("حماية النظام مقفولة بسياسة مجموعة: DisableSR=" + m.SR + " و DisableConfig=" + m.Cfg +
			". ده قفل من سياسة النظام، ومش بيتحل من إعدادات الحماية.")
	}
	if !m.OK {
		return res, errors.New("ويندوز رفض تفعيل حماية النظام: " + firstN(scrubOut(m.Why), 200))
	}
	res.AllocMB = m.Alloc / (1024 * 1024)
	res.MaxMB = m.Max / (1024 * 1024)
	res.Enabled = m.Found && m.Alloc > 0
	return res, nil
}
