package main

// 1.4.28: تحديث ويندوز التجميعي من كتالوج مايكروسوفت.
// الفيكستشر هنا مأخوذ من صفحة الكتالوج الحقيقية (KB5143583، ديسمبر 2026):
// نفس شكل الصفوف ونفس أسماء الأعمدة، عشان البارسر يتجرّب على الشكل اللي
// مايكروسوفت بترجّعه فعلًا مش على شكل مخترع.

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const catFixture = `<table>
<tr><td>2026-12 Cumulative Update for Windows 10 Version 21H2 for ARM64-based Systems (KB5143583)</td><td>Windows 10 LTSB</td><td>12/10/2026</td><td>n/a</td><td>855.0 MB</td><td>896549049</td><td><a onclick="goToDetails(&quot;c5c3b045-e5ff-4036-8785-a7c9ca87259f&quot;)"><img src="x.gif"/></a></td></tr>
<tr><td>2026-12 Cumulative Update for Windows 10 Version 21H2 for x64-based Systems (KB5143583)</td><td>Windows 10 LTSB</td><td>12/10/2026</td><td>n/a</td><td>985.8 MB</td><td>1033700528</td><td><a onclick="goToDetails(&quot;e7a1d0b2-6b31-42a2-b510-ed82ef5c141b&quot;)"><img src="x.gif"/></a></td></tr>
<tr><td>2026-12 Cumulative Update for Windows 10 Version 22H2 for ARM64-based Systems (KB5143583)</td><td>Windows 10, version 1903 and later</td><td>12/10/2026</td><td>n/a</td><td>855.0 MB</td><td>896549049</td><td><a onclick="goToDetails(&quot;cc141a21-6e9a-4d57-b96c-11c91c36d74f&quot;)"><img src="x.gif"/></a></td></tr>
<tr><td>2026-12 Cumulative Update for Windows 10 Version 22H2 for x86-based Systems (KB5143583)</td><td>Windows 10, version 1903 and later</td><td>12/10/2026</td><td>n/a</td><td>560.5 MB</td><td>587763983</td><td><a onclick="goToDetails(&quot;88356865-c0cf-441c-9a55-3d103c55d1d8&quot;)"><img src="x.gif"/></a></td></tr>
<tr><td>2026-12 Cumulative Update for Windows 10 Version 22H2 for x64-based Systems (KB5143583)</td><td>Windows 10, version 1903 and later</td><td>12/10/2026</td><td>n/a</td><td>985.8 MB</td><td>1033700528</td><td><a onclick="goToDetails(&quot;de28e479-3857-4d92-9d23-b18b19bc5636&quot;)"><img src="x.gif"/></a></td></tr>
</table>`

const dlFixture = `<html><script>
downloadInformation[0].files[0].url = 'https://catalog.s.download.windowsupdate.com/c/msdownload/update/software/secu/2026/12/windows10.0-kb5143583-x64_aa262933f1ea5287f2819bf875dfdf54c2647301.msu';
downloadInformation[0].files[0].size = 1033700528;
</script></html>`

const wantMsu = "https://catalog.s.download.windowsupdate.com/c/msdownload/update/software/secu/2026/12/windows10.0-kb5143583-x64_aa262933f1ea5287f2819bf875dfdf54c2647301.msu"

func TestParseCatalogRowsRealShape(t *testing.T) {
	rows := parseCatalogRows(catFixture)
	if len(rows) != 5 {
		t.Fatalf("عدد الصفوف %d، المتوقع 5", len(rows))
	}
	for _, r := range rows {
		if len(r.UpdateID) != 36 {
			t.Fatalf("معرّف تحديث غلط: %q", r.UpdateID)
		}
		if r.Size <= 0 {
			t.Fatalf("حجم مش مقروء للصف %q: %d", r.UpdateID, r.Size)
		}
		if !strings.Contains(r.Title, "Cumulative Update") {
			t.Fatalf("عنوان مش مقروء: %q", r.Title)
		}
	}
}

func TestPickCatalogRowChooses22H2x64(t *testing.T) {
	// 1.4.53: الاختيار بيقارن بناء الجهاز — الاختبار بيزوّده.
	oldB := windowsBuildFn
	defer func() { windowsBuildFn = oldB }()
	windowsBuildFn = func() (winBuildInfo, bool) { return winBuildInfo{Family: 19045, UBR: 2965}, true }

	row, ok := pickCatalogRow(parseCatalogRows(catFixture), "5143583")
	if !ok {
		t.Fatal("مالقاش صف 22H2 x64")
	}
	if row.UpdateID != "de28e479-3857-4d92-9d23-b18b19bc5636" {
		t.Fatalf("اختار صف غلط: %s (%s)", row.UpdateID, row.Title)
	}
	if row.Size != 1033700528 {
		t.Fatalf("حجم غلط: %d", row.Size)
	}
	// رقم KB تاني = مفيش صف.
	if _, ok := pickCatalogRow(parseCatalogRows(catFixture), "9999999"); ok {
		t.Fatal("اختار صف لرقم KB مش موجود")
	}
}

