package main

// قسم «التهديدات»: قراءة سجل Defender المحلي (Get-MpThreatDetection و
// Get-MpThreat) وعرضه بالعربي. قراءة فقط، مفيش إنترنت، ومفيش أي حكم من عندنا:
// كل حقل إما جاي من Defender أو مكتوب عليه «غير مسجل».

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// threatRow: تهديد واحد كما سيُعرض على الشاشة.
type threatRow struct {
	ThreatID   int64    `json:"threatId"`
	Name       string   `json:"name"`
	Severity   string   `json:"severity"`
	SeverityID int      `json:"severityId"`
	Status     string   `json:"status"`
	StatusID   int      `json:"statusId"`
	Active     bool     `json:"active"`
	Paths      []string `json:"paths"`
	DetectedAt string   `json:"detectedAt,omitempty"`
	Action     string   `json:"action,omitempty"`
	ActionID   int      `json:"actionId,omitempty"`
	Source     string   `json:"source"` // العملية اللي Defender سجلها، أو «المصدر غير مسجل»
	SourceNote string   `json:"sourceNote,omitempty"`
	Exists     bool     `json:"exists"` // الملف لسه موجود على القرص؟ (فحص وقت القراءة)
}

// threatReport: نتيجة القراءة كاملة.
type threatReport struct {
	OK      bool        `json:"ok"`
	Why     string      `json:"why,omitempty"`
	Rows    []threatRow `json:"rows"`
	Count   int         `json:"count"`
	Active  int         `json:"active"`
	ReadAt  string      `json:"readAt"`
	History bool        `json:"history"` // هل فيه سجل تاريخي ولا فاضي
}

// mpDetection: الحقول اللي بنقراها من Get-MpThreatDetection (الباقي بنتجاهله).
type mpDetection struct {
	ThreatID                       int64    `json:"ThreatID"`
	DetectionID                    int64    `json:"DetectionID"`
	InitialDetectionTime           string   `json:"InitialDetectionTime"`
	ProcessName                    string   `json:"ProcessName"`
	Resources                      []string `json:"Resources"`
	ThreatStatusID                 int      `json:"ThreatStatusID"`
	CleaningActionID               int      `json:"CleaningActionID"`
	CurrentThreatExecutionStatusID int      `json:"CurrentThreatExecutionStatusID"`
	ActionSuccess                  bool     `json:"ActionSuccess"`
}

// mpThreat: الحقول اللي بنقراها من Get-MpThreat.
type mpThreat struct {
	ThreatID   int64    `json:"ThreatID"`
	ThreatName string   `json:"ThreatName"`
	SeverityID int      `json:"SeverityID"`
	IsActive   bool     `json:"IsActive"`
	Resources  []string `json:"Resources"`
}

// asJSONArray: PowerShell بيرجّع كائن واحد (مش مصفوفة) لو فيه نتيجة واحدة،
// وبيرجّع سلسلة فاضية لو مفيش نتايج. الدالة دي بتوحّد الشكلين.
func asJSONArray(raw []byte) ([]json.RawMessage, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil, nil
	}
	if strings.HasPrefix(s, "{") {
		return []json.RawMessage{json.RawMessage(s)}, nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal([]byte(s), &arr); err != nil {
		return nil, err
	}
	return arr, nil
}

// severityArabic: الأرقام زي ما مايكروسوفت بتعرّفها في Get-MpThreat. الكود
// نفسه بيتعرض جنب النص دايمًا، فلو الترجمة مختلفة الرقم يفضل قدام المستخدم.
func severityArabic(id int) string {
	switch id {
	case 0:
		return "غير محددة"
	case 1:
		return "منخفضة"
	case 2:
		return "متوسطة"
	case 3:
		return "عالية"
	case 4:
		return "شديدة"
	case 5:
		return "شديدة"
	}
	return "كود غير معروف"
}

// statusArabic: ThreatStatusID من Defender.
func statusArabic(id int) string {
	switch id {
	case 0:
		return "غير معروفة"
	case 1:
		return "متعرّف عليه (نشط)"
	case 2:
		return "اتنضّف"
	case 3:
		return "في الحجر"
	case 4:
		return "اتشال"
	case 5:
		return "مسموح بيه"
	case 6:
		return "محجوب"
	case 102:
		return "مفيش حالة مسجلة"
	}
	return "كود غير معروف"
}

