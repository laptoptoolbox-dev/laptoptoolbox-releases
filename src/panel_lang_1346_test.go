package main

// 1.3.46: قاعدة اللغة في الواجهة نفسها، مش في المراجعة بس.
// أي رسالة للمستخدم لازم تكون عربية ومعاها سبب — ممنوع نص إنجليزي خام،
// وممنوع «حدثت مشكلة» من غير سبب.

import (
	"strings"
	"testing"
)

func readUI(t *testing.T, name string) string {
	t.Helper()
	b, err := uiFS.ReadFile("ui/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// كل استخدام لرسالة خطأ المتصفح لازم يعدي على المحوّل العربي.
func TestPanelNeverPrintsRawBrowserErrors(t *testing.T) {
	for _, f := range []string{"app.js", "extra.js"} {
		s := readUI(t, f)
		for i, line := range strings.Split(s, "\n") {
			if !strings.Contains(line, ".message") {
				continue
			}
			// المسموح: جوّه محوّل الرسائل نفسه (errText).
			if strings.Contains(line, "const m = String(") {
				continue
			}
			t.Errorf("%s:%d نص خطأ خام من غير المحوّل العربي: %s", f, i+1, strings.TrimSpace(line))
		}
	}
}

// مفيش رسالة عامة من غير سبب.
func TestPanelHasNoReasonlessErrors(t *testing.T) {
	for _, f := range []string{"app.js", "extra.js"} {
		s := readUI(t, f)
		for i, line := range strings.Split(s, "\n") {
			if !strings.Contains(line, "حدثت مشكلة") {
				continue
			}
			if strings.Contains(line, "errText(") {
				continue
			}
			t.Errorf("%s:%d رسالة من غير سبب: %s", f, i+1, strings.TrimSpace(line))
		}
	}
}

// كل زرار في اللوحة مربوط بمعالج، ومفيش زرار من غير معرّف.
func TestPanelButtonsHaveHandlers(t *testing.T) {
	html := readUI(t, "index.html")
	js := readUI(t, "app.js") + readUI(t, "extra.js")
	start := strings.Index(html, "<main>")
	end := strings.Index(html, "</main>")
	if start < 0 || end < 0 {
		t.Fatal("مفيش <main> في الصفحة")
	}
	body := html[start:end]
	for {
		i := strings.Index(body, "<button")
		if i < 0 {
			break
		}
		j := strings.Index(body[i:], ">")
		if j < 0 {
			break
		}
		tag := body[i : i+j]
		body = body[i+j:]
		k := strings.Index(tag, "id=\"")
		if k < 0 {
			// أزرار الفلترة بتشتغل بمعالج واحد على data-f.
			if strings.Contains(tag, "data-") {
				continue
			}
			t.Errorf("زرار من غير id: %s", tag)
			continue
		}
		rest := tag[k+4:]
		id := rest[:strings.Index(rest, "\"")]
		bound := strings.Contains(js, "'#" + id + "'") || strings.Contains(js, "\"#" + id + "\"") ||
			strings.Contains(js, "getElementById('" + id + "')") || strings.Contains(js, "getElementById(\"" + id + "\")")
		if !bound {
			t.Errorf("الزرار #%s مفيهوش أي معالج في الجافاسكريبت", id)
		}
	}
}
