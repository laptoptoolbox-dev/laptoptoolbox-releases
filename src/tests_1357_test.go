package main

// 1.3.57: كل حاجة من إخفاقات ليلة 1.3.56 — عشان المستخدم ما يفضلش يخمّن
// البرنامج بيعمل إيه.

import (
	"os"
	"strings"
	"testing"
)

func readFileT(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return string(b)
}

// ١) مسار غير متوقع = شريط فوق، مش سطر مدفون.
func TestUnexpectedPathIsABanner(t *testing.T) {
	up := readFileT(t, "update.go")
	if !strings.Contains(up, "func pathWarning() string") {
		t.Fatal("مفيش فحص لمسار البرنامج")
	}
	if !strings.Contains(up, `"pathWarn": pw`) {
		t.Fatal("المسار الغلط مش خارج في رد التحديث اللي اللوحة بتقراه")
	}
	html := readFileT(t, "ui/index.html")
	if !strings.Contains(html, `id="pathbanner"`) {
		t.Fatal("مفيش شريط فوق اللوحة للمسار الغلط")
	}
	js := readFileT(t, "ui/app.js")
	if !strings.Contains(js, "showPathWarn") {
		t.Fatal("اللوحة مش بتعرض شريط المسار")
	}
	// الرسالة لازم تقول الإجراء، مش المشكلة بس.
	if !strings.Contains(up, "C:\\\\LaptopToolbox") {
		t.Fatal("رسالة المسار مش بتقول الإجراء (مجلد ثابت)")
	}
}

// ٢) أمر مستني موافقة واللوحة مقفولة = اللوحة بتتفتح.
func TestPendingCommandOpensThePanel(t *testing.T) {
	c := readFileT(t, "channel.go")
	if !strings.Contains(c, "func notifyPendingCommand()") {
		t.Fatal("مفيش أي إشارة لما أمر يستنى واللوحة مقفولة")
	}
	i := strings.Index(c, "func queueApproval(")
	j := strings.Index(c[i:], "go notifyPendingCommand()")
	if i < 0 || j < 0 {
		t.Fatal("الاستدعاء مش من مسار الانتظار")
	}
	if !strings.Contains(c, "time.Since(time.Unix(0, lp)) < 20*time.Second") {
		t.Fatal("مفيش فحص إن اللوحة مفتوحة، فهيفتحها وهي مفتوحة")
	}
	if !strings.Contains(c, "< 5*time.Minute") {
		t.Fatal("مفيش حد أقصى للتكرار")
	}
}

// ٣) كل قياس ناجح بيتسجل، والعدّاد بيطلع في الرد.
func TestProbeSuccessIsLoggedAndCounted(t *testing.T) {
	m := readFileT(t, "main.go")
	if !strings.Contains(m, `logEv("probe-ok"`) {
		t.Fatal("القياس الناجح مش بيتسجل، فمفيش طريقة تعرف أي مسار اشتغل")
	}
	for _, k := range []string{`"provider"`, `"ms"`, `"probe"`} {
		if !strings.Contains(m, k) {
			t.Fatalf("سطر النجاح ناقص %s", k)
		}
	}
	c := readFileT(t, "channel.go")
	if !strings.Contains(c, "الأنواع: ") {
		t.Fatal("عدّاد الأحداث مش بيطلع في رد log")
	}
}

// ٤) clean-last بيغطي دفعات القناة، مش البند الواحد بس.
func TestCleanLastCoversChannelBatches(t *testing.T) {
	c := readFileT(t, "clean.go")
	if !strings.Contains(c, "Batch []cleanLastItem") {
		t.Fatal("السجل مفيهوش دفعة")
	}
	ops := readFileT(t, "channel_ops.go")
	if !strings.Contains(ops, "saveCleanLast(cleanLast{") {
		t.Fatal("دفعة القناة مش بتتسجل، فـ«آخر تنفيذ» هيفضل قديم")
	}
	ch := readFileT(t, "channel.go")
	if !strings.Contains(ch, `"batch": r.Batch`) {
		t.Fatal("الدفعة مش خارجة في رد clean-last")
	}
}

// ٥) detail و scan-detail بيقروا الجزئي بدل ما ينكروا وجود فحص.
func TestDetailReadsPartialScan(t *testing.T) {
	c := readFileT(t, "channel.go")
	if !strings.Contains(c, "func rawForRead() *Raw") {
		t.Fatal("مفيش قراءة للفحص الجزئي")
	}
	block := func(marker string) string {
		i := strings.Index(c, marker)
		if i < 0 {
			t.Fatalf("مفيش %s", marker)
		}
		rest := c[i+len(marker):]
		if j := strings.Index(rest, "\n\tcase \""); j > 0 {
			return rest[:j]
		}
		return rest
	}
	if !strings.Contains(block(`case "detail":`), "rawForRead()") {
		t.Fatal("detail لسه بيرد «مفيش فحص» والفحص شغال")
	}
	if !strings.Contains(block(`case "scan-detail":`), "rawForRead()") {
		t.Fatal("scan-detail لسه بيرد «مفيش فحص» والفحص شغال")
	}
}

// ٦) أكبر المجلدات: أمر قراءة على القناة، أسماء وأحجام بس.
func TestSpaceTopCommand(t *testing.T) {
	c := readFileT(t, "channel.go")
	if !strings.Contains(c, `"space-top":`) {
		t.Fatal("مفيش أمر لأكبر المجلدات")
	}
	if !strings.Contains(c, `"space-top": true`) {
		t.Fatal("space-top مش مصنّف قراءة فقط")
	}
	ops := readFileT(t, "channel_ops.go")
	if !strings.Contains(ops, "func topFoldersPayload()") {
		t.Fatal("مفيش تنفيذ لأكبر المجلدات")
	}
	// ممنوع أي مسار كامل يطلع بره الجهاز: أسماء مجلدات المستوى الأول بس.
	if strings.Contains(ops, `"path"`) {
		t.Fatal("الرد فيه مسار، والمفروض أسماء بس")
	}
}
