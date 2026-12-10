//go:build windows

package main

import (
	"encoding/json"
	"strings"
	"time"
)

// قراءة حالة تشفير قرص النظام — للقراءة بس، ومحتاجة صلاحية مدير.
const psDiskCrypt = `$ErrorActionPreference='SilentlyContinue'
$s=$null
try{$v=Get-CimInstance -Namespace root\cimv2\security\microsoftvolumeencryption -ClassName Win32_EncryptableVolume -ErrorAction Stop|Where-Object{$_.DriveLetter -eq $env:SystemDrive.TrimEnd(':')}|Select-Object -First 1;if($v){$s=[string]$v.ProtectionStatus}}catch{}
[pscustomobject]@{Status=$s}|ConvertTo-Json -Compress`

// مفتاح التفعيل من الفيرموير — للقراءة بس، وممكن يرجع فاضي من غير صلاحية مدير.
const psOEMKey = `$ErrorActionPreference='SilentlyContinue'
$k=''
try{$k=[string](Get-CimInstance -ClassName SoftwareLicensingService -ErrorAction Stop).OA3xOriginalProductKey}catch{}
[pscustomobject]@{Key=$k}|ConvertTo-Json -Compress`

func readDiskCrypt() string {
	ps2["diskCrypt"] = psDiskCrypt
	out, ok := runPS2("diskCrypt", "", 20*time.Second)
	if !ok {
		return "unknown"
	}
	var v struct{ Status string }
	if json.Unmarshal([]byte(strings.TrimSpace(out)), &v) != nil {
		return "unknown"
	}
	switch v.Status {
	case "0":
		return "off"
	case "1":
		return "on"
	}
	return "unknown"
}

func readOEMKey() string {
	ps2["oemKey"] = psOEMKey
	out, ok := runPS2("oemKey", "", 20*time.Second)
	if !ok {
		return "unknown"
	}
	var v struct{ Key string }
	if json.Unmarshal([]byte(strings.TrimSpace(out)), &v) != nil {
		return "unknown"
	}
	if strings.TrimSpace(v.Key) == "" {
		// فاضي ممكن يعني «مفيش مفتاح» أو «مش مسموح» — مش بنفرّق من غير دليل.
		return "unknown"
	}
	return "present"
}

// collectInstallAdvice: بيجمع اللي اتقاس ويطلّع التقرير. قراءة بس.
func collectInstallAdvice() instAdvice {
	data, errText := probeInstall()
	src := adviceSources{Probe: data, ProbeErr: errText}
	src.BitLocker = readDiskCrypt()
	src.OEMKey = readOEMKey()
	if files := isoFiles(); len(files) > 0 {
		if b, ok := files[0]["bytes"].(int64); ok {
			src.ISO = b
		}
	}
	bkMu.Lock()
	rep := bkLastRun
	bkMu.Unlock()
	if rep == nil {
		// بعد إعادة التشغيل: النسخة المحفوظة على القرص هي السجل.
		if saved, at, ok := loadBackupState(); ok {
			rep = saved
			src.BackupAt = at
		}
	}
	if rep != nil {
		src.BackupKnown = true
		src.BackupVerified = rep.Verified
		src.BackupFiles = rep.Files
		src.BackupBytes = rep.Bytes
		src.BackupDir = rep.DstDir
	}
	rh, _, rhErr := loadReleaseHealth(dataDirPath(), nil, 24*time.Hour)
	src.RH, src.RHErr = rh, rhErr
	return buildAdvice(measurementsFrom(src))
}
