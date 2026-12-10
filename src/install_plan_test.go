package main

import (
	"strings"
	"testing"
)

func okInput() InstInput {
	return InstInput{
		Backup:        &BackupReport{Verified: true, Files: 120, Bytes: 2 << 30, DstDir: "D:\\backup-2026-12-08", Reason: ""},
		OEMKey:        "present",
		BitLocker:     "off",
		DiskConfirmed: true,
		DiskID:        "disk-0",
		WindowsBuild:  26100,
	}
}

func gateByID(p *InstPlan, id string) *InstGate {
	for i := range p.Gates {
		if p.Gates[i].ID == id {
			return &p.Gates[i]
		}
	}
	return nil
}

func TestPlanReadyWhenAllGatesPass(t *testing.T) {
	p := buildInstallPlan(okInput())
	if !p.Ready || p.Blockers != 0 || p.Unknowns != 0 {
		t.Fatalf("الخطة المفروض جاهزة: ready=%v blockers=%d unknowns=%d gates=%+v", p.Ready, p.Blockers, p.Unknowns, p.Gates)
	}
	if p.Path != "reset" {
		t.Fatalf("المسار المفروض إعادة الضبط: %q", p.Path)
	}
	if !strings.Contains(p.WipeNote, "تحذف") {
		t.Fatalf("نص التحذير مش صريح: %q", p.WipeNote)
	}
	// النسخة بتتعرض بالحجم والمسار (شرط المالك)
	b := gateByID(p, "backup")
	if b == nil || !strings.Contains(b.Why, "D:\\backup-2026-12-08") || !strings.Contains(b.Why, "جيجابايت") {
		t.Fatalf("بوابة النسخة مش بتعرض المسار والحجم: %+v", b)
	}
}

func TestPlanBlocksWithoutBackup(t *testing.T) {
	in := okInput()
	in.Backup = nil
	p := buildInstallPlan(in)
	if p.Ready {
		t.Fatal("الخطة جاهزة من غير نسخة احتياطية")
	}
	if g := gateByID(p, "backup"); g == nil || g.State != "blocked" {
		t.Fatalf("بوابة النسخة المفروض blocked: %+v", g)
	}
}

func TestPlanBlocksUnverifiedBackup(t *testing.T) {
	in := okInput()
	in.Backup = &BackupReport{Verified: false, Files: 10, Reason: "3 ملف فشل أو بصمته مش مطابقة"}
	p := buildInstallPlan(in)
	if p.Ready {
		t.Fatal("الخطة جاهزة ونسخة مش متحققة")
	}
	if g := gateByID(p, "backup"); g == nil || g.State != "blocked" || !strings.Contains(g.Why, "مش متحققة") {
		t.Fatalf("بوابة النسخة لازم تمنع وتقول السبب: %+v", g)
	}
}

func TestPlanBlocksBackupOnSameDisk(t *testing.T) {
	in := okInput()
	in.Backup.SameVolume = true
	p := buildInstallPlan(in)
	if p.Ready {
		t.Fatal("الخطة جاهزة والنسخة على نفس قرص النظام")
	}
	if g := gateByID(p, "backup"); g == nil || g.State != "blocked" || !strings.Contains(g.Why, "نفس قرص النظام") {
		t.Fatalf("لازم يمنع النسخة على نفس القرص: %+v", g)
	}
}

func TestPlanStopsWhenOEMKeyAbsent(t *testing.T) {
	in := okInput()
	in.OEMKey = "absent"
	p := buildInstallPlan(in)
	if p.Ready {
		t.Fatal("الخطة جاهزة ومفيش مفتاح تفعيل")
	}
	if g := gateByID(p, "oem"); g == nil || g.State != "blocked" {
		t.Fatalf("قرار المالك: نقف ونقول لو المفتاح مش موجود. البوابة: %+v", g)
	}
}

func TestPlanUnknownIsNotReady(t *testing.T) {
	in := okInput()
	in.OEMKey = "unknown"
	in.OEMWhy = "الصلاحية مرفوضة"
	p := buildInstallPlan(in)
	if p.Ready {
		t.Fatal("الخطة جاهزة وفيها قيمة غير معروفة")
	}
	if p.Unknowns != 1 {
		t.Fatalf("لازم يتعدّى كـ«غير معروف» مش «تمام»: unknowns=%d", p.Unknowns)
	}
	if g := gateByID(p, "oem"); g == nil || g.State != "unknown" || !strings.Contains(g.Why, "الصلاحية مرفوضة") {
		t.Fatalf("لازم يذكر السبب: %+v", g)
	}
}

func TestPlanBlocksWithoutDiskConfirmation(t *testing.T) {
	in := okInput()
	in.DiskConfirmed = false
	p := buildInstallPlan(in)
	if p.Ready {
		t.Fatal("الخطة جاهزة من غير تأكيد القرص")
	}
	if g := gateByID(p, "disk"); g == nil || g.State != "blocked" {
		t.Fatalf("تأكيد القرص لازم يمنع: %+v", g)
	}
}

func TestPlanBlocksBitLockerOn(t *testing.T) {
	in := okInput()
	in.BitLocker = "on"
	p := buildInstallPlan(in)
	if p.Ready {
		t.Fatal("الخطة جاهزة والتشفير مفعّل")
	}
	if g := gateByID(p, "bitlocker"); g == nil || g.State != "blocked" {
		t.Fatalf("التشفير لازم يمنع: %+v", g)
	}
}

// قرار المستخدم: مفيش فلاشة، والمسار التلقائي مايتغيّرش حتى لو فيه فلاشة متصلة.
func TestPlanNeverAutoSelectsUSB(t *testing.T) {
	in := okInput()
	in.USBReady = true
	p := buildInstallPlan(in)
	if p.Path != "reset" {
		t.Fatalf("المسار اتغيّر للفلاشة من غير طلب: %q", p.Path)
	}
}
