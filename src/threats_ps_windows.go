//go:build windows

package main

// قراءة سجل Defender المحلي. قراءة فقط: مفيش كتابة ولا إنترنت ولا تنفيذ
// أي حاجة Defender رجّعها.

import (
	"time"
)

const mpDetectionsCmd = `Get-MpThreatDetection | Select-Object ThreatID,DetectionID,InitialDetectionTime,ProcessName,Resources,ThreatStatusID,CleaningActionID,CurrentThreatExecutionStatusID,ActionSuccess | ConvertTo-Json -Depth 4`
const mpThreatsCmd = `Get-MpThreat | Select-Object ThreatID,ThreatName,SeverityID,IsActive,Resources | ConvertTo-Json -Depth 4`

func readThreatHistory(now time.Time) threatReport {
	det, detErr := hiddenOut("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", mpDetectionsCmd)
	thr, thrErr := hiddenOut("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", mpThreatsCmd)
	// أي فشل في الأمرين = قراءة فاشلة، مش سجل فاضي.
	var rerr error
	if detErr != nil {
		rerr = detErr
	} else if thrErr != nil {
		rerr = thrErr
	}
	return threatReportFrom([]byte(det), []byte(thr), rerr, now)
}
