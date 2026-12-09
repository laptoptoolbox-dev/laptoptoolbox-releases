package main

import (
	"strings"
	"testing"
)

// بيختار أكبر قرص غير C: فيه مساحة كافية.
func TestPickBackupDrivePrefersLargest(t *testing.T) {
	disks := []autoDisk{
		{Letter: "C:", Total: 237, Free: 400},
		{Letter: "D:", Total: 465, Free: 200.4},
		{Letter: "E:", Total: 930, Free: 500},
	}
	got, why := pickBackupDrive(disks, 150, "C:")
	if got != "E:" || why != "" {
		t.Fatalf("اختار %q (%s) والمفروض E:", got, why)
	}
}

// مايختارش C: أبدًا حتى لو هي أكبر واحدة.
func TestPickBackupDriveNeverSystemDisk(t *testing.T) {
	disks := []autoDisk{{Letter: "C:", Total: 2000, Free: 1500}}
	got, why := pickBackupDrive(disks, 100, "C:")
	if got != "" || !strings.Contains(why, "مفيش قرص تاني") {
		t.Fatalf("رجع %q (%s) والمفروض يرفض", got, why)
	}
}

// قرص صغير مش كفاية: بيترفض، والسبب بيقول الرقم المطلوب.
func TestPickBackupDriveRefusesWhenTooSmall(t *testing.T) {
	disks := []autoDisk{{Letter: "C:", Total: 237, Free: 100}, {Letter: "D:", Total: 60, Free: 20}}
	got, why := pickBackupDrive(disks, 100, "C:")
	if got != "" || !strings.Contains(why, "مساحة") {
		t.Fatalf("رجع %q (%s) والمفروض يرفض", got, why)
	}
}

// لو فيه قرصين، واحد مش كفاية والتاني كفاية: بياخد الكفاية.
func TestPickBackupDriveSkipsTightDisk(t *testing.T) {
	disks := []autoDisk{{Letter: "D:", Total: 60, Free: 20}, {Letter: "E:", Total: 500, Free: 300}}
	got, why := pickBackupDrive(disks, 200, "C:")
	if got != "E:" || why != "" {
		t.Fatalf("اختار %q (%s) والمفروض E:", got, why)
	}
}

// حرف صغير أو مسافات: بيتطبّع.
func TestPickBackupDriveNormalizes(t *testing.T) {
	disks := []autoDisk{{Letter: "d:", Total: 465, Free: 200}}
	if got, why := pickBackupDrive(disks, 100, "c"); got != "D:" || why != "" {
		t.Fatalf("رجع %q (%s)", got, why)
	}
}
