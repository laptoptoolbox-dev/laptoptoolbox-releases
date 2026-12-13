package main

// 1.3.22: تشخيص سلة المحذوفات لازم يقول الحقيقة: كام ملف، كام قابل للمسح،
// وكام مرفوض وليه — من غير أي مسار.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecycleProbeCountsDeletableAndRejected(t *testing.T) {
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{
		"S-1-5-21-1001/ok1.txt":  "a",
		"S-1-5-21-1001/ok2.txt":  "b",
		"S-1-5-21-1001/busy.txt": "c",
	})
	busy := filepath.Join(root, "$Recycle.Bin", "S-1-5-21-1001", "busy.txt")
	open := func(p string) error {
		if p == busy {
			return errors.New("The process cannot access the file because it is being used by another process")
		}
		return nil
	}
	rep := recycleProbe([]string{root}, "S-1-5-21-1001", open)
	if len(rep.Drives) != 1 || len(rep.Drives[0].SIDs) != 1 {
		t.Fatalf("الفحص مش راجع قرص/SID صح: %+v", rep.Drives)
	}
	s := rep.Drives[0].SIDs[0]
	if s.Files != 3 || s.Deletable != 2 {
		t.Fatalf("المتوقع ٣ ملف و٢ قابل للمسح، طلع %d و%d", s.Files, s.Deletable)
	}
	if s.Codes["الملف مستخدم من برنامج تاني"] != 1 {
		t.Fatalf("سبب الرفض مش مسجّل بالعربي: %+v", s.Codes)
	}
	if !rep.Match {
		t.Fatal("فولدر الـSID بتاع المستخدم موجود والفحص قال مش موجود")
	}
	if !strings.Contains(rep.Summary, "مرفوض 1") || !strings.Contains(rep.Summary, "قابل للمسح 2") {
		t.Fatalf("الملخص مش بالأرقام: %q", rep.Summary)
	}
}

func TestRecycleProbeFlagsForeignSID(t *testing.T) {
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{"S-1-5-21-9999/x.txt": "a"})
	rep := recycleProbe([]string{root}, "S-1-5-21-1001", func(string) error { return nil })
	if rep.Match {
		t.Fatal("قال إن فولدر المستخدم موجود وهو مش موجود")
	}
	if !strings.Contains(rep.Summary, "مفيش فولدر للمستخدم الحالي") {
		t.Fatalf("الملخص مش بيقول إن الملفات لمستخدم تاني: %q", rep.Summary)
	}
}

func TestRecycleProbeIsReadOnly(t *testing.T) {
	root := t.TempDir()
	mkRecycleTree(t, root, map[string]string{"S-1-5-21-1001/keep.txt": "data"})
	rep := recycleProbe([]string{root}, "S-1-5-21-1001", func(string) error { return nil })
	if rep.Drives[0].SIDs[0].Deletable != 1 {
		t.Fatalf("الفحص مش شايف الملف: %+v", rep.Drives)
	}
	if _, err := os.Stat(filepath.Join(root, "$Recycle.Bin", "S-1-5-21-1001", "keep.txt")); err != nil {
		t.Fatal("الفحص مسح ملف — لازم يكون قراءة بس")
	}
}

func TestReasonsFromStripsPaths(t *testing.T) {
	got := reasonsFrom([]string{
		`C:\$Recycle.Bin\S-1-5-21-1001\$R1.txt — مرفوض: مفيش صلاحية على الملف`,
		`C:\$Recycle.Bin\S-1-5-21-1001\$R2.txt — مرفوض: مفيش صلاحية على الملف`,
	})
	if got["مرفوض: مفيش صلاحية على الملف"] != 2 {
		t.Fatalf("العدّاد غلط: %+v", got)
	}
	for k := range got {
		if strings.Contains(k, `C:\`) || strings.Contains(k, "S-1-5") {
			t.Fatalf("السبب فيه مسار: %q", k)
		}
	}
}
