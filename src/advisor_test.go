package main

import (
	"testing"
	"time"
)

func byID(f []advisorFinding, id string) (advisorFinding, bool) {
	for _, x := range f {
		if x.ID == id {
			return x, true
		}
	}
	return advisorFinding{}, false
}

func TestAdvisorDiskRules(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	const g = int64(1) << 30
	cases := []struct {
		name   string
		free   int64
		total  int64
		want   string
		absent string
	}{
		{"حرجة ٢ من ٥٠٠", 2 * g, 500 * g, "disk_critical", ""},
		{"منخفضة ٦ من ٥٠٠", 6 * g, 500 * g, "disk_low", ""},
		{"منخفضة بالنسبة ١٠ من ٢٠٠", 10 * g, 200 * g, "disk_low", ""},
		{"مقبولة ١٠٠ من ٥٠٠", 100 * g, 500 * g, "", "disk_low"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := advisorMetrics{SpaceOK: true, FreeBytes: c.free, TotalBytes: c.total}
			f := advisorFindings(m, now, nil)
			if c.want != "" {
				got, ok := byID(f, c.want)
				if !ok {
					t.Fatalf("متوقع %s ومجاش. النتائج: %v", c.want, ids(f))
				}
				if got.Found == "" || got.Why == "" || got.Step == "" || got.Confidence == "" {
					t.Fatalf("نص ناقص في الاقتراح: %+v", got)
				}
			}
			if c.absent != "" {
				if _, ok := byID(f, c.absent); ok {
					t.Fatalf("مش متوقع %s", c.absent)
				}
			}
		})
	}
}

func TestAdvisorSpaceUnknown(t *testing.T) {
	f := advisorFindings(advisorMetrics{SpaceWhy: "لم يُرجع النظام أرقام المساحة"}, time.Now(), nil)
	got, ok := byID(f, "space_unknown")
	if !ok {
		t.Fatalf("لازم يطلع «مش قادر أقيس»، النتائج: %v", ids(f))
	}
	if !got.Unknown || got.Level != levelNone {
		t.Fatalf("لازم يبقى غير معروف: %+v", got)
	}
	if got.Found == "" || got.Why == "" || got.Step == "" {
		t.Fatalf("نص ناقص: %+v", got)
	}
}

func TestAdvisorWUAndEnv(t *testing.T) {
	now := time.Now()
	f := advisorFindings(advisorMetrics{SpaceOK: true, FreeBytes: 100 << 30, TotalBytes: 500 << 30,
		WUOK: true, WUPending: 3, EnvOK: true, PSVersion: "5.1.19041.1"}, now, nil)
	got, ok := byID(f, "wu_pending")
	if !ok {
		t.Fatalf("متوقع wu_pending: %v", ids(f))
	}
	if got.Found != "عدد التحديثات المؤجلة: 3." {
		t.Fatalf("النص لازم يذكر العدد: %q", got.Found)
	}
	if _, ok := byID(f, "ps_old"); ok {
		t.Fatal("PowerShell 5.1 مش قديم")
	}
	if _, ok := byID(f, "running_admin"); ok {
		t.Fatal("مش مسؤول، مفيش اقتراح")
	}

	f2 := advisorFindings(advisorMetrics{SpaceOK: true, FreeBytes: 100 << 30, TotalBytes: 500 << 30,
		WUOK: true, WUPending: 0, EnvOK: true, PSVersion: "2.0", Admin: true}, now, nil)
	if _, ok := byID(f2, "ps_old"); !ok {
		t.Fatalf("PowerShell 2.0 لازم يطلع: %v", ids(f2))
	}
	if _, ok := byID(f2, "running_admin"); ok {
		t.Fatalf("1.4.32: البرنامج بيفتح مسؤول دايمًا — مفيش اقتراح «شغّلني كمسؤول»: %v", ids(f2))
	}
	if _, ok := byID(f2, "wu_pending"); ok {
		t.Fatal("صفر تحديثات مفيش اقتراح")
	}
}

func TestAdvisorGPUDriverAge(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	old := advisorMetrics{SpaceOK: true, FreeBytes: 100 << 30, TotalBytes: 500 << 30,
		GPUOK: true, GPUName: "Intel UHD", DriverDate: "20200115000000.000000-000"}
	f := advisorFindings(old, now, nil)
	got, ok := byID(f, "gpu_driver_old")
	if !ok {
		t.Fatalf("تعريف ٢٠٢٠ لازم يطلع قديم: %v", ids(f))
	}
	if got.Found == "" || got.Why == "" || got.Step == "" {
		t.Fatalf("نص ناقص: %+v", got)
	}

	fresh := old
	fresh.DriverDate = "20251101000000.000000-000"
	if _, ok := byID(advisorFindings(fresh, now, nil), "gpu_driver_old"); ok {
		t.Fatal("تعريف ٢٠٢٥ مش قديم")
	}

	bad := old
	bad.DriverDate = "غير معروف"
	if _, ok := byID(advisorFindings(bad, now, nil), "gpu_driver_old"); ok {
		t.Fatal("تاريخ غير مفهوم ميعملش اقتراح")
	}
}

