package main

// 1.3.19: قسم «تسريع» كان بيعرض بنود مكتوب عليها «مغلق في المرحلة 1» ومفيش
// زرار تطبيق. بقى بيعرض بنود بدء التشغيل الحقيقية للمستخدم الحالي، وكل بند
// بيتطبّق بموافقته على الشاشة، وبيتسجّل في كارت التراجع.

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func registerSpeedUI(mux *http.ServeMux) {
	// 1.3.39: قياس أسباب البطء. قراءة فقط، وكل رقم جاي من الجهاز.
	mux.HandleFunc("/api/speed/measure", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, speedMeasureJSON(speedFactsNow(time.Now())))
	}))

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
			item := map[string]any{"name": x.Name, "state": x.State, "hive": x.Hive}
			tok, tat, tseen := trialStateForPanel("speed:" + x.Name)
			item["tested"] = tok
			item["test_at"] = tat
			item["test_seen"] = tseen
			out = append(out, item)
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
		// 1.3.40: نفس قاعدة الإصلاحات — البند مقفول لحد ما تجربة تنفيذ ورجوع تنجح.
		if ok, why := trialGate("speed:" + in.Name); !ok {
			js(w, map[string]any{"ok": false, "why": why})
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

// speedMeasureJSON: الشكل اللي اللوحة بتقراه. دالة نقية عشان تتختبر من غير جهاز.
// قاعدة: كل قياس بيطلع بمفتاح قيمته ومفتاح عدّاد قراءاته ومفتاح سببه، ومفيش
// مفتاح بيتحسب ومش بيطلع للوحة.
func speedMeasureJSON(f speedFacts) map[string]any {
	onStart, offStart := 0, 0
	items := make([]map[string]any, 0, len(f.Startup))
	for _, s := range f.Startup {
		if s.State == "off" {
			offStart++
		} else {
			onStart++
		}
		items = append(items, map[string]any{"name": s.Name, "state": s.State, "hive": s.Hive})
	}
	autoSvc, thirdRun := 0, 0
	for _, s := range f.Services {
		autoSvc++
		if s.ThirdParty && strings.EqualFold(s.State, "Running") {
			thirdRun++
		}
	}
	top := make([]map[string]any, 0, len(f.Top))
	for _, p := range f.Top {
		top = append(top, map[string]any{"name": p.Name, "mb": p.MB, "cpu": p.CPU})
	}
	return map[string]any{
		"ok":   true,
		"at":   f.At.Format("2006-01-02 15:04"),
		"boot": map[string]any{"sec": f.BootSeconds, "at": f.BootAt, "err": f.BootErr},
		"mem":  map[string]any{"total_mb": f.MemTotalMB, "free_mb": f.MemFreeMB, "err": f.MemErr},
		"disk": map[string]any{
			"ms": f.DiskLatencyMs, "queue": f.DiskQueue,
			"samples": f.DiskSamples, "queue_samples": f.QueueSamples,
			"err": f.DiskErr, "queue_err": f.QueueErr,
		},
		"cpu":      map[string]any{"pct": f.CPUPct, "samples": f.CPUSamples, "err": f.CPUErr},
		"startup":  map[string]any{"total": len(f.Startup), "on": onStart, "off": offStart, "err": f.StartupErr, "items": items},
		"services": map[string]any{"auto": autoSvc, "third_running": thirdRun, "err": f.ServicesErr},
		"top":      top,
		"top_err":  f.TopErr,
		"plan":     speedPlan(f),
	}
}
