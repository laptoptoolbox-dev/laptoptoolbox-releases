package main

// 1.4.44: تفعيل حماية النظام (System Protection) على قرص النظام — خطوة واحدة.
//
// الترتيب ثابت: قراءة سياسة المجموعة الأول (قراءة بس)، ولو الحماية مقفولة
// بسياسة بنقف وبنرجّع القيم بالحرف كدليل. لو مفيش سياسة: Enable-ComputerRestore،
// وبعدها تأكيد حقيقي بأرقام المساحة المخصّصة من ويندوز نفسه — مش «نجحت» وخلاص.

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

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
$pct=$env:LTB_RP_MAX
if($pct -eq $null -or $pct -eq ''){ $pct='5' }
$vs=''
try {
  $ErrorActionPreference='Continue'
  $vs=[string]((& vssadmin.exe resize shadowstorage /for=C: /on=C: /maxsize=$pct% 2>&1) -join ' ')
  $ErrorActionPreference='Stop'
} catch { $vs=[string]$_.Exception.Message }
$alloc=[int64]0; $max=[int64]0; $found=$false; $cguid=''; $seen=0
try {
  $cv=Get-CimInstance -ClassName Win32_Volume -Filter "DriveLetter='C:'" -ErrorAction Stop | Select-Object -First 1
  if($cv -ne $null){
    $m=[regex]::Match([string]$cv.DeviceID,'\{[0-9a-fA-F-]{36}\}')
    if($m.Success){ $cguid=$m.Value }
  }
} catch { }
if($cguid -ne ''){
  try {
    foreach($s in @(Get-CimInstance -ClassName Win32_ShadowStorage -ErrorAction Stop)){
      $seen=$seen+1
      $vp=[string]$s.Volume
      if($vp -notlike ('*'+$cguid+'*')){ continue }
      if([int64]$s.MaxSpace -gt $max){ $alloc=[int64]$s.AllocatedSpace; $max=[int64]$s.MaxSpace; $found=$true }
    }
  } catch { }
}
[pscustomobject]@{ok=$true; policy=$false; sr=$sr; cfg=$cfg; found=$found; alloc=$alloc; max=$max; cguid=$cguid; seen=$seen; vs=$vs}|ConvertTo-Json -Compress`

// 1.4.46: ويندوز مابيعملش مساحة الظل (shadow storage) غير لما أول نقطة استعادة
// تتعمل، فالمساحة «المستخدمة» بتفضل صفر بعد التفعيل. الدليل الصحيح على إن
// الحماية اتفعّلت هو أقصى مساحة مخصّصة (MaxSpace) على قرص النظام، مش المستخدمة.
const restoreMaxSizePct = 5

// restoreMaxSizeEnv: النسبة اللي بتتبعت للسكربت — مصدر واحد للرقم.
func restoreMaxSizeEnv() string { return strconv.Itoa(restoreMaxSizePct) }

// restoreEnabledVerdict: قرار التفعيل من أرقام ويندوز نفسها، مش من كلمة «نجح».
func restoreEnabledVerdict(found bool, alloc, max int64) (bool, string) {
	if !found {
		return false, "مفيش مساحة ظل مخصّصة للقرص C في ويندوز بعد التفعيل"
	}
	if max <= 0 {
		return false, "أقصى مساحة ظل على القرص C لسه صفر بعد التفعيل"
	}
	return true, ""
}

type restoreEnableResult struct {
	Enabled  bool
	AllocMB  int64
	MaxMB    int64
	PolicySR string
	PolicyCf string
	Evidence string
	VSSOut   string
}

type restoreEnableState struct {
	Phase    string `json:"phase"` // idle | running | done | failed
	Enabled  bool   `json:"enabled"`
	AllocMB  int64  `json:"allocMB"`
	MaxMB    int64  `json:"maxMB"`
	PolicySR string `json:"policySR"`
	PolicyCf string `json:"policyCf"`
	Why      string `json:"why"`
	Started  time.Time
	Ended    time.Time
}

var (
	restoreEnMu  sync.Mutex
	restoreEnCur = &restoreEnableState{Phase: "idle"}
)

func restoreEnableSnapshot() restoreEnableState {
	restoreEnMu.Lock()
	defer restoreEnMu.Unlock()
	return *restoreEnCur
}

func restoreEnableSet(f func(*restoreEnableState)) {
	restoreEnMu.Lock()
	defer restoreEnMu.Unlock()
	f(restoreEnCur)
}

// restoreEnableCmd: بدء التفعيل. بيرد على طول، والنتيجة بتتنشر لوحدها.
func restoreEnableCmd(c *command, now time.Time) (map[string]any, error) {
	if restoreEnableSnapshot().Phase == "running" {
		return map[string]any{"ok": false, "why": "فيه تفعيل شغال بالفعل — استنى يخلص"}, nil
	}
	if lcuRunning() {
		return map[string]any{"ok": false, "why": "فيه تحديث ويندوز شغال — التفعيل بيتعمل قبله"}, nil
	}
	restoreEnableSet(func(s *restoreEnableState) { *s = restoreEnableState{Phase: "running", Started: now} })
	logEv("restore-enable-start", nil)
	go restoreEnableWorker(c)
	return map[string]any{"ok": true, "started": true}, nil
}

func restoreEnableWorker(c *command) {
	sum := map[string]any{}
	fail := func(why string) {
		restoreEnableSet(func(s *restoreEnableState) { s.Phase = "failed"; s.Why = why; s.Ended = time.Now() })
		logEv("restore-enable-fail", map[string]any{"why": why})
		sum["ok"] = false
		sum["why"] = why
		if c != nil {
			publishResult(c, sum, false, why)
		}
	}
	res, err := enableSystemRestore()
	restoreEnableSet(func(s *restoreEnableState) {
		s.PolicySR, s.PolicyCf = res.PolicySR, res.PolicyCf
	})
	// 1.4.46: الأرقام بتتحط في الملخص حتى لو فشل، عشان السبب يوصل بالأرقام.
	sum["allocMB"] = res.AllocMB
	sum["maxMB"] = res.MaxMB
	if res.VSSOut != "" {
		sum["vss"] = res.VSSOut
	}
	if err != nil {
		fail(err.Error())
		return
	}
	if !res.Enabled {
		fail("ويندوز مافتحش حماية النظام على القرص C")
		return
	}
	restoreEnableSet(func(s *restoreEnableState) {
		s.Phase = "done"
		s.Enabled = true
		s.AllocMB = res.AllocMB
		s.MaxMB = res.MaxMB
		s.Ended = time.Now()
	})
	sum["ok"] = true
	sum["enabled"] = true
	sum["allocMB"] = res.AllocMB
	sum["maxMB"] = res.MaxMB
	if res.PolicySR != "" {
		sum["policySR"] = res.PolicySR
	}
	if res.PolicyCf != "" {
		sum["policyCf"] = res.PolicyCf
	}
	logEv("restore-enable-done", map[string]any{"allocMB": res.AllocMB, "maxMB": res.MaxMB})
	if c != nil {
		publishResult(c, sum, true, "")
	}
}

// restoreEnableLine: سطر عربي لحالة التفعيل.
func restoreEnableLine() string {
	s := restoreEnableSnapshot()
	switch s.Phase {
	case "running":
		return "تفعيل حماية النظام شغال…"
	case "done":
		return "حماية النظام اتفعّلت: مخصص " + itoa64(s.AllocMB) + " ميجابايت (الأقصى " + itoa64(s.MaxMB) + ")"
	case "failed":
		return "تفعيل حماية النظام فشل: " + scrubOut(s.Why)
	}
	return "حماية النظام ماتفعّلتش من البرنامج في الجلسة دي"
}

// policyBlocked: هل القيمتين دول معناهم إن الحماية مقفولة بسياسة؟
// «مش موجودة» أو صفر = مفيش سياسة. أي قيمة تانية بنقولها زي ما هي.
func policyBlocked(sr, cfg string) bool {
	for _, v := range []string{sr, cfg} {
		t := strings.TrimSpace(strings.ToLower(v))
		if t == "" || t == "0" || t == "غير موجود" {
			continue
		}
		return true
	}
	return false
}

func itoa64(v int64) string { return strconv.FormatInt(v, 10) }
