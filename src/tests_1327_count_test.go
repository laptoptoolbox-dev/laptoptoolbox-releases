package main

// 1.3.26 كانت بتقول «اتمسح ٥٠٠٠» لما اتمسح ٢٠٠٠٠، لأن العدد كان بياخده من طول
// سجل المسارات (مقفول عند ٥٠٠٠). الاختبار ده بيثبت إن العدد بقى حقيقي.

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestDeletedCountIsRealNotLogLength(t *testing.T) {
	withDataDir(t)
	resetDeleted()
	for i := 0; i < 6000; i++ {
		recordDeleted("/x/file" + itoa(i) + ".tmp")
	}
	p, n, logged, trunc := writeManifest("usertemp")
	if n != 6000 {
		t.Fatalf("العدد اللي رجع %d بدل ٦٠٠٠", n)
	}
	if logged != 5000 || !trunc {
		t.Fatalf("السجل: logged=%d truncated=%v", logged, trunc)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("قراءة السجل: %v", err)
	}
	var m struct {
		Count     int64    `json:"count"`
		Logged    int      `json:"logged"`
		Truncated bool     `json:"truncated"`
		Paths     []string `json:"paths"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("السجل مش مقروء: %v", err)
	}
	if m.Count != 6000 {
		t.Fatalf("العدد في الملف %d بدل ٦٠٠٠", m.Count)
	}
	if m.Logged != 5000 || len(m.Paths) != 5000 {
		t.Fatalf("السجل لازم يقف عند ٥٠٠٠ مسار: logged=%d paths=%d", m.Logged, len(m.Paths))
	}
	if !m.Truncated {
		t.Fatal("السجل لازم يقول إنه مقتطع")
	}
	// بعد التصفير العدد يبدأ من صفر — مفيش عدّاد بيسرب من بند لبند.
	resetDeleted()
	if _, n2, _, _ := writeManifest("usertemp"); n2 != 0 {
		t.Fatalf("بعد التصفير العدد %d بدل صفر", n2)
	}
}

// حماية من الرجوع: العدد لازم يتزود لكل ملف، والسجل هو اللي بيتقفل.
func TestDeletedCounterIsIndependentOfLog(t *testing.T) {
	src := readFileOrFail(t, "clean.go")
	for _, want := range []string{"delTotal++", "delLogCap", "return p, int(total)"} {
		if !strings.Contains(src, want) {
			t.Fatalf("clean.go ناقص «%s»", want)
		}
	}
	if strings.Contains(src, "return p, len(paths)") {
		t.Fatal("رجعت لطول السجل كعدد منفّذ")
	}
}
