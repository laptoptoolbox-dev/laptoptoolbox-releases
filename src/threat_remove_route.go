package main

// «امسحه» في قسم التهديدات (1.3.29): إزالة تهديد سجّله Defender.
//
// البرنامج نفسه مش بيرتفع. لو مش مرفوع، الأمر بيمشي على جلسة المساعدة المرفوعة
// بأمر موقّع، والجلسة بترفض أي أمر مش موقّع أو قديم أو مكرر. النتيجة الحقيقية
// بتتقرا من سجل Defender بعد الأمر، مش من نجاح الأمر بس.

import (
	"encoding/json"
	"net/http"
	"time"
)

func threatRemoveHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
		return
	}
	var in struct {
		ThreatID  int64 `json:"threatId"`
		Confirmed bool  `json:"confirmed"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in); err != nil {
		jerr(w, http.StatusBadRequest, "الطلب غير مفهوم")
		return
	}
	if in.ThreatID <= 0 || !in.Confirmed {
		js(w, map[string]any{"ok": false, "why": "مرفوض: لازم معرّف تهديد صحيح وموافقة صريحة من الشاشة."})
		return
	}
	if !isElevated() {
		// 1.3.29: الإزالة بتمشي على جلسة المساعدة المرفوعة بأمر موقّع، بدل ما
		// نقول «محتاج صلاحية مدير» ومفيش طريق. الجلسة بترفض أي أمر مش موقّع.
		key, kok := pendingKey()
		if !kok {
			logEv("threat-remove-nokey", map[string]any{"threatId": in.ThreatID})
			js(w, map[string]any{"ok": false,
				"why": "مفتاح التوقيع المحلي مش متاح، فمش هبعت أمر إزالة للجلسة. مفيش حاجة اتغيرت."})
			return
		}
		info, live := readHelperInfo()
		if !live || !helperLive(info, time.Now()) {
			started, serr := helperStart(false, 60*time.Second)
			if serr != nil {
				logEv("threat-remove-helper-start-fail", map[string]any{"why": serr.Error()})
				js(w, map[string]any{"ok": false,
					"why": "مقدرتش أفتح جلسة الصلاحية: " + serr.Error() + " — مفيش حاجة اتغيرت."})
				return
			}
			info = started
		}
		res, err := helperRemoveThreat(info, key, in.ThreatID, time.Now())
		if err != nil {
			logEv("threat-remove-helper-fail", map[string]any{"threatId": in.ThreatID, "why": err.Error()})
			js(w, map[string]any{"ok": false,
				"why": "الجلسة المرفوعة ماردّتش على أمر الإزالة: " + err.Error() +
					" — مش معروف إذا الإزالة حصلت. اقرا السجل تاني."})
			return
		}
		out := map[string]any{"viaHelper": true, "threatId": in.ThreatID}
		if m, mok := res["result"].(map[string]any); mok {
			for k, v := range m {
				out[k] = v
			}
		} else {
			out["ok"] = false
			out["why"] = "رد الجلسة مش مفهوم، فمش معروف إذا الإزالة حصلت. اقرا السجل تاني."
		}
		logEv("threat-remove-via-helper", map[string]any{"threatId": in.ThreatID, "ok": out["ok"]})
		js(w, out)
		return
	}
	logEv("threat-remove", map[string]any{"threatId": in.ThreatID})
	js(w, removeThreatFromDevice(in.ThreatID, time.Now()))
}
