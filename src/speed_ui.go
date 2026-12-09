package main

// 1.3.19: قسم «تسريع» كان بيعرض بنود مكتوب عليها «مغلق في المرحلة 1» ومفيش
// زرار تطبيق. بقى بيعرض بنود بدء التشغيل الحقيقية للمستخدم الحالي، وكل بند
// بيتطبّق بموافقته على الشاشة، وبيتسجّل في كارت التراجع.

import (
	"encoding/json"
	"net/http"
	"strings"
)

func registerSpeedUI(mux *http.ServeMux) {
	mux.HandleFunc("/api/speed/list", guard(func(w http.ResponseWriter, r *http.Request) {
		rows, err := startupList()
		if err != nil {
			js(w, map[string]any{"ok": false, "why": "مش قادر أقرا بنود بدء التشغيل: " + firstN(scrubOut(err.Error()), 120)})
			return
		}
		out := []map[string]any{}
		for _, x := range rows {
			// بنعدّل مفاتيح المستخدم الحالي بس — مفاتيح النظام محتاجة مدير.
			if x.Hive != "HKCU" {
				continue
			}
			out = append(out, map[string]any{"name": x.Name, "state": x.State, "hive": x.Hive})
		}
		js(w, map[string]any{"ok": true, "items": out})
	}))

	mux.HandleFunc("/api/speed/apply", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name      string
			Mode      string
			Confirmed bool
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in)
		in.Name = strings.TrimSpace(in.Name)
		in.Mode = strings.TrimSpace(in.Mode)
		if !in.Confirmed {
			js(w, map[string]any{"ok": false, "why": "مرفوض: تلزم موافقة صريحة على الشاشة."})
			return
		}
		if in.Mode != "on" && in.Mode != "off" {
			js(w, map[string]any{"ok": false, "why": "مرفوض: الحالة المطلوبة لازم تكون on أو off."})
			return
		}
		if in.Name == "" || len(in.Name) > 200 {
			js(w, map[string]any{"ok": false, "why": "مرفوض: اسم البند غير صالح."})
			return
		}
		rows, err := startupList()
		if err != nil {
			js(w, map[string]any{"ok": false, "why": "مش قادر أقرا بنود بدء التشغيل: " + firstN(scrubOut(err.Error()), 120)})
			return
		}
		before := ""
		found := false
		for _, x := range rows {
			if x.Hive == "HKCU" && x.Name == in.Name {
				before, found = x.State, true
				break
			}
		}
		if !found {
			js(w, map[string]any{"ok": false, "why": "البند مش موجود في بدء تشغيل المستخدم الحالي."})
			return
		}
		if err := startupSet("HKCU", in.Name, in.Mode); err != nil {
			logEv("ui-speed-apply-failed", map[string]any{"mode": in.Mode})
			js(w, map[string]any{"ok": false, "why": "مقدرتش أعدّل البند: " + firstN(scrubOut(err.Error()), 120)})
			return
		}
		undoID := undoAddSpeed(in.Name, "HKCU", before)
		logEv("ui-speed-apply", map[string]any{"mode": in.Mode, "before": before})
		js(w, map[string]any{"ok": true, "before": before, "after": in.Mode, "undo_id": undoID})
	}))
}
