package main

import (
	"encoding/json"
	"net/http"
	"os"
)

// 1.4.73: البرنامج يقرر الخطوة الجاية بنفسه.
//
// لحد دلوقتي البرنامج كان بيقيس ويسيب الأرقام للمستخدم: المساحة كام، والـSSU
// إيه، والتسطيب محتاج إيه. الخطوة دي بتخلي القرار نفسه يطلع من البرنامج: ترتيب
// واحد واضح للخطوة الجاية، بسببه وبالرقم المقاس اللي خلى الاختيار ده.
//
// حدود متعمّدة: البرنامج بيشخّص ويختار ويقترح — مش بينفّذ. التنفيذ (تحديث
// ويندوز، حذف/نقل ملفات، تثبيت الحزمة) بيفضل بضغطة المستخدم، وده قانون سبكي.

// nextStep: الخطوة الجاية اللي البرنامج بيوصي بيها.
type nextStep struct {
	ID      string `json:"id"`      // windows-update | free-space | install | none
	Title   string `json:"title"`   // سطر واحد للمستخدم
	Why     string `json:"why"`     // السبب بالعربي، بالأرقام المقاسة
	Action  string `json:"action"`  // اسم الفعل اللي الواجهة تعرضه
	Percent int    `json:"percent"` // 0..100 — نسبة الجاهزية للتسطيب
}

// nextStepInput: كل اللي القرار محتاجه، مقاس.
type nextStepInput struct {
	SSUMeasured  bool
	SSUVersion   string
	SSURequired  string // الرقم المطلوب للحزمة الحالية
	SpaceMeasure bool   // قراءة C اتقرأت فعلًا
	FreeBytes    int64
	MoveableB    int64
	NeededBytes  int64
}

// decideNextStep: بيرتب الأولويات: تحديث ويندوز الأول (لو الـSSU ناقص)، وبعده
// المساحة، وبعدهم التسطيب. لو مفيش قياس، بيقول كده — مش بيخمّن.
func decideNextStep(in nextStepInput) nextStep {
	if !in.SpaceMeasure && !in.SSUMeasured {
		return nextStep{ID: "none", Title: "محتاج قراءة من الجهاز الأول",
			Why:    "مفيش قياس مساحة ولا نسخة تحديث مقروءة، فمفيش توصية مبنية على أرقام.",
			Action: "", Percent: 0}
	}

	// بوابة الـSSU: الحكم على «كفاية» بيتطلب قراءة فعلية ورقم مطلوب معروف.
	// من غيرهم مفيش حكم — ومفيش «جاهز» ولا 100%.
	ssuKnown := in.SSUMeasured && in.SSURequired != ""
	if ssuKnown {
		if ok, why := ssuVerdictForKB(lcuDefaultKB, in.SSUVersion); !ok {
			return nextStep{ID: "windows-update",
				Title:   "حدّث Windows الأول",
				Why:     why,
				Action:  "افتح Windows Update",
				Percent: 10}
		}
	}

	if in.SpaceMeasure {
		have := in.FreeBytes + in.MoveableB
		if in.NeededBytes > 0 && have < in.NeededBytes {
			short := in.NeededBytes - have
			return nextStep{ID: "free-space",
				Title:   "وفّر مساحة على C",
				Why:     "الفاضي على C " + fmtB(float64(in.FreeBytes)) + "، واللي ينقل " + fmtB(float64(in.MoveableB)) + "، والمطلوب للتسطيب " + fmtB(float64(in.NeededBytes)) + ". الناقص " + fmtB(float64(short)) + ".",
				Action:  "وفّر مساحة",
				Percent: 50}
		}
		// المساحة تمام، بس نسخة التحديث مش مقروءة أو المطلوب مش معروف:
		// مفيش «جاهز» ومفيش 100% على غير قياس.
		if !ssuKnown {
			return nextStep{ID: "ssu-read",
				Title:   "محتاج قراءة نسخة التحديث",
				Why:     "المساحة تمام، بس نسخة التحديث (SSU) مش مقروءة أو الرقم المطلوب للحزمة مش معروف — فمش هقول إن الجهاز جاهز للتسطيب من غير قياس.",
				Action:  "اقرأ نسخة التحديث",
				Percent: 0}
		}
		return nextStep{ID: "install",
			Title:   "الجهاز جاهز للتسطيب",
			Why:     "الفاضي على C " + fmtB(float64(in.FreeBytes)) + " والمطلوب " + fmtB(float64(in.NeededBytes)) + "، ونسخة التحديث " + in.SSUVersion + " كفاية (المطلوب " + in.SSURequired + " أو أحدث).",
			Action:  "سطّب ويندوز",
			Percent: 100}
	}

	// المساحة مش مقاسة: مفيش قرار تسطيب من غير قراءة.
	why := "نسخة التحديث كفاية، بس مفيش قراءة مساحة على C فمش هقرر التسطيب."
	if !ssuKnown {
		why = "مفيش قراءة مساحة على C، ونسخة التحديث مش مقروءة كفاية — محتاج القراءتين قبل أي قرار."
	}
	return nextStep{ID: "none", Title: "محتاج قراءة المساحة",
		Why:     why,
		Action:  "افحص المساحة",
		Percent: 0}
}

