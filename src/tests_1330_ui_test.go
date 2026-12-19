package main

// 1.3.25: التأكيد جوه الصفحة (مفيش دايالوج متصفح)، «بدأت العملية» فورًا، زرار
// الرفع ظاهر من الأول، مؤشر تقدّم بعدد الملفات، وسبب مكتوب في صف كل مستخدم،
// وملف البند المعلّق موقّع.

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestNoBrowserConfirmInCleanFlow(t *testing.T) {
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(js)
	if strings.Contains(src, "!confirm('سيُحذف") {
		t.Fatal("لسه فيه دايالوج متصفح في مسار الحذف — الدوسة ممكن تطلع ساكتة")
	}
	for _, want := range []string{"نعم، امسح نهائيًا", "تأكيد الحذف النهائي", "اتلغى الحذف"} {
		if !strings.Contains(src, want) {
			t.Fatalf("التأكيد جوه الصفحة ناقص «%s»", want)
		}
	}
}

func TestStartedImmediatelyAndProgress(t *testing.T) {
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(js)
	if !strings.Contains(src, "بدأت العملية: ") {
		t.Fatal("مفيش «بدأت العملية» — الدوسة ممكن تطلع ساكتة")
	}
	if !strings.Contains(src, "/api/clean/progress") {
		t.Fatal("الواجهة مش بتقرا مؤشر التقدّم")
	}
	go_src, err := os.ReadFile("clean.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(go_src), `"/api/clean/progress"`) {
		t.Fatal("السيرفر مش فيه نقطة تقدّم")
	}
}

func TestElevateButtonAlwaysVisibleInClean(t *testing.T) {
	html, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `id="belevcl"`) {
		t.Fatal("زرار «شغّلني كمسؤول» مش موجود في قسم التنظيف من الأول")
	}
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	// 1.3.28: الزرار بقى بيفتح جلسة مساعدة مؤقتة بدل ما يرفع البرنامج نفسه.
	// (كان بيمسك post('/api/elevate')، والبرنامج كان بيرتفع كله ويفضل مرفوع.)
	if !strings.Contains(string(js), "wireCleanElevate") || !strings.Contains(string(js), "post('/api/helper/start'") {
		t.Fatal("زرار الرفع مش موصّل بجلسة الصلاحية")
	}
	// 1.3.28: /api/elevate بقى احتياطي بس، ومخفي في الصفحة، وبيظهر لو الجلسة
	// الجديدة مانجحتش. ممنوع يبقى المسار الأساسي.
	iStart := strings.Index(string(js), "post('/api/helper/start'")
	iOld := strings.Index(string(js), "post('/api/elevate')")
	if iOld >= 0 && (iStart < 0 || iOld < iStart) {
		t.Fatal("الطريقة القديمة للرفع لسه المسار الأساسي")
	}
	// 1.4.32: الزرار القديم اتشال خلاص — البرنامج بيفتح مسؤول من أول لحظة.
	if strings.Contains(string(html), `id="belevold"`) || strings.Contains(string(js), "post('/api/elevate')") {
		t.Fatal("لسه فيه مسار بيرفع نسخة تانية من الواجهة")
	}
	// وفي حالة «مرفوض رغم أخذ الملكية» ما يظهرش تاني.
	if !strings.Contains(string(js), "er.hidden = afterTakeown") {
		t.Fatal("زرار الرفع ممكن يظهر تاني بعد «مرفوض رغم أخذ الملكية»")
	}
}

func TestUnsignedNoticeVisible(t *testing.T) {
	html, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `id="unsignnote"`) || !strings.Contains(string(html), "مش موقّع") {
		t.Fatal("مفيش سطر بيقول إن البرنامج مش موقّع")
	}
}

func TestProgressCounts(t *testing.T) {
	progStart("recycle")
	progSetTotal(760)
	progSetFolder("S-1-5-21-1-1001")
	progAdd(3)
	snap := progSnapshot()
	if snap["running"] != true || snap["total"] != 760 || snap["done"] != 3 || snap["folder"] != "S-1-5-21-1-1001" {
		t.Fatalf("لقطة التقدّم غلط: %+v", snap)
	}
	progStop()
	if progSnapshot()["running"] != false {
		t.Fatal("التقدّم لسه شغال بعد الوقوف")
	}
}

func TestSIDRowCarriesReason(t *testing.T) {
	s := recycleSIDCount{SID: "S-1", Failed: 2, Reason: "مرفوض: مفيش صلاحية على الملف (كود ويندوز 0x5 — ...)", Takeown: "تم", Acls: "تم"}
	got := sidReason(s)
	if !strings.Contains(got, "takeown: تم") || !strings.Contains(got, "أول سبب") {
		t.Fatalf("سبب صف المستخدم ناقص: %q", got)
	}
}

func TestPendingMustBeSigned(t *testing.T) {
	old := dataDirPath()
	setDataDir(t.TempDir())
	defer setDataDir(old)

	// ملف مش موقّع: يترفض.
	at := time.Now().Format(time.RFC3339)
	if err := os.WriteFile(cleanPendingPath(), []byte(`{"item":"recycle","at":"`+at+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := takeCleanPending(15 * time.Minute); ok {
		t.Fatal("بند مش موقّع اتنفّذ — ده اللي بيسمح لأي عملية تحط أمر")
	}

	// توقيع مغشوش: يترفض.
	if err := os.WriteFile(cleanPendingPath(), []byte(`{"item":"recycle","at":"`+at+`","sig":"AAAA"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := takeCleanPending(15 * time.Minute); ok {
		t.Fatal("بند بتوقيع غلط اتنفّذ")
	}

	// موقّع صح: يتنفّذ مرة واحدة.
	saveCleanPending("recycle")
	if id, ok := takeCleanPending(15 * time.Minute); !ok || id != "recycle" {
		t.Fatalf("البند الموقّع ما اتنفّذش: %q %v", id, ok)
	}
}