func TestAdvisorRankingAndLearning(t *testing.T) {
	m := advisorMetrics{SpaceOK: true, FreeBytes: 1 << 30, TotalBytes: 500 << 30,
		WUOK: true, WUPending: 2, EnvOK: true, PSVersion: "2.0",
		GPUOK: true, GPUName: "X", DriverDate: "20200101000000.000000-000"}
	f := advisorFindings(m, time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), nil)
	if len(f) < 3 {
		t.Fatalf("متوقع ٣ اقتراحات على الأقل: %v", ids(f))
	}
	if f[0].Level != levelHigh {
		t.Fatalf("الأول لازم يكون خطر: %+v", f[0])
	}
	for i := 1; i < len(f); i++ {
		if levelWeight[f[i-1].Level] > levelWeight[f[i].Level] {
			t.Fatalf("الترتيب غلط: %v", ids(f))
		}
	}
	// التعلّم بيأثر على الترتيب جوه نفس المستوى
	m2 := advisorMetrics{SpaceOK: true, FreeBytes: 100 << 30, TotalBytes: 500 << 30,
		WUOK: true, WUPending: 0, EnvOK: true, PSVersion: "2.0", Admin: true,
		GPUOK: true, GPUName: "X", DriverDate: "20200101000000.000000-000"}
	a := advisorFindings(m2, time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), nil)
	b := advisorFindings(m2, time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), map[string]int{"ps_old": 5})
	if len(a) < 2 || len(b) < 2 {
		t.Fatalf("متوقع اقتراحين على الأقل: %v / %v", ids(a), ids(b))
	}
	if b[0].ID != "ps_old" {
		t.Fatalf("اللي اتقبل قبل كده لازم يتقدّم: %v", ids(b))
	}
}

func TestAdvisorParsers(t *testing.T) {
	if n := countPendingUpdates(`[{"Title":"a"},{"Title":"b"}]`); n != 2 {
		t.Fatalf("مصفوفة: %d", n)
	}
	if n := countPendingUpdates(`{"Title":"a"}`); n != 1 {
		t.Fatalf("كائن واحد: %d", n)
	}
	if n := countPendingUpdates(""); n != 0 {
		t.Fatalf("فاضي: %d", n)
	}
	if d, ok := driverDateOf("20200115"); !ok || d.Year() != 2020 || d.Month() != 1 || d.Day() != 15 {
		t.Fatalf("تاريخ: %v %v", d, ok)
	}
	if _, ok := driverDateOf("abc"); ok {
		t.Fatal("تاريخ غلط لازم يترفض")
	}
	if v, ok := psVersionOf("5.1.19041.1"); !ok || v != 5.1 {
		t.Fatalf("إصدار: %v %v", v, ok)
	}
	if _, ok := psVersionOf(""); ok {
		t.Fatal("فاضي مرفوض")
	}
	if n, _ := firstGPU(`[{"Name":"Intel","DriverDate":"20200115000000.000000-000"}]`); n != "Intel" {
		t.Fatalf("كرت: %q", n)
	}
}

func TestAdvisorEveryFindingHasText(t *testing.T) {
	// كل حالة فشل لازم تطلع نصًا كاملًا، مش سطر فاضي.
	metas := []advisorMetrics{
		{},
		{SpaceOK: true, FreeBytes: 1 << 30, TotalBytes: 10 << 30},
		{SpaceOK: true, FreeBytes: 100 << 30, TotalBytes: 500 << 30, WUOK: true, WUPending: 1},
	}
	for _, m := range metas {
		for _, f := range advisorFindings(m, time.Now(), nil) {
			if f.Title == "" || f.Found == "" || f.Why == "" || f.Step == "" || f.Confidence == "" {
				t.Fatalf("اقتراح ناقص: %+v", f)
			}
			if f.Level == "" {
				t.Fatalf("مفيش مستوى: %+v", f)
			}
		}
	}
}

func ids(f []advisorFinding) []string {
	out := make([]string, 0, len(f))
	for _, x := range f {
		out = append(out, x.ID)
	}
	return out
}
