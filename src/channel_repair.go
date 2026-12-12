package main

// أوامر إصلاح على القناة (1.4.7): قايمة البنود، وتنفيذ بند واحد بعينه.
//
// القواعد:
//   - التنفيذ بيقف على موافقة المستخدم على الشاشة زي أي أمر بيغيّر حاجة.
//   - بند واحد بالظبط في الأمر، من القايمة المعروفة بس.
//   - التنفيذ بيمشي على نفس كود اللوحة بالظبط: تجربة ناجحة قبل التنفيذ،
//     قراءة الحالة قبل، وتسجيل التراجع.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// capRW: مآخذ رد HTTP محلي، عشان القناة تستخدم نفس دوال اللوحة بالحرف.
type capRW struct {
	code int
	body []byte
}

func (c *capRW) Header() http.Header { return http.Header{} }
func (c *capRW) Write(b []byte) (int, error) {
	c.body = append(c.body, b...)
	return len(b), nil
}
func (c *capRW) WriteHeader(code int) { c.code = code }

// repairIDKnown: البند موجود في أي كتالوج من كتالوجات الإصلاح؟
func repairIDKnown(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	if strings.HasPrefix(id, startupRepairPrefix) {
		return len(id) > len(startupRepairPrefix)
	}
	if _, ok := repair2ByID(id); ok {
		return true
	}
	_, ok := repairByID(id)
	return ok
}

// repairListPayload: البنود وحالتها. أرقام وأسماء بنود بس — مفيش مسارات.
func repairListPayload() map[string]any {
	items, _ := repairList()
	out := []map[string]any{}
	applied := 0
	for _, it := range items {
		row := map[string]any{
			"id":      str(it, "id"),
			"title":   str(it, "title"),
			"kind":    str(it, "kind"),
			"state":   str(it, "state"),
			"applied": it["applied"] == true,
		}
		if it["needs_restart"] == true {
			row["needs_restart"] = true
		}
		if errText, ok := it["err"].(string); ok && errText != "" {
			row["err"] = firstN(errText, 140)
		}
		if it["applied"] == true {
			applied++
		}
		out = append(out, row)
	}
	return map[string]any{"n": len(out), "applied": applied, "items": out, "at": time.Now().UTC().Format(time.RFC3339)}
}

// repairApplyPayload: تنفيذ بند واحد. بيرجّع ملخص فيه ok وسبب الفشل واسم البند.
func repairApplyPayload(arg string) (map[string]any, error) {
	id := strings.TrimSpace(arg)
	if !repairIDKnown(id) {
		return nil, fmt.Errorf("بند إصلاح غير معروف: %s", firstN(id, 40))
	}
	var res map[string]any
	switch {
	case strings.HasPrefix(id, startupRepairPrefix):
		w := &capRW{}
		applyStartupRepair(w, id)
		res = capJSON(w)
	case repair2KnownID(id):
		d2, _ := repair2ByID(id)
		w := &capRW{}
		applyRepair2(w, id, d2)
		res = capJSON(w)
	default:
		res = repairApplyCatalogConfirmed(id)
	}
	if res == nil {
		return nil, fmt.Errorf("رد غير مفهوم من مسار التنفيذ")
	}
	if res["ok"] != true {
		why := str(res, "why")
		if why == "" {
			why = "مقدرتش أنفّذ البند"
		}
		return nil, fmt.Errorf("%s", why)
	}
	out := map[string]any{"applied": true}
	if u, ok := res["undo_id"]; ok {
		out["undo_id"] = u
	}
	out["title"] = repairTitle(id)
	logEv("repair-apply-channel", map[string]any{"id": id})
	return out, nil
}

func repair2KnownID(id string) bool {
	_, ok := repair2ByID(id)
	return ok
}

func repairTitle(id string) string {
	if d, ok := repair2ByID(id); ok {
		return d.Title
	}
	if d, ok := repairByID(id); ok {
		return d.Title
	}
	return id
}

func capJSON(w *capRW) map[string]any {
	if w == nil || len(w.body) == 0 {
		return nil
	}
	var out map[string]any
	if json.Unmarshal(w.body, &out) != nil {
		return nil
	}
	return out
}
