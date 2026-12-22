package main

// 1.4.70 (ملاحظة الـQA): لو قراءة C فشلت، needed/short مايتكتبوش صفر كأنهم
// نتيجة قياس. لازم يقولوا «مش مقاس» صريحة — في الملف وفي السجل.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSpaceReportAggregatesUnmeasuredWhenCDown(t *testing.T) {
	r := spaceReport1469{
		Drives: []spaceDrive{{Letter: "C", Measured: false}},
		Items:  []spaceItem1469{{ID: "msocache", Bytes: 1 << 30, Measured: true, Moveable: true}},
	}
	finalizeSpaceReport1469(&r)
	if r.NeededMeasured || r.ShortMeasured {
		t.Fatalf("لازم needed/short يبقوا مش مقاسين: needed=%v short=%v", r.NeededMeasured, r.ShortMeasured)
	}
	b, _ := json.Marshal(r)
	s := string(b)
	if !strings.Contains(s, `"install_needed_measured":false`) || !strings.Contains(s, `"install_short_measured":false`) {
		t.Fatalf("الملف مش بيقول إنهم مش مقاسين: %s", s)
	}
}

func TestSpaceReportAggregatesMeasuredWhenCUp(t *testing.T) {
	r := spaceReport1469{
		Drives:   []spaceDrive{{Letter: "C", Free: 10 << 30, Total: 100 << 30, Measured: true}},
		Items:    []spaceItem1469{{ID: "msocache", Bytes: 2 << 30, Measured: true, Moveable: true}},
		Moveable: 2 << 30,
	}
	finalizeSpaceReport1469(&r)
	if !r.NeededMeasured || !r.ShortMeasured {
		t.Fatalf("لازم needed/short يبقوا مقاسين: needed=%v short=%v", r.NeededMeasured, r.ShortMeasured)
	}
	if r.Needed != installNeededBytes {
		t.Fatalf("المطلوب لازم %d، طلع %d", installNeededBytes, r.Needed)
	}
	want := installNeededBytes - (10<<30 + 2<<30)
	if r.Short != want {
		t.Fatalf("الناقص لازم %d، طلع %d", want, r.Short)
	}
}
