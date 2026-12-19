package main

// 1.3.58: المحرك المحلي — قراءة فقط، سيرفرات معروفة بس، وتوصية حجم من
// الجهاز نفسه مش من سؤال للمستخدم.

import (
	"os"
	"strings"
	"testing"
)

func TestAIServersAreAFixedList(t *testing.T) {
	if len(aiServers) != 3 {
		t.Fatalf("عدد السيرفرات %d، المفروض 3", len(aiServers))
	}
	want := map[string]string{"lmstudio": "1234", "ollama": "11434", "llamacpp": "8080"}
	for _, s := range aiServers {
		if !strings.HasSuffix(s.Addr, ":"+want[s.Key]) {
			t.Fatalf("%s على منفذ غلط: %s", s.Key, s.Addr)
		}
		if !strings.HasPrefix(s.Addr, "127.0.0.1:") {
			t.Fatalf("%s مش على 127.0.0.1: %s", s.Key, s.Addr)
		}
	}
	// أي مفتاح غريب بيترفض، فمفيش عنوان من برّه يدخل البرنامج.
	if _, _, err := aiBase("http://example.com"); err == nil {
		t.Fatal("عنوان خارجي اتحوّل لسيرفر — المفروض يترفض")
	}
	if _, _, err := aiBase("lmstudio"); err != nil {
		t.Fatalf("السيرفر المعروف اترفض: %v", err)
	}
}

func TestAIProbeTimeoutIsShort(t *testing.T) {
	if aiProbeTimeout > 2*1e9 {
		t.Fatalf("مهلة الفحص طويلة: %v", aiProbeTimeout)
	}
}

func TestAIRecommendFromMachineNotFromUser(t *testing.T) {
	gb := int64(1024 * 1024 * 1024)
	cases := []struct {
		total, free, disk int64
		ok                bool
		want              string
	}{
		// جهاز صغير ممتلئ: أصغر حجم + تحذير.
		{8 * gb, gb / 4, 14 * gb, true, "1B–3B"},
		// ١٦ جيجا وفيها ٨ فاضية: ٧-٨.
		{16 * gb, 8 * gb, 40 * gb, true, "7B–8B"},
		// ٣٢ جيجا و١٦ فاضية: ١٣-١٤.
		{32 * gb, 16 * gb, 80 * gb, true, "13B–14B"},
		// قرص ضيق جدًا: مايترشّحش كبير حتى لو الرام كبيرة.
		{64 * gb, 40 * gb, 3 * gb, true, "1B–3B"},
		// مقدرناش نقرا: أصغر حجم.
		{0, 0, 0, false, "1B–3B"},
	}
	for _, c := range cases {
		got, why := aiRecommend(c.total, c.free, c.disk, c.ok)
		if !strings.HasPrefix(got, c.want) {
			t.Fatalf("ترشيح %v: جاب %q، المفروض %q", c, got, c.want)
		}
		if why == "" {
			t.Fatal("مفيش سبب مكتوب للتوصية")
		}
	}
}

func TestAINothingStartsOrStopsAServer(t *testing.T) {
	src, err := os.ReadFile("ai.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	for _, banned := range []string{"exec.Command", "Start()", "os.Remove", "os.WriteFile", "os.MkdirAll"} {
		if strings.Contains(body, banned) {
			t.Fatalf("المحرك المحلي بيعمل حاجة على الجهاز: %s", banned)
		}
	}
	if !strings.Contains(body, "مفيش أي حاجة بتشغّل سيرفر") {
		t.Fatal("مفيش تصريح واضح إنه قراءة فقط")
	}
}

func TestAICORSNoteIsHonest(t *testing.T) {
	note := aiCORSNote()
	for _, must := range []string{"--cors", "OLLAMA_ORIGINS"} {
		if !strings.Contains(note, must) {
			t.Fatalf("الملاحظة ناقصة %s", must)
		}
	}
	if !strings.Contains(note, "مش محتاج تفعيل CORS") {
		t.Fatal("الملاحظة مش بتقول إن البرنامج نفسه مش محتاج CORS")
	}
}

