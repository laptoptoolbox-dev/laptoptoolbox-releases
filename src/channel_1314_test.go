package main

// اختبارات 1.3.14:
// ١) قوائم السرعة والتنظيف ونتايج التنفيذ لازم توصل بنودها في المغلف المشفّر،
//    مقسّمة صفحات تحت سقف النقل، وكل بند فيه معرّفه وحالته وإذا كان قابل للتعديل.
// ٢) الفحص مابيرفضش طلب تاني بـ«هناك فحص جارٍ بالفعل»: بيرجّع اللي خلص منه،
//    وبيرد بأول نتيجة جزئية بسرعة بدل ما يعلّق.

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// allPosts: كل رسالة نشرت على موضوع النتايج في الدورة الأخيرة.
func allPosts(t *testing.T, rt *capRT) []string {
	t.Helper()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	out := make([]string, len(rt.posts))
	copy(out, rt.posts)
	return out
}

func openAll(t *testing.T, priv *ecdh.PrivateKey, cmdID string, bodies []string) []map[string]any {
	t.Helper()
	out := []map[string]any{}
	for _, b := range bodies {
		out = append(out, openResult(t, priv, cmdID, deviceID(), b))
	}
	return out
}

func longStartupRows(n int) []startupRow {
	rows := make([]startupRow, 0, n)
	for i := 0; i < n; i++ {
		rows = append(rows, startupRow{
			Hive:  "HKCU",
			Name:  fmt.Sprintf("Startup Program Number %02d With A Long Name", i+1),
			State: "on",
		})
	}
	return rows
}

// ——— ١) تقسيم الصفحات: تغطية كاملة تحت السقف ———

func TestResultPagesCoverEveryItemUnderBudget(t *testing.T) {
	items := []map[string]any{}
	for i := 0; i < 40; i++ {
		items = append(items, map[string]any{
			"id":      fmt.Sprintf("id-%02d", i),
			"name":    "برنامج بدء تشغيل باسم طويل شوية عشان نملأ الرسالة",
			"state":   "on",
			"applies": true,
		})
	}
	c := &command{ID: "abc123", Cmd: "speed-list"}
	pages := resultPages(c, map[string]any{"items": items, "n": len(items)}, true, "", "hash")

	if len(pages) < 2 {
		t.Fatalf("المتوقع أكتر من صفحة مع ٤٠ بند، طلعت %d", len(pages))
	}
	seen := map[string]bool{}
	for i, p := range pages {
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatalf("مش قادر أشفّر الصفحة: %v", err)
		}
		if len(b) > resultTextBudget {
			t.Fatalf("الصفحة %d تعدّت السقف: %d بايت > %d", i+1, len(b), resultTextBudget)
		}
		if p["page"] != i+1 || p["pages"] != len(pages) {
			t.Fatalf("ترقيم الصفحات غلط: page=%v pages=%v", p["page"], p["pages"])
		}
		pg, _ := p["items"].([]map[string]any)
		for _, it := range pg {
			id := it["id"].(string)
			if seen[id] {
				t.Fatalf("البند %s اتكرر في أكتر من صفحة", id)
			}
			seen[id] = true
		}
	}
	if len(seen) != len(items) {
		t.Fatalf("بنود ناقصة: وصل %d من %d", len(seen), len(items))
	}
	last, _ := pages[len(pages)-1]["items"].([]map[string]any)
	if pages[len(pages)-1]["left"] != 0 {
		t.Fatalf("آخر صفحة لازم left=0، طلعت %v", pages[len(pages)-1]["left"])
	}
	if len(last) == 0 {
		t.Fatalf("آخر صفحة فاضية")
	}
}

func TestResultPagesSingleWhenNoItems(t *testing.T) {
	pages := resultPages(&command{ID: "x", Cmd: "ping"}, map[string]any{"version": "1.3.14"}, true, "", "h")
	if len(pages) != 1 {
		t.Fatalf("المفروض صفحة واحدة من غير بنود، طلعت %d", len(pages))
	}
	if _, ok := pages[0]["items"]; ok {
		t.Fatalf("مفيش بنود المفروض مفيش خانة items")
	}
}

// ——— ٢) السقف الحقيقي على النقل: الجسم بعد التشفير ———

func TestSealedPageFitsTransportLimit(t *testing.T) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("مفتاح: %v", err)
	}
	pub := base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes())
	// صفحة مليانة لآخر السقف: أطول بند واقعي متكرر.
	items := []map[string]any{}
	for i := 0; i < 40; i++ {
		items = append(items, map[string]any{
			"id":      fmt.Sprintf("clean-%02d", i),
			"name":    "ملفات مؤقتة في مجلد البرامج المشترك بالعربي",
			"note":    "بند ملاحظته طويلة شوية عن المحتوى اللي هيتشال",
			"bytes":   1234567890,
			"applies": true,
			"state":   "on",
		})
	}
	pages := resultPages(&command{ID: "deadbeef", Cmd: "clean-list"}, map[string]any{"items": items}, true, "", "h")
	for i, p := range pages {
		b, _ := json.Marshal(p)
		sealed, err := sealResult(pub, b, "deadbeef", deviceID())
		if err != nil {
			t.Fatalf("تشفير الصفحة: %v", err)
		}
		if len(sealed) > 4096 {
			t.Fatalf("الصفحة %d بعد التشفير تعدّت سقف النقل: %d بايت", i+1, len(sealed))
		}
	}
}

// ——— ٣) المسار الحقيقي: speed-list على القناة بيوصل بنود ———

