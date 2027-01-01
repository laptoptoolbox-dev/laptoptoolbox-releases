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
		{"1-updated", lcuCardFor(cardSeams(19045, 7943, "10.0.19045.6200", esuOn(), 18<<30, true))},
		{"2-missing-ssu", lcuCardFor(cardSeams(19045, 7943, "10.0.19045.5000", esuOn(), 18<<30, true))},
		{"3-missing-cumulative", lcuCardFor(cardSeams(19045, 7000, "10.0.19045.6200", esuOn(), 18<<30, true))},
		{"4-missing-both", lcuCardFor(cardSeams(19045, 5000, "10.0.19045.4000", esuOn(), 18<<30, true))},
		{"5-esu-off", lcuCardFor(cardSeams(19045, 5000, "10.0.19045.4000", esuInfo{Measured: true, Licensed: false}, 18<<30, true))},
		{"6-incomplete", lcuCardFor(cardSeams(0, 0, "", esuInfo{Measured: false, Err: "الخدمة مش متاحة"}, 0, false))},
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
		b.WriteString("<div style=\"font-weight:700;font-size:15px;margin-bottom:6px\">" + htmlEscape(cs.c.Verdict) + "</div>")
		for _, st := range cs.c.Steps {
			b.WriteString("<div><a href=\"" + st.URL + "\" target=\"_blank\" rel=\"noopener\">KB" + st.KB + "</a>" +
				htmlEscape(" — "+st.Title+": "+st.What) + "</div>")
		}
		rest := cs.c.Lines[1+len(cs.c.Steps):]
		for _, ln := range rest {
			b.WriteString("<div>" + htmlEscape(ln) + "</div>")
		}
		b.WriteString("</div>")
		btn := "زرار «أصلح تلقائيًا»: مش ظاهر — مفيش فعل حقيقي البرنامج يقدر ينفّذه في الحالة دي."
		if cs.c.HasAction {
			btn = "زرار «أصلح تلقائيًا»: ظاهر."
		}
		b.WriteString("<div class=\"note\">" + htmlEscape(btn) + "</div>")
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
