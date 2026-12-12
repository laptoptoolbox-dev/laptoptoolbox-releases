package main

// اختبارات 1.4.6: أمر «أرقام الجهاز».
// اللي بيتختبر: الأرقام المطلقة بتيجي زي ما هي، واللي مش مقروء بيتقال صريح
// من غير صفر مكانه، والأمر قراءة بس ومحتاجش موافقة.

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func stubFactsProbes(t *testing.T, mem, disks Probe, rows []startupRow, startupErr error) {
	t.Helper()
	oldMem, oldDisks, oldStart := factsMemProbe, factsDisksProbe, factsStartupProbe
	factsMemProbe = func() Probe { return mem }
	factsDisksProbe = func() Probe { return disks }
	factsStartupProbe = func() ([]startupRow, error) { return rows, startupErr }
	t.Cleanup(func() {
		factsMemProbe, factsDisksProbe, factsStartupProbe = oldMem, oldDisks, oldStart
	})
}

func TestFactsPayloadReturnsAbsoluteNumbers(t *testing.T) {
	mem := Probe{OK: true, Data: []map[string]any{{"Total": int64(4 << 30), "Free": int64(1 << 30)}}}
	disks := Probe{OK: true, Data: []map[string]any{
		{"DeviceID": "D:", "Size": int64(180 << 30), "FreeSpace": int64(170 << 30)},
		{"DeviceID": "C:", "Size": int64(72 << 30), "FreeSpace": int64(15 << 30)},
	}}
	rows := []startupRow{{Name: "a", State: "on", Hive: "HKCU"}, {Name: "b", State: "off", Hive: "HKLM"}, {Name: "c", State: "on", Hive: "STARTUP"}}
	stubFactsProbes(t, mem, disks, rows, nil)

	out, err := factsPayload(time.Now())
	if err != nil {
		t.Fatalf("الأرقام فشلت: %v", err)
	}
	if got := out["ram_total_bytes"]; got != int64(4<<30) {
		t.Fatalf("الرام الكلية %v، والمتوقع %d", got, int64(4<<30))
	}
	if got := out["ram_free_bytes"]; got != int64(1<<30) {
		t.Fatalf("الرام الفاضية %v، والمتوقع %d", got, int64(1<<30))
	}
	if got := out["ram_total_mb"]; got != int64(4096) {
		t.Fatalf("الرام بالميجابايت %v، والمتوقع 4096", got)
	}
	list, ok := out["disks"].([]map[string]any)
	if !ok || len(list) != 2 {
		t.Fatalf("الأقراص %v، والمتوقع قرصين", out["disks"])
	}
	// مرتبة بالحرف: C: قبل D:
	if str(list[0], "drive") != "C:" || str(list[1], "drive") != "D:" {
		t.Fatalf("ترتيب الأقراص غلط: %v", list)
	}
	if got := list[0]["total_bytes"]; got != int64(72<<30) {
		t.Fatalf("حجم C %v، والمتوقع %d", got, int64(72<<30))
	}
	if got := list[0]["free_bytes"]; got != int64(15<<30) {
		t.Fatalf("فاضي C %v، والمتوقع %d", got, int64(15<<30))
	}
	if got := out["startup_count"]; got != 3 {
		t.Fatalf("عدد بنود بدء التشغيل %v، والمتوقع 3", got)
	}
	if got := out["startup_on"]; got != 2 {
		t.Fatalf("بنود بدء التشغيل الشغالة %v، والمتوقع 2", got)
	}
	if _, has := out["missing"]; has {
		t.Fatalf("فيه قياس ناقص والأرقام كلها مقروءة: %v", out["missing"])
	}
	if s, _ := out["line"].(string); !strings.Contains(s, "ميجابايت") || !strings.Contains(s, "C:") {
		t.Fatalf("السطر العربي ناقص: %q", s)
	}
}

// قياس مش مقروء بيتقال صريح، ومفيش صفر بيتطبع مكانه.
func TestFactsUnreadableStaysUnreadableNotZero(t *testing.T) {
	mem := Probe{OK: false, Err: "غير مدعوم على هذه النسخة من ويندوز"}
	disks := Probe{OK: true, Data: []map[string]any{{"DeviceID": "C:", "Size": int64(72 << 30), "FreeSpace": int64(15 << 30)}}}
	stubFactsProbes(t, mem, disks, []startupRow{{Name: "a", State: "on", Hive: "HKCU"}}, nil)

	out, err := factsPayload(time.Now())
	if err != nil {
		t.Fatalf("قياس واحد فشل مش المفروض يفشّل الأمر كله: %v", err)
	}
	for _, k := range []string{"ram_total_bytes", "ram_free_bytes", "ram_total_mb", "ram_free_mb"} {
		if _, has := out[k]; has {
			t.Fatalf("مفتاح %s اتحسب والقياس مش مقروء", k)
		}
	}
	missing, ok := out["missing"].([]map[string]any)
	if !ok || len(missing) != 1 {
		t.Fatalf("الناقص %v، والمتوقع الرام بس", out["missing"])
	}
	if str(missing[0], "what") != "الرام" || !strings.Contains(str(missing[0], "why"), "غير مدعوم") {
		t.Fatalf("سبب النقص مش واضح: %v", missing[0])
	}
}

