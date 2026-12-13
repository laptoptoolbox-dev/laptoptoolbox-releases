package main

// 1.4.24: سطر قراءة جهاز التسطيب — كل حقل مقروء بيظهر، والمش مقروء بيقولها.

import (
	"strings"
	"testing"
)

func TestInstallAdviceLineShowsMeasuredFields(t *testing.T) {
	d := map[string]any{
		"Caption": "Microsoft Windows 10 Pro", "Build": "19045", "Cpu": "Intel Core i5-8250U",
		"CpuCores": float64(4), "RAM": float64(3935000000), "Free": float64(16000000000), "Total": float64(77000000000),
		"Firmware": "UEFI", "SecureBoot": float64(1), "Tpm": "2.0", "TpmEnabled": true, "TpmActivated": true,
		"Disks": []any{map[string]any{"FriendlyName": "SAMSUNG MZVLW256", "BusType": "NVMe", "PartitionStyle": "GPT"}},
	}
	line := installAdviceLine(d, "")
	for _, want := range []string{"Windows 10", "19045", "i5-8250U", "UEFI", "Secure Boot: مفعّل", "TPM: 2.0", "NVMe"} {
		if !strings.Contains(line, want) {
			t.Fatalf("السطر ناقص %q: %s", want, line)
		}
	}
}

func TestInstallAdviceLineSaysUnreadNotZero(t *testing.T) {
	line := installAdviceLine(map[string]any{"Caption": "Windows 10 Pro"}, "")
	if !strings.Contains(line, "TPM: مش مقروء") {
		t.Fatalf("TPM مش مقروء لازم تتقال صريح: %s", line)
	}
	if !strings.Contains(line, "Secure Boot: مش مقروء") {
		t.Fatalf("Secure Boot مش مقروء لازم تتقال صريح: %s", line)
	}
}

func TestInstallAdviceLineReportsProbeFailure(t *testing.T) {
	line := installAdviceLine(nil, "PowerShell مش بيرد")
	if !strings.Contains(line, "فشلت") || !strings.Contains(line, "PowerShell") {
		t.Fatalf("فشل القراءة لازم يبان بسببه: %s", line)
	}
}