// actionArabic: CleaningActionID — الإجراء اللي Defender عملّه.
func actionArabic(id int) string {
	switch id {
	case 0:
		return "مفيش إجراء مسجل"
	case 1:
		return "تنضيف"
	case 2:
		return "حجر"
	case 3:
		return "إزالة"
	case 4:
		return "سماح"
	case 6:
		return "حجب"
	case 8:
		return "مفيش إجراء"
	case 9:
		return "حجب على مستوى الشبكة"
	}
	return "كود غير معروف"
}

// parseThreatHistory: بيجمع الديتكشن مع بيانات التهديد (الاسم والخطورة).
// أي حقل مش موجود في سجل Defender بيتكتب «غير مسجل» — مفيش تخمين.
func parseThreatHistory(detRaw, thrRaw []byte) ([]threatRow, error) {
	detArr, err := asJSONArray(detRaw)
	if err != nil {
		return nil, fmt.Errorf("سجل الاكتشافات مش مقروء: %v", err)
	}
	thrArr, err := asJSONArray(thrRaw)
	if err != nil {
		return nil, fmt.Errorf("سجل التهديدات مش مقروء: %v", err)
	}
	byID := map[int64]mpThreat{}
	for _, r := range thrArr {
		var t mpThreat
		if json.Unmarshal(r, &t) != nil {
			continue
		}
		byID[t.ThreatID] = t
	}
	rows := []threatRow{}
	seen := map[int64]bool{}
	for _, r := range detArr {
		var d mpDetection
		if json.Unmarshal(r, &d) != nil {
			continue
		}
		t := byID[d.ThreatID]
		row := threatRow{
			ThreatID:   d.ThreatID,
			Name:       t.ThreatName,
			SeverityID: t.SeverityID,
			Severity:   severityArabic(t.SeverityID),
			StatusID:   d.ThreatStatusID,
			Status:     statusArabic(d.ThreatStatusID),
			Active:     t.IsActive,
			ActionID:   d.CleaningActionID,
			Action:     actionArabic(d.CleaningActionID),
			DetectedAt: d.InitialDetectionTime,
			Source:     "المصدر غير مسجل",
			Paths:      []string{},
		}
		if row.Name == "" {
			row.Name = "اسم التهديد مش مسجل في سجل Defender"
		}
		// المسارات: من الاكتشاف الأول، ولو فاضي من بيانات التهديد.
		row.Paths = append(row.Paths, d.Resources...)
		if len(row.Paths) == 0 {
			row.Paths = append(row.Paths, t.Resources...)
		}
		// هل الملف لسه موجود على القرص؟ ده اللي بيحدد لو زرار «امسحه» له معنى.
		for _, p := range row.Paths {
			if p != "" {
				if _, err := os.Stat(strings.TrimPrefix(p, "file:_")); err == nil {
					row.Exists = true
					break
				}
			}
		}
		// مصدر التشغيل: العملية اللي Defender سجّلها. لو مش مسجلة بنقولها.
		if p := strings.TrimSpace(d.ProcessName); p != "" {
			row.Source = p
		}
		if d.CurrentThreatExecutionStatusID == 1 {
			row.SourceNote = "Defender سجّل إن التهديد اشتغل فعلاً على الجهاز"
		} else if d.CurrentThreatExecutionStatusID == 2 {
			row.SourceNote = "Defender سجّل إن التهديد ما اشتغلش"
		}
		rows = append(rows, row)
		seen[d.ThreatID] = true
	}
	// تهديدات معروفة في Get-MpThreat وملهاش اكتشاف مسجّل: بتتعرض كمان،
	// لأن المستخدم محتاج يشوفها مش تختفي.
	for id, t := range byID {
		if seen[id] {
			continue
		}
		rows = append(rows, threatRow{
			ThreatID: id, Name: t.ThreatName, SeverityID: t.SeverityID, Severity: severityArabic(t.SeverityID),
			Status: "مفيش اكتشاف مسجل", StatusID: -1, Active: t.IsActive, Paths: t.Resources,
			Source: "المصدر غير مسجل", Action: "غير مسجل",
		})
	}
	// الأحدث الأول، ولو مفيش وقت نرتب بالمعرّف.
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].DetectedAt != rows[j].DetectedAt {
			return rows[i].DetectedAt > rows[j].DetectedAt
		}
		return rows[i].ThreatID > rows[j].ThreatID
	})
	return rows, nil
}

