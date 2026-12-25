package main

// 1.4.79: أمر القناة «space» — قراءة بس، JSON بالقيم، ومفيش صفر كداب.

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestSpaceCmdRegistered(t *testing.T) {
	if _, ok := allowedCmds["space"]; !ok {
		t.Fatal("space مش في allowedCmds")
	}
	if !readOnly["space"] {
		t.Fatal("space لازم يكون قراءة بس")
	}
	if _, ok := cmdTitles["space"]; !ok {
		t.Fatal("space مش في cmdTitles")
	}
	if _, ok := resourceFor["space"]; !ok {
		t.Fatal("space مش في خريطة الموارد")
	}
	b, err := os.ReadFile("channel.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, `case "space":`) {
		t.Fatal("مفيش تنفيذ للأمر")
	}
	if !strings.Contains(src, "buildSpaceCmdReply()") {
		t.Fatal("الأمر مش بيبني الرد")
	}
}

func TestSpaceCmdReplyHasValues(t *testing.T) {
	oldF, oldM := planFreeFn, planMeasure
	t.Cleanup(func() { planFreeFn, planMeasure = oldF, oldM })
	letter := sysDriveLetter()
	planFreeFn = func(l string) (int64, int64, bool) {
		if l == letter {
			return 7 * planGB, 100 * planGB, true
		}
		return 0, 0, false
	}
	planMeasure = func(it cleanItem) (int64, bool, bool, string) {
		switch it.ID {
		case "usertemp":
			return 2 * planGB, true, false, ""
		case "recycle":
			return planGB, true, false, ""
		}
		if it.Special == "delivopt" {
			return 0, false, false, "بيتقاس وقت التنفيذ"
		}
		return 0, true, false, ""
	}
	r := buildSpaceCmdReply()
	if r.Version == "" || r.At == "" || r.Drive != letter {
		t.Fatalf("ترويسة ناقصة: %+v", r)
	}
	if r.FreeC != 7*planGB || !r.FreeCMeasured {
		t.Fatalf("freeC غلط: %d", r.FreeC)
	}
	if r.TotalFreed != 3*planGB || r.Projected != 10*planGB {
		t.Fatalf("المجاميع غلط: %d / %d", r.TotalFreed, r.Projected)
	}
	if r.Enough || r.Short != 15*planGB || !r.NeedsDecision {
		t.Fatalf("الحكم غلط: enough=%v short=%d", r.Enough, r.Short)
	}
	var ex, notEx int
	for _, it := range r.Items {
		if it.Measured && it.Bytes > 0 {
			ex++
		} else {
			notEx++
		}
	}
	if ex == 0 || notEx == 0 {
		t.Fatalf("لازم بنود مقاسة وغير مقاسة: %d/%d", ex, notEx)
	}
	// JSON لازم يتفك ويرجّع نفس القيم.
	var back spaceCmdReply
	js := spaceCmdJSON(r)
	if err := json.Unmarshal([]byte(js), &back); err != nil {
		t.Fatalf("الرد مش JSON: %v", err)
	}
	if back.FreeC != r.FreeC || len(back.Items) != len(r.Items) {
		t.Fatalf("الرد اتفك غلط: %+v", back)
	}
	for _, k := range []string{`"freeC"`, `"totalFreed"`, `"projected"`, `"enough"`, `"items"`, `"top10"`, `"recycle"`, `"needsDecision"`} {
		if !strings.Contains(js, k) {
			t.Fatalf("الـJSON ناقص %s", k)
		}
	}
}

// أمر القياس قراءة بس: مفيش أي حذف أو كتابة في ملف الأمر.
func TestSpaceCmdIsReadOnly(t *testing.T) {
	b, err := os.ReadFile("spacecmd_1479.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, bad := range []string{"os.Remove", "os.RemoveAll", "os.Rename", "os.WriteFile", "exec.Command"} {
		if strings.Contains(src, bad) {
			t.Fatalf("أمر القياس ممنوع فيه %s", bad)
		}
	}
}
