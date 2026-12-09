package main

// «ابعت التقرير لأنيس»: بيجهّز نفس نص التقرير اللي بيتحفظ، بيقسّمه أجزاء
// تحت حد واتساب، وبيجهّز روابط wa.me. مفيش أي رفع على أي سيرفر:
// الرابط بيتبني محليًا والرسالة بتتبعت من واتساب المستخدم بإيده.

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	anissaPhone = "16508702892" // بصيغة دولية بدون +، زي ما wa.me بيطلب
	waPartLimit = 3800          // أقل من حد واتساب (4096) وبيسيب مساحة لعنوان الجزء
)

// reportPlain: نفس محتوى /report.txt بس من غير BOM وبسطر جديد عادي،
// عشان النص اللي بيتنسخ في واتساب يبقى نضيف.
func reportPlain() (string, error) {
	if lastRep == nil || lastRaw == nil {
		return "", fmt.Errorf("اعمل فحصًا أولًا، بعدها يصبح التقرير جاهزًا")
	}
	t := toText(lastRaw, lastRep)
	t = strings.TrimPrefix(t, "\ufeff")
	t = strings.ReplaceAll(t, "\r\n", "\n")
	return t, nil
}

// waEscape: ترميز للنص في رابط wa.me. %20 بدل + عشان أمان أكتر.
func waEscape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// splitForWA: بيقسّم النص على حدود السطور لأجزاء محدودة الطول، وكل جزء معاه
// عنوان «جزء ن من م». لو سطر واحد أطول من الحد، بيتقطع وبيبان إنه مقطوع
// في الجزء اللي بعده — مفيش بتر صامت.
func splitForWA(text string, limit int) []string {
	if limit < 200 {
		limit = 200
	}
	lines := strings.Split(text, "\n")
	var chunks []string
	for _, ln := range lines {
		for len([]rune(ln)) > limit-60 {
			r := []rune(ln)
			cut := limit - 60
			chunks = append(chunks, string(r[:cut])+" … (تكملة في الجزء الذي يليه)")
			ln = "(تكملة) " + string(r[cut:])
		}
		chunks = append(chunks, ln)
	}
	var parts []string
	cur := ""
	for _, c := range chunks {
		if cur == "" {
			cur = c
			continue
		}
		if len([]rune(cur))+1+len([]rune(c)) > limit {
			parts = append(parts, cur)
			cur = c
			continue
		}
		cur += "\n" + c
	}
	if strings.TrimSpace(cur) != "" {
		parts = append(parts, cur)
	}
	if len(parts) == 0 {
		parts = []string{""}
	}
	total := len(parts)
	out := make([]string, total)
	for i, p := range parts {
		out[i] = fmt.Sprintf("(%d/%d) %s", i+1, total, p)
	}
	return out
}

func waURL(text string) string {
	return "https://wa.me/" + anissaPhone + "?text=" + waEscape(text)
}

// writeReportFile: بيحفظ نسخة على القرص في مجلد التقارير (عشان زرار «افتح الفولدر»).
func writeReportFile(text string) (string, error) {
	dir := filepath.Join(dataDirPath(), "reports")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := "laptop-report-" + time.Now().Format("2006-01-02-1504") + ".txt"
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("\ufeff"+strings.ReplaceAll(text, "\n", "\r\n")), 0o600); err != nil {
		return "", err
	}
	return p, nil
}

func registerShare(mux *http.ServeMux) {
	mux.HandleFunc("/api/report/share", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		text, err := reportPlain()
		if err != nil {
			js(w, map[string]any{"ok": false, "reason": err.Error()})
			return
		}
		file, ferr := writeReportFile(text)
		parts := splitForWA(text, waPartLimit)
		out := make([]map[string]any, 0, len(parts))
		for i, p := range parts {
			out = append(out, map[string]any{
				"n":     i + 1,
				"total": len(parts),
				"chars": len([]rune(p)),
				"text":  p,
				"url":   waURL(p),
			})
		}
		dir := filepath.Join(dataDirPath(), "reports")
		res := map[string]any{
			"ok":      true,
			"parts":   out,
			"folder":  dir,
			"file":    file,
			"chars":   len([]rune(text)),
			"waPhone": "+" + anissaPhone,
		}
		if ferr != nil {
			res["fileErr"] = ferr.Error()
		}
		logEv("report-share", map[string]any{"parts": len(parts), "chars": len([]rune(text))})
		js(w, res)
	}))
	mux.HandleFunc("/api/report/folder", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		dir := filepath.Join(dataDirPath(), "reports")
		os.MkdirAll(dir, 0o700)
		opened := openFolder(dir)
		logEv("report-folder", map[string]any{"opened": opened})
		js(w, map[string]any{"ok": true, "path": dir, "opened": opened})
	}))
	mux.HandleFunc("/api/report/save-copy", guard(func(w http.ResponseWriter, r *http.Request) {
		text, err := reportPlain()
		if err != nil {
			js(w, map[string]any{"ok": false, "reason": err.Error()})
			return
		}
		p, e2 := writeReportFile(text)
		if e2 != nil {
			js(w, map[string]any{"ok": false, "reason": e2.Error()})
			return
		}
		js(w, map[string]any{"ok": true, "file": p})
	}))
}
