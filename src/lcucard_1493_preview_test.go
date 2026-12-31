package main

// 1.4.93: توليد معاينة HTML من نفس الكود اللي بيبني سطور الكارت — الصور اللي
// بتتبعت للمراجعة بتتولد من الكود نفسه، مش مكتوبة بإيد.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLCUCardPreviewHTML(t *testing.T) {
	if os.Getenv("LTB_CARD_PREVIEW") != "1" {
		t.Skip("يُشغَّل فقط مع LTB_CARD_PREVIEW=1")
	}
	css, err := os.ReadFile("ui/mihrab.css")
	if err != nil {
		t.Fatalf("CSS: %v", err)
	}
	cases := []struct {
		name string
		c    lcuCard
	}{
		{"ssu-old-esu", lcuCardFor(cardSeams(19045, 5965, "10.0.19045.5000", esuInfo{Measured: true, Licensed: true, Program: "ESU سنة ٢"}, 18<<30, true))},
		{"ssu-ok-esu", lcuCardFor(cardSeams(19045, 7943, "10.0.19045.6200", esuInfo{Measured: true, Licensed: true, Program: "ESU سنة ٢"}, 40<<30, true))},
		{"no-esu", lcuCardFor(cardSeams(19045, 5965, "10.0.19045.5000", esuInfo{Measured: true, Licensed: false}, 18<<30, true))},
		{"no-space", lcuCardFor(cardSeams(19045, 5965, "10.0.19045.5000", esuInfo{Measured: true, Licensed: true, Program: "ESU سنة ٢"}, 900<<20, true))},
	}
	out := os.Getenv("LTB_CARD_OUT")
	if out == "" {
		out = t.TempDir()
	}
	for _, cs := range cases {
		var b strings.Builder
		b.WriteString("<!doctype html><html dir=\"rtl\" lang=\"ar\"><head><meta charset=\"utf-8\">")
		b.WriteString("<title>LaptopToolbox — " + cs.name + "</title><style>")
		b.Write(css)
		b.WriteString("\nbody{padding:18px;background:var(--bg,#0f1115)}</style></head><body>")
		b.WriteString("<h2>التحديث التجميعي</h2>")
		b.WriteString("<div class=\"note\">الكارت ده قراءة فقط: بيقرا نسختك من الريجستري، ونسخة Servicing Stack، وحالة ترخيص ESU من ويندوز، والمساحة الفاضية. مفيش تنزيل ولا تثبيت هنا.</div>")
		b.WriteString("<div id=\"lcucard\" class=\"note\">")
		for _, ln := range cs.c.Lines {
			b.WriteString("<div>" + htmlEscape(ln) + "</div>")
		}
		b.WriteString("</div>")
		b.WriteString("<div class=\"row\"><button class=\"btn\">اقرأ حالة التحديث التجميعي</button></div>")
		b.WriteString("</body></html>")
		p := filepath.Join(out, "card-"+cs.name+".html")
		if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
		t.Logf("PREVIEW %s", p)
	}
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}
