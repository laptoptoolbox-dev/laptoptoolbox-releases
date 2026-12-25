package main

// 1.4.79: أمر قناة واحد للقياس الكامل (space) — قراءة بس، بيرجّع JSON بالقيم.
//
// ليه: القناة كانت بترجّع حالات وأعداد، والمستخدم عايز أرقام يتصرف بيها من
// بره. الأمر ده بيجمع كل حاجة مقاسة في رد واحد: الفاضي على قرص النظام، خطة
// التفضية ببنودها وأحجامها (ومقاس/مش مقاس)، أكبر المجلدات، وسلة المحذوفات.
//
// قواعد:
//   - قراءة بس: مفيش حذف ولا نقل ولا كتابة.
//   - اللي مش مقاس بيطلع measured=false مع السبب، مش صفر.
//   - الرد نص JSON مضغوط في summary (مظروف القناة بيحمل نص واحد).

import (
	"encoding/json"
	"time"
)

// spaceCmdItem: بند في رد الأمر.
type spaceCmdItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Bytes      int64  `json:"bytes"`
	Measured   bool   `json:"measured"`
	Executable bool   `json:"executable"`
	Reversible bool   `json:"reversible"`
	Why        string `json:"why,omitempty"`
}

// spaceCmdReply: الرد الكامل.
type spaceCmdReply struct {
	Version       string         `json:"version"`
	At            string         `json:"at"`
	Drive         string         `json:"drive"`
	FreeC         int64          `json:"freeC"`
	FreeCMeasured bool           `json:"freeCMeasured"`
	TotalFreed    int64          `json:"totalFreed"`
	TotalMeasured bool           `json:"totalMeasured"`
	Projected     int64          `json:"projected"`
	ProjectedOK   bool           `json:"projectedMeasured"`
	Enough        bool           `json:"enough"`
	Short         int64          `json:"short"`
	NeedsDecision bool           `json:"needsDecision"`
	Items         []spaceCmdItem `json:"items"`
	Top           []spaceCmdTop  `json:"top10"`
	TopWhy        string         `json:"top10Why,omitempty"`
	Recycle       spaceCmdRec    `json:"recycle"`
	OtherCmd      bool           `json:"otherCmdRunning"`
}

// spaceCmdTop: أكبر مجلد. المجلد المقاس بصفر بايت يفضل مقاس، واللي مايتقاسش
// بيطلع measured=false مع سبب.
type spaceCmdTop struct {
	Name     string `json:"name"`
	Bytes    int64  `json:"bytes"`
	Measured bool   `json:"measured"`
	Partial  bool   `json:"partial,omitempty"`
	Why      string `json:"why,omitempty"`
}

// spaceCmdRec: حالة السلة على قرص النظام.
type spaceCmdRec struct {
	Bytes    int64  `json:"bytes"`
	Measured bool   `json:"measured"`
	Drive    string `json:"drive"`
	// 1.4.91: شيلنا عدّاد الملفات — كان بيطلع دايمًا صفر جنب حجم ٩١ ميجا
	// (رقمين متناقضين في نفس البند). العدّ المقاس موجود في أمر recycle-probe.
	Why string `json:"why,omitempty"`
}

// scanBusyNow: هل فيه فحص شغال دلوقتي؟ (استطلاع غير حاجز على بوابة الفحص)
func scanBusyNow() bool {
	select {
	case scanGate <- struct{}{}:
		<-scanGate
		return false
	default:
		return true
	}
}

// buildSpaceCmdReply: بيجمع كل الأرقام في رد واحد — قراءة بس.
func buildSpaceCmdReply() spaceCmdReply {
	p := buildSpacePlan1476()
	r := spaceCmdReply{
		Version: version, At: time.Now().Format(time.RFC3339), Drive: sysDriveLetter(),
		FreeC: p.FreeC, FreeCMeasured: p.FreeCOK,
		TotalFreed: p.TotalFreed, TotalMeasured: p.TotalOK,
		Projected: p.Projected, ProjectedOK: p.ProjectedOK,
		Enough: p.Enough, Short: p.Short, NeedsDecision: p.NeedsDecision,
		OtherCmd: scanBusyNow(),
	}
	for _, it := range p.Items {
		r.Items = append(r.Items, spaceCmdItem{
			ID: it.ID, Name: it.Name, Bytes: it.Bytes, Measured: it.Measured,
			// قابل للتنفيذ من البرنامج بضغطة: بند تنظيف مقاس وفيه حاجة تتمسح.
			Executable: it.Kind == "clean" && it.Measured && it.Bytes > 0,
			Reversible: it.Reversible, Why: it.Why,
		})
	}
	// أكبر المجلدات — نفس القياس المستخدم في space-top.
	r.Top, r.TopWhy = topFromPayload(topFoldersPayload())
	// السلة: نفس رقم بند الخطة بالحرف — مفيش سكان تاني يطلع رقم مختلف لنفس البند.
	r.Recycle.Drive = sysDriveLetter()
	for _, it := range p.Items {
		if it.ID == "recycle" {
			r.Recycle.Bytes, r.Recycle.Measured, r.Recycle.Why = it.Bytes, it.Measured, it.Why
			break
		}
	}
	return r
}

// spaceCmdJSON: الرد كنص JSON مضغوط — ده اللي بيتبعت في summary.
func spaceCmdJSON(r spaceCmdReply) string {
	b, err := json.Marshal(r)
	if err != nil {
		return `{"error":"تعذر تكوين الرد"}`
	}
	return string(b)
}

// spaceCmdText: سطر عربي قصير جنب الـJSON (لو حد قرا الرد بعينه).
func spaceCmdText(r spaceCmdReply) string {
	var s string
	if !r.FreeCMeasured {
		// ممنوع نطبع رقم مش مقاس — ولا صفر.
		s = "قياس المساحة: الفاضي على " + r.Drive + " مش مقاس"
	} else {
		s = "قياس المساحة: الفاضي على " + r.Drive + " " + fmtB(float64(r.FreeC)) +
			"، المتوقع بعد البنود " + fmtB(float64(r.Projected))
		if r.Enough {
			s += " (كفاية)"
		} else if r.Short > 0 {
			s += " (ناقص " + fmtB(float64(r.Short)) + ")"
		}
	}
	return s + " · " + spaceCmdJSON(r)
}

// topFromPayload: بيحوّل مخرج space-top لقايمة الخطة. المجلد اللي اتقاس بيفضل
// مقاس حتى لو صفر بايت، واللي مايتقاسش بياخد سبب.
func topFromPayload(top map[string]any) ([]spaceCmdTop, string) {
	out := []spaceCmdTop{}
	items, _ := top["items"].([]map[string]any)
	if len(items) == 0 {
		why, _ := top["why"].(string)
		if why == "" {
			why = "مقدرتش أقرا مجلدات قرص النظام"
		}
		return out, why
	}
	for i, it := range items {
		if i >= 10 {
			break
		}
		b, _ := it["bytes"].(int64)
		name, _ := it["name"].(string)
		partial, _ := it["partial"].(bool)
		out = append(out, spaceCmdTop{Name: name, Bytes: b, Measured: true, Partial: partial})
	}
	return out, ""
}
