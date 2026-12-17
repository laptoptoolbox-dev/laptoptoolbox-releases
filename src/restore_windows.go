//go:build windows

package main

// 1.4.41: إنشاء نقطة استعادة والتأكد منها — ويندوز بس.
// 1.4.52: مهلة الإنشاء بقت ١٥ دقيقة (خمسة كانت بتقطع على جهاز بطيء فعلًا)،
// وبنقدر نسأل ويندوز عن نقطة موجودة بدل ما نعمل واحدة جديدة.

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// restoreScript: Checkpoint-Computer ثم تأكيد بـGet-ComputerRestorePoint.
// التأكيد إلزامي: ويندوز بيرجع نجاح من غير ما يعمل نقطة لو كان لسه في نافذة
// الـ٢٤ ساعة، فالفحص على وجود نقطة بالاسم ده بعد الإنشاء هو الدليل.
// مفيش أي تغيير في إعدادات النظام هنا.
const restoreScript = `$ErrorActionPreference='Stop'
$d=$env:LTB_RP_DESC
try { Checkpoint-Computer -Description $d -RestorePointType 'MODIFY_SETTINGS' -ErrorAction Stop }
catch { [pscustomobject]@{ok=$false; why=[string]$_.Exception.Message}|ConvertTo-Json -Compress; exit 0 }
$all=@(Get-ComputerRestorePoint -ErrorAction SilentlyContinue)
$mine=@($all | Where-Object { $_.Description -eq $d })
if($mine.Count -eq 0){ [pscustomobject]@{ok=$false; why='__NOPOINT__'}|ConvertTo-Json -Compress; exit 0 }
$p=$mine | Sort-Object SequenceNumber | Select-Object -Last 1
[pscustomobject]@{ok=$true; seq=[int]$p.SequenceNumber; desc=[string]$p.Description; created=[string]$p.CreationTime}|ConvertTo-Json -Compress`

// restoreListScript: أحدث نقطة استعادة موجودة على الجهاز — قراءة بس.
const restoreListScript = `$ErrorActionPreference='Stop'
$all=@(Get-ComputerRestorePoint -ErrorAction SilentlyContinue)
if($all.Count -eq 0){ [pscustomobject]@{ok=$false}|ConvertTo-Json -Compress; exit 0 }
$p=$all | Sort-Object SequenceNumber | Select-Object -Last 1
[pscustomobject]@{ok=$true; seq=[int]$p.SequenceNumber; desc=[string]$p.Description; created=[string]$p.CreationTime}|ConvertTo-Json -Compress`

func createRestorePoint(desc string, started time.Time) (restoreResult, error) {
	if !isElevated() {
		return restoreResult{}, errors.New("البرنامج مش مرفوع بصلاحية مسؤول، ونقطة الاستعادة محتاجة الصلاحية دي")
	}
	r := runCmdTimeout("powershell.exe",
		[]string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", psUTF8 + restoreScript},
		[]string{"LTB_RP_DESC=" + desc}, restoreCreateTimeout)
	if r.TimedOut {
		return restoreResult{}, errors.New("نقطة الاستعادة خدت وقت أطول من المسموح فوقفت، ومش متأكد إنها اتعملت")
	}
	var m struct {
		OK      bool   `json:"ok"`
		Why     string `json:"why"`
		Seq     int    `json:"seq"`
		Desc    string `json:"desc"`
		Created string `json:"created"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(r.Out)), &m); err != nil {
		if r.Err != "" {
			return restoreResult{}, errors.New(restoreWhyArabic(r.Err))
		}
		return restoreResult{}, errors.New("رد غير مفهوم من ويندوز وأنا بعمل نقطة الاستعادة")
	}
	if !m.OK {
		return restoreResult{}, errors.New(restoreWhyArabic(m.Why))
	}
	return restoreResult{Seq: m.Seq, Created: restoreWmiTime(m.Created)}, nil
}

// existingRestorePoint: أحدث نقطة استعادة على الجهاز لو عمرها أقل من maxAge.
// قراءة بس — مابتغيّرش حاجة. بترجع false لو مفيش نقطة أو مش قادر أتأكد.
func existingRestorePoint(maxAge time.Duration) (restorePointInfo, bool) {
	r := runCmdTimeout("powershell.exe",
		[]string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", psUTF8 + restoreListScript},
		nil, 90*time.Second)
	if r.TimedOut {
		return restorePointInfo{}, false
	}
	var m struct {
		OK      bool   `json:"ok"`
		Seq     int    `json:"seq"`
		Desc    string `json:"desc"`
		Created string `json:"created"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(r.Out)), &m); err != nil || !m.OK {
		return restorePointInfo{}, false
	}
	if !restorePointFresh(m.Created, maxAge, time.Now()) {
		return restorePointInfo{}, false
	}
	return restorePointInfo{Seq: m.Seq, Name: m.Desc, Created: restoreWmiTime(m.Created)}, true
}
