package main

import (
	"fmt"
	"strings"
)

// هامش الأمان فوق حجم النسخة: ٥٪ + ٢ جيجابايت، عشان ما نلزقش القرص في آخره.
const backupMarginPct = 0.05
const backupMarginGB = 2.0

// pickBackupDrive: بيختار أكبر قرص ثابت غير قرص النظام وفيه مساحة كافية.
// الأقراص اللي بتيجي من الفحص هي DriveType=3 بس (قرص ثابت محلي)،
// يعني قرص الشبكة (4) والقرص القابل للإزالة (2) مستثنيين من الاستعلام نفسه.
// بيرجع (حرف القرص، سبب الرفض) — واحد منهم بس بيكون مليان.
func pickBackupDrive(disks []autoDisk, needGB float64, systemLetter string) (string, string) {
	sys := strings.ToUpper(strings.TrimSpace(systemLetter))
	if sys == "" {
		sys = "C:"
	}
	if !strings.HasSuffix(sys, ":") {
		sys += ":"
	}
	need := needGB*(1+backupMarginPct) + backupMarginGB
	best := ""
	bestFree := 0.0
	others := 0
	for _, d := range disks {
		l := strings.ToUpper(strings.TrimSpace(d.Letter))
		if l == "" || l == sys {
			continue
		}
		others++
		if d.Free < need {
			continue
		}
		if best == "" || d.Free > bestFree {
			best, bestFree = l, d.Free
		}
	}
	if best != "" {
		return best, ""
	}
	if others == 0 {
		return "", "مفيش قرص تاني غير قرص النظام"
	}
	return "", fmt.Sprintf("مفيش قرص غير قرص النظام فيه مساحة كافية (محتاجين %.1f جيجابايت فاضية)", need)
}

// backupFolderName: اسم المجلد اللي النسخة بتتكتب فيه على القرص التاني.
func backupFolderName() string { return "LaptopToolbox-backup" }
