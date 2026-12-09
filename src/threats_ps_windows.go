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
	rep := threatReportFrom([]byte(det), []byte(thr), now)
	if !rep.OK && detErr != nil {
		rep.Why = "مش قادر أقرا سجل Defender: " + detErr.Error()
	}
	if rep.OK && thrErr != nil && len(rep.Rows) == 0 {
		rep.Why = "مش قادر أقرا أسماء التهديدات من Defender: " + thrErr.Error()
	}
	return rep
}