// الرام جات بحجم من غير «Free»: الحجم بيتعرض، والفاضي بيتقال «مش مقروء»،
// ومفيش صفر بيتطبع مكانه (ده العيب اللي البوابة المستقلة مسكته في 1.4.6).
func TestFactsMissingFreeIsNotZero(t *testing.T) {
	mem := Probe{OK: true, Data: []map[string]any{{"Total": int64(8 << 30)}}}
	disks := Probe{OK: true, Data: []map[string]any{
		{"DeviceID": "C:", "Size": int64(72 << 30), "FreeSpace": nil},
		{"DeviceID": "D:", "Size": int64(180 << 30), "FreeSpace": int64(0)},
	}}
	stubFactsProbes(t, mem, disks, []startupRow{{Name: "a", State: "on", Hive: "HKCU"}}, nil)

	out, err := factsPayload(time.Now())
	if err != nil {
		t.Fatalf("الأمر فشل: %v", err)
	}
	if _, has := out["ram_free_bytes"]; has {
		t.Fatalf("الفاضي اتحسب %v والقياس مش مقروء", out["ram_free_bytes"])
	}
	if _, has := out["ram_free_mb"]; has {
		t.Fatalf("الفاضي بالميجابايت اتحسب %v والقياس مش مقروء", out["ram_free_mb"])
	}
	if got := out["ram_total_bytes"]; got != int64(8<<30) {
		t.Fatalf("الحجم الكلي %v، والمتوقع %d", got, int64(8<<30))
	}
	list := out["disks"].([]map[string]any)
	if len(list) != 2 {
		t.Fatalf("الأقراص %v", list)
	}
	// C: فاضيها مش مقروء (null) — مفيش free_bytes ولا free_gb
	if _, has := list[0]["free_bytes"]; has {
		t.Fatalf("فاضي C اتحسب %v وهو مش مقروء", list[0]["free_bytes"])
	}
	if _, has := list[0]["free_gb"]; has {
		t.Fatalf("فاضي C اتحسب %q وهو مش مقروء", list[0]["free_gb"])
	}
	if known, _ := list[0]["free_known"].(bool); known {
		t.Fatal("C مكتوب عليها إن فاضيها مقروء")
	}
	// D: صفر حقيقي جاي من ويندوز — بيتعرض صفر، لأنه مقروء فعلًا.
	if got := list[1]["free_bytes"]; got != int64(0) {
		t.Fatalf("صفر D الحقيقي اتحوّل لـ%v", got)
	}
	if known, _ := list[1]["free_known"].(bool); !known {
		t.Fatal("D مقروء وصفرها حقيقي، والمفروض free_known=true")
	}
	if line := str(out, "line"); strings.Contains(line, "الفاضي 0") {
		t.Fatalf("السطر بيقول فاضي صفر وهو مش مقروء: %q", line)
	}
	missing := out["missing"].([]map[string]any)
	if len(missing) != 2 {
		t.Fatalf("الناقص %v، والمتوقع اتنين (رام + قرص C)", missing)
	}
	for _, m := range missing {
		if w := str(m, "what"); !strings.Contains(w, "فاضي") {
			t.Fatalf("سبب النقص مش واضح: %v", m)
		}
	}
}

// ولا رقم اتقرأ: الأمر بيرجع فشل بسببه، مش صفرات.
func TestFactsAllUnreadableIsAnError(t *testing.T) {
	stubFactsProbes(t,
		Probe{OK: false, Err: "فشل الرام"},
		Probe{OK: false, Err: "فشل الأقراص"},
		nil, errors.New("فشل بدء التشغيل"))

	out, err := factsPayload(time.Now())
	if err == nil {
		t.Fatalf("المفروض فشل، ورجع: %v", out)
	}
	for _, want := range []string{"الرام", "الأقراص", "بدء التشغيل"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("سبب الفشل مش ذاكر %q: %v", want, err)
		}
	}
}

// الأمر قراءة بس: مسموح على القناة، ومحتاجش موافقة على الشاشة، وله اسم عربي.
func TestFactsIsReadOnlyChannelCommand(t *testing.T) {
	if _, ok := allowedCmds["facts"]; !ok {
		t.Fatal("أمر facts مش في قائمة الأوامر")
	}
	if !readOnly["facts"] {
		t.Fatal("أمر facts مش مصنّف قراءة — كده محتاج موافقة على الشاشة وهو مابيغيّرش حاجة")
	}
	if cmdNeedsApproval("facts") {
		t.Fatal("أمر facts بيطلب موافقة وهو قراءة")
	}
	if title := cmdTitle("facts"); title == "" || title == "أمر" {
		t.Fatalf("أمر facts من غير اسم عربي: %q", title)
	}
}