func TestParseDownloadURL(t *testing.T) {
	if got := parseDownloadURL(dlFixture); got != wantMsu {
		t.Fatalf("الرابط مش زي المتوقع: %q", got)
	}
	if got := parseDownloadURL("<html>مفيش حاجة</html>"); got != "" {
		t.Fatalf("رد فاضي رجّع رابط: %q", got)
	}
}

func TestCheckMsuURL(t *testing.T) {
	if err := checkMsuURL(wantMsu, "5143583"); err != nil {
		t.Fatalf("الرابط الرسمي اترفض: %v", err)
	}
	bad := map[string]string{
		"http":        "http://catalog.s.download.windowsupdate.com/x/windows10.0-kb5143583-x64_a.msu",
		"نطاق تاني":   "https://evil.example.com/windows10.0-kb5143583-x64_a.msu",
		"رقم KB غلط":  "https://catalog.s.download.windowsupdate.com/x/windows10.0-kb5000000-x64_a.msu",
		"معمارية غلط": "https://catalog.s.download.windowsupdate.com/x/windows10.0-kb5143583-arm64_a.msu",
		"امتداد غلط":  "https://catalog.s.download.windowsupdate.com/x/windows10.0-kb5143583-x64_a.cab",
		"فاضي":        "",
	}
	for name, u := range bad {
		if err := checkMsuURL(u, "5143583"); err == nil {
			t.Fatalf("%s: رابط مرفوض عدّى", name)
		}
	}
}

