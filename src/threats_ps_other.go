//go:build !windows

package main

import "time"

// على غير ويندوز مفيش Defender، فبنقولها صريح بدل ما نرجّع قائمة فاضية.
func readThreatHistory(now time.Time) threatReport {
	return threatReport{ReadAt: now.Format(time.RFC3339), Rows: []threatRow{},
		Why: "قسم التهديدات بيقرا سجل Windows Defender، وده متاح على ويندوز بس."}
}
