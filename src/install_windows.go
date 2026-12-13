//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// فحص تسطيب ويندوز كان سكربت واحد كبير بمهلة ٦٠ ثانية، وكان بيتقطع في النص على أجهزة
// حقيقية (Get-ComputerInfo لوحدها ممكن تاخد دقيقة). دلوقتي تلات أجزاء بتشتغل متوازية،
// كل جزء بمهلته، واللي يفشل بيقول السبب بدل ما الفحص كله يتقطع.

const installPartTimeout = 90 * time.Second

// psUTF8: PowerShell بيرجّع الرد بترميز الكونسول، فأي نص عربي أو نص جاي من
// ويندوز كان بيوصل مشفّر (1.4.24). بنخليه UTF-8 الأول. لو فشل (مفيش كونسول
// في التشغيل المخفي) بنكمل عادي — والنص بيتنضّف في السطر بعد كده.
const psUTF8 = `try{[Console]::OutputEncoding=[System.Text.Encoding]::UTF8}catch{};`

// جزء ١: النظام والذاكرة والمعالج والقرص C
const psInstallOS = `$ErrorActionPreference='SilentlyContinue'
$o=Get-CimInstance Win32_OperatingSystem
$cs=Get-CimInstance Win32_ComputerSystem
$cpu=Get-CimInstance Win32_Processor | Select-Object -First 1
$sys=Get-CimInstance Win32_LogicalDisk -Filter "DeviceID='C:'"
[pscustomobject]@{Caption=[string]$o.Caption;Build=[string]$o.BuildNumber;Arch=[string]$o.OSArchitecture;RAM=[int64]$cs.TotalPhysicalMemory;Cpu=[string]$cpu.Name;CpuCores=[int]$cpu.NumberOfCores;Free=[int64]$sys.FreeSpace;Total=[int64]$sys.Size;DisplayVersion=[string](Get-ItemProperty -Path 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion' -Name DisplayVersion).DisplayVersion}|ConvertTo-Json -Depth 3 -Compress`

// جزء ٢: الإقلاع وSecure Boot وTPM — من الريجستري (سريع) بدل Get-ComputerInfo (بطيء)
const psInstallFW = `$ErrorActionPreference='SilentlyContinue'
$fw=''
try{$t=[int](Get-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control' -Name PEFirmwareType -ErrorAction Stop).PEFirmwareType; if($t -eq 2){$fw='UEFI'}elseif($t -eq 1){$fw='BIOS'}}catch{$fw=''}
$sb=$null
try{$sb=[int](Get-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\SecureBoot\State' -Name UEFIsecureboot -ErrorAction Stop).UEFIsecureboot}catch{}
$tpm='';$tpmErr='';$tpmOn=$null;$tpmAct=$null
try{$t=Get-CimInstance -Namespace root\cimv2\security\microsofttpm -ClassName Win32_Tpm -ErrorAction Stop; $tpm=[string]$t.SpecVersion; $tpmOn=[bool]$t.IsEnabled_InitialValue; $tpmAct=[bool]$t.IsActivated_InitialValue}catch{$tpmErr=[string]$_.Exception.Message}
[pscustomobject]@{Firmware=$fw;SecureBoot=$sb;Tpm=$tpm;TpmErr=$tpmErr;TpmEnabled=$tpmOn;TpmActivated=$tpmAct}|ConvertTo-Json -Compress`

// جزء ٤: البرامج المثبتة — عدد، ومنهم كام كاتب حجمه. للقراءة بس.
const psInstallApps = `$ErrorActionPreference='SilentlyContinue'
$keys=@('HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*','HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*','HKCU:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*')
$apps=@(Get-ItemProperty $keys | Where-Object {$_.DisplayName -and -not $_.SystemComponent} | Select-Object DisplayName,@{n='KB';e={[int64]$_.EstimatedSize}})
[pscustomobject]@{Apps=$apps.Count;Sized=@($apps|Where-Object{$_.KB -gt 0}).Count}|ConvertTo-Json -Compress`