func TestAIHintWhenNothingRuns(t *testing.T) {
	h := aiHint("")
	if !strings.Contains(h, "مفيش سيرفر") || !strings.Contains(h, "LM Studio") {
		t.Fatalf("الجملة مش واضحة ومعاها خطوة: %q", h)
	}
	// 1.3.59: سيرفر شغال = مفيش جملة «مفيش سيرفر».
	for _, up := range []string{"lmstudio", "ollama", "llamacpp"} {
		if got := aiHint(up); got != "" {
			t.Fatalf("سيرفر %s شغال والرد لسه بيقول مفيش سيرفر: %q", up, got)
		}
	}
}

// ١٣ تاب، وكل تاب لازم يكون له قسم في القايمة اللي بتظهره — التاب الجديد
// اللي ما كانش في القايمة كان بيسيب الشاشة على صحة الجهاز.
func TestEveryTabHasItsSection(t *testing.T) {
	html := readFileT(t, "ui/index.html")
	js := readFileT(t, "ui/app.js")
	i := strings.Index(js, "['health', 'advisor'")
	if i < 0 {
		t.Fatal("مفيش قايمة الأقسام في app.js")
	}
	list := js[i:]
	if j := strings.Index(list, "]"); j > 0 {
		list = list[:j]
	}
	seen := 0
	for idx, part := range strings.Split(html, `data-tab="`) {
		if idx == 0 {
			continue
		}
		k := strings.Index(part, `"`)
		if k <= 0 {
			continue
		}
		id := part[:k]
		seen++
		if !strings.Contains(list, "'"+id+"'") {
			t.Fatalf("التاب %q مش في قايمة الأقسام — الشاشة هتفضل على تاب تاني", id)
		}
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Fatalf("التاب %q مفيش له قسم في الصفحة", id)
		}
	}
	// 1.4.57: ١٤ بطلب المستخدم (تاب «الموافقات»).
	if seen != 14 {
		t.Fatalf("عدد التابات %d، المفروض 14", seen)
	}
	// والعنوان بيتبدّل مع التاب.
	if !strings.Contains(js, "ai: { k:") {
		t.Fatal("تاب المحرك المحلي مفيش له عنوان في MIH")
	}
}

// ١٤ تاب لازم يسعوا عند ٦٠٠ بكسل: الارتفاع المضغوط لازم يقل عن ٢٨.
func TestThirteenTabsFitShortWindow(t *testing.T) {
	html, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	// 1.4.16: مفيش تابات ولا شريط جانبي. ١٣ قسم، وكل قسم له زرار في الشات،
	// ومفيش تاب مخفي ورا زرار «الأدوات».
	if n := strings.Count(string(html), `class="tab`); n != 0 {
		t.Fatalf("فيه %d تاب في الصفحة — المفروض صفر", n)
	}
	if strings.Contains(string(html), "rail") {
		t.Fatal("الشريط الجانبي رجع للصفحة")
	}
	if n := strings.Count(string(html), `data-tab="`); n != 14 {
		t.Fatalf("عدد أزرار الأقسام %d، المفروض 14", n)
	}
	css, err := os.ReadFile("ui/mihrab.css")
	if err != nil {
		t.Fatal(err)
	}
	cs := string(css)
	i := strings.Index(cs, "@media (max-height:700px)")
	if i < 0 {
		t.Fatal("مفيش وضع مضغوط لـ700")
	}
	tier := cs[i:]
	if len(tier) > 400 {
		tier = tier[:400]
	}
	if !strings.Contains(tier, "min-height:27px") {
		t.Fatal("التاب في الوضع المضغوط لسه 28 أو أكبر — 14 تاب مش هيسعوا عند 600")
	}
}
