package main

import (
	"net/http"
	"runtime"
	"time"
)

// Security view (read-only). Standard-user checks run normally. The deeper checks are registry/CIM
// reads for one fixed script — the program never elevates itself; without admin rights they come back empty.
const secUser = `$o=[ordered]@{}
try{$m=Get-MpComputerStatus;$o.defender=[pscustomobject]@{Realtime=$m.RealTimeProtectionEnabled;AV=$m.AntivirusEnabled;SigDate=([string]$m.AntivirusSignatureLastUpdated);QuickScan=([string]$m.QuickScanEndTime)}}catch{$o.defender=$null}
try{$t=@(Get-MpThreatDetection -ErrorAction Stop);$o.threats=$t.Count}catch{$o.threats=$null;$o.threatsErr=[string]$_.Exception.Message}
try{$a=@(Get-MpThreat -ErrorAction Stop);$o.active=$a.Count}catch{$o.active=$null;$o.activeErr=[string]$_.Exception.Message}
try{$o.firewall=@(Get-NetFirewallProfile|Select-Object Name,Enabled)}catch{$o.firewall=$null}
try{$p=Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System';$o.uac=[pscustomobject]@{Enabled=$p.EnableLUA;Prompt=$p.ConsentPromptBehaviorAdmin}}catch{$o.uac=$null}
try{$o.isAdmin=([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)}catch{$o.isAdmin=$null}
try{$o.rdpDenied=(Get-ItemProperty 'HKLM:\System\CurrentControlSet\Control\Terminal Server').fDenyTSConnections}catch{$o.rdpDenied=$null}
try{$o.autorun=(Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\Explorer' -ErrorAction Stop).NoDriveTypeAutoRun}catch{$o.autorun=$null}
try{$o.noPwd=@(Get-LocalUser|Where-Object{$_.Enabled -and -not $_.PasswordRequired}|Select-Object -ExpandProperty Name)}catch{$o.noPwd=$null}
try{$o.shares=@(Get-SmbShare|Where-Object{$_.Special -eq $false}|Select-Object -ExpandProperty Name)}catch{$o.shares=$null}
$o|ConvertTo-Json -Compress -Depth 4`

const secAdmin = `$o=[ordered]@{}
try{$v=(Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\SecureBoot\State' -Name UEFIsecureboot -ErrorAction Stop).UEFIsecureboot;$o.secureBoot=($v -eq 1)}catch{$o.secureBoot=$null}
try{$o.smb1=([int](Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Services\LanmanServer\Parameters' -Name SMB1 -ErrorAction Stop).SMB1 -eq 1)}catch{$o.smb1=$null}
try{$b=Get-CimInstance -Namespace root\cimv2\security\microsoftvolumeencryption -ClassName Win32_EncryptableVolume -ErrorAction Stop;$o.bitlocker=@($b|ForEach-Object{[pscustomobject]@{MountPoint=[string]$_.DriveLetter;Status=[string]$_.ProtectionStatus}})}catch{$o.bitlocker=$null}
$o|ConvertTo-Json -Compress -Depth 4`

const secUpd = `$s=New-Object -ComObject Microsoft.Update.Session;$r=$s.CreateUpdateSearcher().Search("IsInstalled=0 and IsHidden=0 and Type='Software'");@($r.Updates|Where-Object{($_.Categories|ForEach-Object{$_.Name}) -contains 'Security Updates'}|ForEach-Object{[pscustomobject]@{Title=$_.Title}})|ConvertTo-Json -Compress`

func registerSec(mux *http.ServeMux) {
	mux.HandleFunc("/api/sec", guard(func(w http.ResponseWriter, r *http.Request) {
		logEv("security-check", nil)
		// 1.3.46: لو الرد فشل لازم سبب عربي — قبل كده كان بيرجع ok=false من غير
		// أي نص، فالتاب كان بيبان فاضي من غير ما يقول للمستخدم إيه اللي حصل.
		if runtime.GOOS != "windows" {
			js(w, map[string]any{"platform": runtime.GOOS, "ok": false, "data": nil,
				"why": "قسم الأمان بيقرا حالة حماية ويندوز، وده متاح على ويندوز بس."})
			return
		}
		ps2["secUser"] = secUser
		s, ok := runPS2("secUser", "", 40*time.Second)
		m := map[string]any{"platform": runtime.GOOS, "ok": ok, "data": parseJSON(s)}
		if !ok {
			m["why"] = "مش قادر أقرا حالة الحماية دلوقتي (الفحص اتأخر أو اتلغى). جرّب الزر تاني، ولو اتكرر ابعت السجل من تبويب السجل."
		}
		js(w, m)
	}))
	mux.HandleFunc("/api/secupd", guard(func(w http.ResponseWriter, r *http.Request) {
		logEv("security-updates-check", nil)
		if runtime.GOOS != "windows" {
			js(w, map[string]any{"ok": false, "data": nil,
				"why": "تحديثات الأمان بتتقرا من خدمة تحديث ويندوز، وده متاح على ويندوز بس."})
			return
		}
		ps2["secUpd"] = secUpd
		s, ok := runPS2("secUpd", "", 100*time.Second)
		m := map[string]any{"ok": ok, "data": parseJSON(s)}
		if !ok {
			m["why"] = "مش قادر أقرا تحديثات الأمان دلوقتي (الفحص اتأخر أو اتلغى). جرّب الزر تاني."
		}
		js(w, m)
	}))
	// قراءة فقط، من غير أي صلاحيات مدير: Secure Boot وSMB1 من الريجستري، وBitLocker لو مسموح.
	mux.HandleFunc("/api/secadmin", guard(func(w http.ResponseWriter, r *http.Request) {
		if runtime.GOOS != "windows" {
			js(w, map[string]any{"ok": false,
				"why": "الفحص العميق (Secure Boot وSMB1 وBitLocker) بيتقرا من ويندوز، وده متاح على ويندوز بس."})
			return
		}
		logEv("security-deep-check", nil)
		ps2["secAdmin"] = secAdmin
		out, ok := runPS2("secAdmin", "", 40*time.Second)
		if !ok {
			js(w, map[string]any{"ok": false, "reason": "لم أستطع قراءة الإعدادات (تأخر أو أُلغي)."})
			return
		}
		js(w, map[string]any{"ok": true, "data": parseJSON(out)})
	}))
}