// جزء ٣: الأقراص والفلاشات — النوع (SSD/HDD) ونظام التقسيم بس، من غير اسم القرص
const psInstallDisks = `$ErrorActionPreference='SilentlyContinue'
$disks=@();$usb=@();$vols=@();$phys=@();$raw=@()
try{$phys=@(Get-PhysicalDisk | Select-Object DeviceId,MediaType)}catch{}
try{$raw=@(Get-Disk | Select-Object Number,PartitionStyle,BusType)}catch{}
foreach($d in $raw){$mt='';$p=@($phys | Where-Object { [string]$_.DeviceId -eq [string]$d.Number });if($p.Count -gt 0){$mt=[string]$p[0].MediaType};$disks+=[pscustomobject]@{Number=$d.Number;PartitionStyle=[string]$d.PartitionStyle;BusType=[string]$d.BusType;MediaType=$mt}}
try{$usb=@(Get-CimInstance Win32_DiskDrive -Filter "InterfaceType='USB'" | Select-Object Model,Size)}catch{}
try{$vols=@(Get-Volume | Where-Object {$_.DriveType -eq 'Removable'} | Select-Object DriveLetter,FileSystemLabel,Size,SizeRemaining)}catch{}
[pscustomobject]@{Disks=$disks;Usb=$usb;Volumes=$vols}|ConvertTo-Json -Depth 4 -Compress`

type psPart struct {
	name string
	ps   string
}

// runInstallPart: بينفّذ جزء واحد بمهلته، وبيرجّع الـJSON أو سبب الفشل.
func runInstallPart(p psPart) (map[string]any, string, bool) {
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", psUTF8+p.ps)
	hideWindow(cmd)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	type res struct {
		out []byte
		err error
	}
	ch := make(chan res, 1)
	go func() {
		out, err := cmd.Output()
		ch <- res{out, err}
	}()
	select {
	case r := <-ch:
		t := strings.TrimSpace(string(r.out))
		if t == "" {
			why := strings.TrimSpace(errBuf.String())
			if why == "" && r.err != nil {
				why = r.err.Error()
			}
			if why == "" {
				why = "لم تُرجع أي بيانات"
			}
			return nil, why, false
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(t), &m); err != nil {
			return nil, "رد غير مفهوم من ويندوز: " + firstN(t, 160), false
		}
		return m, "", false
	case <-time.After(installPartTimeout):
		if cmd.Process != nil {
			cmd.Process.Kill()
		}
		return nil, "استغرق أكثر من " + itoa(int(installPartTimeout.Seconds())) + " ثانية فأُوقف", true
	}
}

func probeInstall() (map[string]any, string) {
	parts := []psPart{
		{"نظام التشغيل والذاكرة", psInstallOS},
		{"الإقلاع وSecure Boot وTPM", psInstallFW},
		{"الأقراص والفلاشات", psInstallDisks},
		{"البرامج المثبتة", psInstallApps},
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	out := map[string]any{}
	var errs, slow []string
	for _, p := range parts {
		wg.Add(1)
		go func(p psPart) {
			defer wg.Done()
			m, why, timedOut := runInstallPart(p)
			mu.Lock()
			defer mu.Unlock()
			if why != "" {
				errs = append(errs, p.name+": "+why)
				if timedOut {
					slow = append(slow, p.name)
				}
				return
			}
			for k, v := range m {
				out[k] = v
			}
		}(p)
	}
	wg.Wait()
	// أساسي: نظام التشغيل والذاكرة. من غيره مفيش فايدة من الفحص كله.
	if _, ok := out["Caption"]; !ok && len(errs) > 0 {
		return nil, strings.Join(errs, " · ")
	}
	if len(errs) > 0 {
		out["_errs"] = errs
		out["_slow"] = slow
	}
	return out, ""
}

// netCategory: تصنيف الشبكة الحالية (خاصة/عامة) — للقراءة بس، من غير صلاحيات مدير
func netCategory() ([]string, error) {
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command",
		`$p=Get-NetConnectionProfile -ErrorAction SilentlyContinue; if($p){($p | ForEach-Object { $_.NetworkCategory }) -join ','}`)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return nil, nil
	}
	var cats []string
	for _, c := range strings.Split(s, ",") {
		if c = strings.TrimSpace(c); c != "" {
			cats = append(cats, c)
		}
	}
	return cats, nil
}