func TestSpeedListOverChannelCarriesItems(t *testing.T) {
	rt, priv := withResChannel(t)
	st := &startupStub{rows: longStartupRows(40)}
	st.install(t)
	c := runSigned(t, rt, "speed-list", "")
	got := openAll(t, priv, c.ID, allPosts(t, rt))
	if len(got) == 0 {
		t.Fatalf("مفيش رسالة نتيجة اتنشرت")
	}
	ids := map[string]bool{}
	totalPages := 0
	for _, p := range got {
		if p["ok"] != true {
			t.Fatalf("النتيجة مش ناجحة: %v", p)
		}
		totalPages = int(p["pages"].(float64))
		items, _ := p["items"].([]any)
		if len(items) == 0 {
			t.Fatalf("صفحة من غير بنود: %v", p)
		}
		for _, raw := range items {
			it := raw.(map[string]any)
			for _, k := range []string{"id", "name", "state", "applies"} {
				if _, ok := it[k]; !ok {
					t.Fatalf("بند ناقصه %q: %v", k, it)
				}
			}
			ids[it["id"].(string)] = true
		}
	}
	if totalPages != len(got) {
		t.Fatalf("عدد الرسايل %d مش مطابق لعدد الصفحات المعلن %d", len(got), totalPages)
	}
	if len(ids) != 40 {
		t.Fatalf("المفروض ٤٠ معرّف يوصلوا، وصل %d", len(ids))
	}
}

func TestCleanListOverChannelCarriesItems(t *testing.T) {
	rt, priv := withResChannel(t)
	stubDirSize(t)
	c := runSigned(t, rt, "clean-list", "")
	got := openAll(t, priv, c.ID, allPosts(t, rt))
	if len(got) == 0 {
		t.Fatalf("مفيش رسالة نتيجة اتنشرت")
	}
	n := 0
	for _, p := range got {
		items, _ := p["items"].([]any)
		for _, raw := range items {
			it := raw.(map[string]any)
			for _, k := range []string{"id", "name", "bytes", "applies"} {
				if _, ok := it[k]; !ok {
					t.Fatalf("بند تنظيف ناقصه %q: %v", k, it)
				}
			}
			n++
		}
	}
	if n == 0 {
		t.Fatalf("قائمة التنظيف وصلت من غير بنود")
	}
}

func TestSpeedApplyResultCarriesBeforeAfter(t *testing.T) {
	st := &startupStub{rows: longStartupRows(3)}
	st.install(t)
	list, err := speedListPayload(time.Now())
	if err != nil {
		t.Fatalf("قائمة السرعة: %v", err)
	}
	items := list["items"].([]map[string]any)
	arg := items[0]["id"].(string)
	sum, err := speedApply(arg, time.Now())
	if err != nil {
		t.Fatalf("التنفيذ: %v", err)
	}
	pages := resultPages(&command{ID: "apply1", Cmd: "speed-apply"}, sum, true, "", "h")
	found := false
	for _, p := range pages {
		its, _ := p["items"].([]map[string]any)
		for _, it := range its {
			if it["id"] == arg {
				found = true
				if _, ok := it["before"]; !ok {
					t.Fatalf("نتيجة التنفيذ من غير before: %v", it)
				}
				if _, ok := it["after"]; !ok {
					t.Fatalf("نتيجة التنفيذ من غير after: %v", it)
				}
			}
		}
	}
	if !found {
		t.Fatalf("البند المنفّذ مش موجود في نتيجة التنفيذ")
	}
}

// ——— ٤) الفحص: جزئي بسرعة، ومفيش رفض ———

func TestScanBudgetIsNinetySeconds(t *testing.T) {
	if scanBudget != 90*time.Second {
		t.Fatalf("ميزانية الفحص لازم تكون ٩٠ ثانية، هي %v", scanBudget)
	}
}

func TestScanReturnsPartialInsteadOfBusy(t *testing.T) {
	oldFirst := scanFirstPartial
	scanFirstPartial = 300 * time.Millisecond
	oldProbe := probeRun
	release := make(chan struct{})
	probeRun = func(key string, timeout time.Duration) Probe {
		if key == "disks" {
			return Probe{OK: true, Data: []map[string]any{{"DeviceID": "C:", "Size": float64(100), "FreeSpace": float64(50)}}}
		}
		<-release
		return Probe{OK: true}
	}
	t.Cleanup(func() {
		scanFirstPartial = oldFirst
		probeRun = oldProbe
		select {
		case <-release:
		default:
			close(release)
		}
		// نستنى الفحص الخلفي يخلص ويفك البوابة بنفسه.
		// ممنوع نسحب توكن من البوابة هنا: السحب بيسيب مستقبل معلّق بياخد توكن
		// حد تاني بعد كده، فتبقى البوابة مكسورة لباقي الاختبارات.
		deadline := time.Now().Add(25 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case scanGate <- struct{}{}:
				<-scanGate
				return
			default:
				time.Sleep(20 * time.Millisecond)
			}
		}
	})

	rt, priv := withResChannel(t)
	c := runSigned(t, rt, "scan", "")
	res := openResult(t, priv, c.ID, deviceID(), lastPost(t, rt))
	if res["ok"] != true {
		t.Fatalf("الفحص رفض بدل ما يرجّع جزئي: %v", res)
	}
	sum, _ := res["summary"].(string)
	if sum == "" {
		t.Fatalf("مفيش ملخص")
	}
	if !contains(sum, "جزئي") {
		t.Fatalf("الملخص مش بيقول إنه جزئي: %q", sum)
	}

	// طلب فحص تاني والفحص لسه شغال: لازم يرجّع حالة، مش رفض.
	c2 := runSigned(t, rt, "scan", "")
	res2 := openResult(t, priv, c2.ID, deviceID(), lastPost(t, rt))
	if res2["ok"] != true {
		t.Fatalf("طلب فحص أثناء فحص شغال اترفض: %v", res2)
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})())
}
