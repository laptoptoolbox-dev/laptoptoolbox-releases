package main

// 1.4.11: كل نداء لفحص المسار لازم يكون في النص الصح.
// جوه المساعد (updater.exe) المقارنة بـ os.Executable غلط دايمًا، فبترفض
// أي تحديث. الاختبار ده بيقفل الباب على أي نداء جديد في المكان الغلط.

import (
	"os"
	"strings"
	"testing"
)

func TestPathChecksAreInTheRightPlace(t *testing.T) {
	b, err := os.ReadFile("update.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)

	// التعريف + نداء واحد بس في اللوحة (قبل التنزيل).
	if n := strings.Count(s, "checkCurExe("); n != 2 {
		t.Fatalf("checkCurExe لازم تبقى تعريف + نداء واحد في اللوحة، لكن فيه %d", n)
	}
	// كل الأماكن التانية (stageVerdict, spawnIfOK, runUpdateStage) بالفحص الصح.
	if n := strings.Count(s, "checkPlanExe("); n < 4 {
		t.Fatalf("checkPlanExe لازم تتنده في المساعد كله، لكن فيه %d بس", n)
	}
	// stageVerdict و runUpdateStage لازم يستخدموا checkPlanExe.
	for _, fn := range []string{"stageVerdict", "runUpdateStage"} {
		i := strings.Index(s, "func "+fn+"(")
		if i < 0 {
			t.Fatalf("الدالة %s مش موجودة", fn)
		}
		body := s[i:]
		if j := strings.Index(body, "\n}\n"); j > 0 {
			body = body[:j]
		}
		if strings.Contains(body, "checkCurExe(") {
			t.Fatalf("%s جوه المساعد وبتنادي checkCurExe — ده بيرفض كل تحديث", fn)
		}
	}
}