// nextStepFromReport: بيحوّل تقرير المساحة لقرار — نفس الأرقام اللي المستخدم
// شايفها، مفيش مصدر تاني.
func nextStepFromReport(r spaceReport1469) nextStep {
	in := nextStepInput{
		SpaceMeasure: len(r.Drives) > 0 && r.Drives[0].Measured,
		MoveableB:    r.Moveable,
		NeededBytes:  installNeededBytes,
	}
	if in.SpaceMeasure {
		in.FreeBytes = r.Drives[0].Free
	}
	if v, ok := ssuCurrent(); ok {
		in.SSUMeasured = true
		in.SSUVersion = v
		in.SSURequired = lcuSSURequirement[lcuDefaultKB]
	}
	return decideNextStep(in)
}

// nextStepNow: القرار من غير قراية مجلدات (سريع) — بيستخدم تقرير المساحة
// المحفوظ لو موجود، وإلا قراءة الفاضي على C بس.
func nextStepNow() nextStep {
	if b, err := os.ReadFile(spaceReportPath()); err == nil {
		var r spaceReport1469
		if json.Unmarshal(b, &r) == nil && len(r.Drives) > 0 {
			in := nextStepInput{SpaceMeasure: r.Drives[0].Measured, FreeBytes: r.Drives[0].Free,
				MoveableB: r.Moveable, NeededBytes: installNeededBytes}
			if v, ok := ssuCurrent(); ok {
				in.SSUMeasured = true
				in.SSUVersion = v
				in.SSURequired = lcuSSURequirement[lcuDefaultKB]
			}
			return decideNextStep(in)
		}
	}
	in := nextStepInput{NeededBytes: installNeededBytes}
	if free, _, ok := freeBytes(`C:\`); ok && free > 0 {
		in.SpaceMeasure, in.FreeBytes = true, free
	}
	if v, ok := ssuCurrent(); ok {
		in.SSUMeasured = true
		in.SSUVersion = v
		in.SSURequired = lcuSSURequirement[lcuDefaultKB]
	}
	return decideNextStep(in)
}

// registerNextStep: GET /api/nextstep — القرار اللي البرنامج وصّى بيه.
func registerNextStep(mux *http.ServeMux) {
	mux.HandleFunc("/api/nextstep", guard(func(w http.ResponseWriter, r *http.Request) {
		ns := nextStepNow()
		js(w, map[string]any{"ok": true, "id": ns.ID, "title": ns.Title,
			"why": ns.Why, "action": ns.Action, "percent": ns.Percent})
	}))
}