// threatReportFrom: بيبني التقرير من مخرجات الأمرين.
//
// 1.3.29-fix (رفضته الجودة): مخرَج فاضي مش دليل على إن السجل فاضي. لو الأمر
// نفسه فشل، readErr بيبقى مش nil والقراءة تتحسب فاشلة — مش نجاح ولا «مفيش
// تهديدات». المخرج الفاضي معناه «مفيش تهديدات» بس لما الأمر يرجع بنجاح.
func threatReportFrom(detRaw, thrRaw []byte, readErr error, now time.Time) threatReport {
	if readErr != nil {
		return threatReport{ReadAt: now.Format(time.RFC3339), Rows: []threatRow{}, OK: false,
			Why: "مش قادر أقرا سجل Defender: " + readErr.Error()}
	}
	rows, err := parseThreatHistory(detRaw, thrRaw)
	rep := threatReport{ReadAt: now.Format(time.RFC3339), Rows: rows, Count: len(rows)}
	if err != nil {
		rep.Why = err.Error()
		return rep
	}
	rep.OK = true
	rep.History = len(rows) > 0
	for _, r := range rows {
		if r.Active {
			rep.Active++
		}
	}
	if len(rows) == 0 {
		rep.Why = "سجل Defender مفيهوش أي تهديد مسجل على الجهاز."
	}
	return rep
}

// threatRemovalVerdict: قرار «اتشال ولا لأ» بعد أمر الإزالة، من سجل Defender
// نفسه. الدالة دي نقية عشان تتختبر على أي نظام.
//
// قاعدة 1.3.29-fix: Defender بيسيب صف تاريخي بعد الإزالة — الحالة بتبقى «اتشال»
// (كود 4) وIsActive=false. الصف التاريخي مش فشل. والفشل الحقيقي هو صف لسه نشط.
// ولو القراءة نفسها فشلت، القرار «مش معروف» مش «اتشال».
func threatRemovalVerdict(id int64, rep threatReport) map[string]any {
	if !rep.OK {
		why := rep.Why
		if why == "" {
			why = "القراءة رجعت فاضية"
		}
		return map[string]any{"ok": false, "unknown": true, "threatId": id,
			"why": "أمر الإزالة اتنفّذ، لكن مقدرتش أقرا سجل Defender بعده، فمش معروف إذا التهديد اتشال (" + why + "). اقرا السجل تاني."}
	}
	for _, r := range rep.Rows {
		if r.ThreatID != id {
			continue
		}
		// صف تاريخي: اتشال أو اتنضّف أو مش نشط = الإزالة نجحت.
		if !r.Active || r.StatusID == 4 || r.StatusID == 2 {
			return map[string]any{"ok": true, "gone": true, "threatId": id,
				"status": r.Status, "statusId": r.StatusID, "active": r.Active,
				"msg": "التهديد رقم " + strconv.FormatInt(id, 10) + " اتشال. سجل Defender لسه فيه صف تاريخي بحالة «" + r.Status + "» ومش نشط."}
		}
		return map[string]any{"ok": false, "stillThere": true, "threatId": id, "row": r,
			"why": "أمر الإزالة اتنفّذ، لكن التهديد لسه نشط في سجل Defender بحالة: " + r.Status + " (كود " + strconv.Itoa(r.StatusID) + ")."}
	}
	return map[string]any{"ok": true, "gone": true, "threatId": id,
		"msg": "التهديد رقم " + strconv.FormatInt(id, 10) + " مبقاش مسجّل في سجل Defender بعد الإزالة."}
}
