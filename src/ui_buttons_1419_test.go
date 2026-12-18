package main

// 1.4.19: كل زرار في صف الأوامر لازم يكون له مسار حقيقي في الكود.
// الدرس اللي اتعلمناه: زرار «تحديث البرنامج» كان بيعتمد على window.confirm،
// ولما المتصفح حجب الدايالوج الزرار بقى ميّت من غير أي رسالة للمستخدم.

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func uiFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("مش قادر أقرا %s: %v", p, err)
	}
	return string(b)
}

func TestEveryChatChipHasAHandler(t *testing.T) {
	html := uiFile(t, "ui/index.html")
	js := uiFile(t, "ui/app.js")

	start := strings.Index(html, `id="chatopts"`)
	if start < 0 {
		t.Fatal("مفيش صف أوامر في الشات")
	}
	end := strings.Index(html[start:], "</div>")
	if end < 0 {
		t.Fatal("صف الأوامر مش مقفول")
	}
	chips := html[start : start+end]

	re := regexp.MustCompile(`<(?:button)[^>]*class="opt"[^>]*>`)
	btns := re.FindAllString(chips, -1)
	if len(btns) < 13 {
		t.Fatalf("عدد الأزرار %d، المفروض 13 على الأقل", len(btns))
	}
	for _, b := range btns {
		act := attr(b, "data-act")
		tab := attr(b, "data-tab")
		chat := attr(b, "data-chat")
		if act == "" && tab == "" && chat == "" {
			t.Fatalf("زرار من غير مسار: %s", b)
		}
		if act != "" {
			// chatAct لازم يكون فيها فرع للأمر ده
			if !strings.Contains(js, "act === '"+act+"'") {
				t.Fatalf("الزرار بيبعت الأمر %q ومفيش فرع ليه في chatAct", act)
			}
		}
		if tab != "" {
			if !strings.Contains(html, `<section id="`+tab+`"`) {
				t.Fatalf("الزرار بيفتح القسم %q ومفيش قسم بالاسم ده", tab)
			}
		}
		if chat != "" {
			if !strings.Contains(js, "dataset.chat === '"+chat+"'") {
				t.Fatalf("الزرار بيفتح شات %q ومفيش معالج ليه", chat)
			}
		}
	}
}

func attr(tag, name string) string {
	i := strings.Index(tag, name+`="`)
	if i < 0 {
		return ""
	}
	rest := tag[i+len(name)+2:]
	j := strings.Index(rest, `"`)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

// أي دايالوج متصفح في أي مسار = زرار ممكن يبقى ميّت من غير رسالة.
func TestNoBrowserDialogsAnywhere(t *testing.T) {
	for _, f := range []string{"ui/app.js", "ui/extra.js", "ui/remote.js"} {
		for i, line := range strings.Split(uiFile(t, f), "\n") {
			code := strings.TrimSpace(line)
			if strings.HasPrefix(code, "//") || strings.HasPrefix(code, "*") {
				continue // الكومنت مش كود
			}
			// 1.4.20: أي صيغة — window.confirm أو confirm العارية أو alert.
			for _, bad := range []string{"confirm(", "alert(", "prompt("} {
				if strings.Contains(code, bad) && !strings.Contains(code, "armedConfirm(") {
					t.Fatalf("%s سطر %d فيه %s — استخدم armedConfirm أو كارت في الصفحة", f, i+1, bad)
				}
			}
		}
	}
}