func TestMsuLooksReal(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "a.msu")
	if err := os.WriteFile(good, append([]byte("MSCF"), make([]byte, 60)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := msuLooksReal(good); err != nil {
		t.Fatalf("ملف CAB صالح اترفض: %v", err)
	}
	bad := filepath.Join(dir, "b.msu")
	if err := os.WriteFile(bad, []byte("<!DOCTYPE html><html>error</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := msuLooksReal(bad); err == nil {
		t.Fatal("ملف مش CAB عدّى")
	}
	if err := msuLooksReal(filepath.Join(dir, "nope.msu")); err == nil {
		t.Fatal("ملف مش موجود عدّى")
	}
}

func TestLcuKBArg(t *testing.T) {
	cases := map[string]string{
		"":             lcuDefaultKB,
		"kb=5143583":   "5143583",
		"KB=5143583":   "5143583",
		"5143583":      "5143583",
		"kb=abc":       "",
		"kb=12":        "",
		"kb=123456789": "",
		"win=10":       "",
		"kb=5143583 x": "",
	}
	for in, want := range cases {
		if got := lcuKBArg(in); got != want {
			t.Errorf("lcuKBArg(%q) = %q، المتوقع %q", in, got, want)
		}
	}
}

// حالة التحديث: أطوار مفهومة، ومن غير أي مسار.
func TestLcuProgressPayload(t *testing.T) {
	old := lcuSnapshot()
	defer func() {
		lcuMu.Lock()
		*lcuCur = old
		lcuMu.Unlock()
	}()
	lcuSet(func(s *lcuState) {
		*s = lcuState{Phase: "download", KB: "5143583", Pct: 42, Got: 400, Total: 1000, Why: `فشل في C:\Users\x\file`}
	})
	out := lcuProgressPayload()
	if out["phase"] != "download" || out["pct"] != 42 {
		t.Fatalf("الحالة مش زي ما هي: %v", out)
	}
	if r, _ := out["running"].(bool); !r {
		t.Fatal("التنزيل مش محسوب شغال")
	}
	for k, v := range out {
		if s, ok := v.(string); ok && strings.Contains(s, `C:\`) {
			t.Fatalf("الحقل %q فيه مسار: %q", k, s)
		}
	}
	lcuSet(func(s *lcuState) { s.Phase = "done"; s.Installed = true; s.Reboot = true })
	if out := lcuProgressPayload(); out["running"] == true {
		t.Fatal("بعد الخلاص لسه محسوب شغال")
	}
}

// الأوامر الجديدة مصنّفة: التحديث بموافقة، والحالة قراءة.
func TestLcuChannelCommandsClassified(t *testing.T) {
	if !approvalCmds["lcu-start"] || !cmdNeedsApproval("lcu-start") {
		t.Fatal("lcu-start لازم يقف على موافقة")
	}
	if !readOnly["lcu-progress"] || cmdNeedsApproval("lcu-progress") {
		t.Fatal("lcu-progress لازم يكون قراءة فقط")
	}
	for _, c := range []string{"lcu-start", "lcu-progress"} {
		if _, ok := allowedCmds[c]; !ok {
			t.Fatalf("الأمر %q مش مسموح", c)
		}
		if cmdTitle(c) == "أمر" {
			t.Fatalf("الأمر %q مالوش اسم عربي", c)
		}
	}
}

// كارت الموافقة لازم يقول: توقيع مايكروسوفت، مفيش ريستارت تلقائي، وطلب UAC.
func TestLcuPendingContent(t *testing.T) {
	c := &command{Cmd: "lcu-start", Arg: "kb=5143583"}
	content := pendingContent(c)
	for _, want := range []string{"5143583", "توقيعه", "مابيعملش ريستارت", "ارفع الصلاحية"} {
		if !strings.Contains(content, want) {
			t.Fatalf("الكارت ناقص %q: %s", want, content)
		}
	}
	if p := pendingPreview(c); !strings.Contains(p, "تحديث تجميعي") {
		t.Fatalf("المعاينة مش واضحة: %q", p)
	}
}

// رقم KB غلط = رفض فوري بسببه، ومن غير أي شبكة.
func TestLcuStartRejectsBadKB(t *testing.T) {
	c := &command{Cmd: "lcu-start", Arg: "kb=abc"}
	out, err := lcuStartCmd(c, timeNowForTest())
	if err != nil {
		t.Fatalf("خطأ غير متوقع: %v", err)
	}
	if ok, _ := out["ok"].(bool); ok {
		t.Fatal("رقم KB غلط اتقبل")
	}
	if why, _ := out["why"].(string); !strings.Contains(why, "KB") {
		t.Fatalf("السبب مش واضح: %q", why)
	}
}

func timeNowForTest() time.Time { return time.Now() }

// خطة بديلة: لو صفحة الكتالوج اللي وصلت للجهاز مفيهاش صف مفهوم، بنستخدم
// المعرّف المؤكد للـKB — وكل الفحوصات بعدها شغالة زي ما هي.
func TestLcuResolveFallsBackToPinnedID(t *testing.T) {
	var dialogBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/Search.aspx"):
			io.WriteString(w, "<html><body><table></table>مفيش نتايج</body></html>")
		case r.URL.Path == "/DownloadDialog.aspx":
			b, _ := io.ReadAll(r.Body)
			dialogBody = string(b)
			io.WriteString(w, `<script>downloadInformation[0].files[0].url = 'https://catalog.s.download.windowsupdate.com/c/msdownload/update/software/secu/2026/12/windows10.0-kb5143583-x64_abc.msu';</script>`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	oldBase, oldClient := lcuCatalogBase, lcuHTTPClient
	lcuCatalogBase = srv.URL
	lcuHTTPClient = func() *http.Client { return srv.Client() }
	defer func() { lcuCatalogBase, lcuHTTPClient = oldBase, oldClient }()

	u, size, err := lcuResolve("5143583")
	if err != nil {
		t.Fatalf("الخطة البديلة فشلت: %v", err)
	}
	if !strings.Contains(u, "kb5143583-x64") {
		t.Fatalf("رابط غلط: %q", u)
	}
	// الحجم المتوقع لازم يفضل معروف في الخطة البديلة كمان (مقارنة الحجم شغالة).
	if size != 1033700528 {
		t.Fatalf("الحجم المتوقع في الخطة البديلة غلط: %d", size)
	}
	if !strings.Contains(dialogBody, "de28e479-3857-4d92-9d23-b18b19bc5636") {
		t.Fatalf("مستخدمش المعرّف المؤكد: %q", dialogBody)
	}
}

// رقم KB مش معروف وصفحة مفيهاش صفوف = رفض بأرقام مقاسة.
func TestLcuResolveUnknownKBReportsNumbers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "<html><body><table></table></body></html>")
	}))
	defer srv.Close()
	oldBase, oldClient := lcuCatalogBase, lcuHTTPClient
	lcuCatalogBase = srv.URL
	lcuHTTPClient = func() *http.Client { return srv.Client() }
	defer func() { lcuCatalogBase, lcuHTTPClient = oldBase, oldClient }()

	if _, _, err := lcuResolve("9999999"); err == nil {
		t.Fatal("رقم مش معروف عدّى")
	} else if !strings.Contains(err.Error(), "0 صف") {
		t.Fatalf("الرسالة مش فيها قياس: %v", err)
	}
}
