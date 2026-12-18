package main

// 1.4.51: مسار الإصلاح الذاتي — ضغطة واحدة، والتطبيق هو اللي بينفّذ.
//
// الترتيب: نقطة استعادة (لو مفيش نقطة صالحة في تشغيل الويندوز الحالي) →
// sfc /scannow → dism /online /cleanup-image /restorehealth.
// بيقف عند أول خطوة تفشل ويقول اسمها وسببها بالعربي. مفيش ريستارت، ومفيش
// تحديث ويندوز جوه المسار ده — التحديث كارت تاني بعد ما الإصلاح ينجح.

import (
	"sync"
	"time"
)

const (
	flowPhaseRestore = "restore"
	flowPhaseSFC     = "sfc"
	flowPhaseHeal    = "restorehealth"
)

type flowStepResult struct {
	Step   string `json:"step"`
	OK     bool   `json:"ok"`
	Code   int    `json:"code"`
	Why    string `json:"why,omitempty"`
	Note   string `json:"note,omitempty"`
	Took   int    `json:"took"`
	Verdict string `json:"verdict,omitempty"`
}

type flowState struct {
	Phase   string           `json:"phase"` // idle | running | done | failed
	Step    string           `json:"step"`
	Why     string           `json:"why"`
	Steps   []flowStepResult `json:"steps"`
	Started time.Time        `json:"started"`
	Ended   time.Time        `json:"ended"`
}

var (
	flowMu  sync.Mutex
	flowCur = &flowState{Phase: "idle"}
)

func flowSnapshot() flowState {
	flowMu.Lock()
	defer flowMu.Unlock()
	return *flowCur
}

func flowSet(f func(*flowState)) {
	flowMu.Lock()
	defer flowMu.Unlock()
	f(flowCur)
}

func flowRunning() bool { return flowSnapshot().Phase == "running" }

// flowLine: سطر عربي لحالة المسار.
func flowLine() string {
	s := flowSnapshot()
	switch s.Phase {
	case "running":
		switch s.Step {
		case flowPhaseRestore:
			return "الإصلاح شغال: نقطة استعادة…"
		case flowPhaseSFC:
			return "الإصلاح شغال: فحص وإصلاح ملفات النظام (sfc)…"
		case flowPhaseHeal:
			return "الإصلاح شغال: إصلاح مخزن المكوّنات (restorehealth)…"
		}
		return "الإصلاح شغال…"
	case "done":
		return "الإصلاح خلص: " + flowStepsLine(s.Steps)
	case "failed":
		return "الإصلاح وقف: " + scrubOut(s.Why)
	}
	return "مفيش إصلاح اتعمل من البرنامج في الجلسة دي"
}

// flowStepsLine: ملخص الخطوات اللي خلصت.
func flowStepsLine(steps []flowStepResult) string {
	out := ""
	for _, st := range steps {
		if out != "" {
			out += " · "
		}
		name := st.Step
		switch st.Step {
		case flowPhaseRestore:
			name = "نقطة استعادة"
		case flowPhaseSFC:
			name = "sfc"
		case flowPhaseHeal:
			name = "restorehealth"
		}
		if st.Note != "" {
			out += name + " (" + scrubOut(st.Note) + ")"
			continue
		}
		out += name + " كود " + itoa64(int64(st.Code))
	}
	return scrubOut(out)
}

func flowProgressPayload() map[string]any {
	s := flowSnapshot()
	out := map[string]any{"ok": true, "phase": s.Phase, "step": s.Step,
		"running": s.Phase == "running", "line": flowLine(), "gate": restoreGateLine()}
	if s.Why != "" {
		out["why"] = scrubOut(s.Why)
	}
	if len(s.Steps) > 0 {
		// 1.4.54 (مراجعة QA): أي نص من الخطوات بيتنقّى قبل ما يطلع.
		clean := make([]flowStepResult, 0, len(s.Steps))
		for _, st := range s.Steps {
			st.Why = scrubOut(st.Why)
			st.Note = scrubOut(st.Note)
			st.Verdict = scrubOut(st.Verdict)
			clean = append(clean, st)
		}
		out["steps"] = clean
	}
	if !s.Started.IsZero() {
		out["started"] = s.Started.UTC().Format(time.RFC3339)
	}
	if !s.Ended.IsZero() {
		out["took"] = int(s.Ended.Sub(s.Started).Seconds())
	}
	return out
}

// repairFlowCmd: بدء المسار. بترد على طول والنتيجة بتتنشر لوحدها.
func repairFlowCmd(c *command, now time.Time) (map[string]any, error) {
	if flowRunning() {
		return map[string]any{"ok": false, "why": "فيه إصلاح شغال بالفعل — استنى يخلص"}, nil
	}
	// 1.4.51: نفس تغطية «فيه شغل شغال» — تحديث، نقطة، إصلاح مكوّنات، تنظيف/تسريع،
	// فحص، نسخة احتياطية، تفعيل حماية، أو جلسة تحكم. الإصلاح مش بيتزاحم مع حاجة.
	if idleBusyCore() || remoteBusy() {
		return map[string]any{"ok": false, "why": "فيه مهمة تانية شغالة على الجهاز — الإصلاح بيشتغل لوحده"}, nil
	}
	flowSet(func(s *flowState) { *s = flowState{Phase: "running", Step: flowPhaseRestore, Started: now} })
	logEv("repair-flow-start", nil)
	go repairFlowWorker(c, now)
	return map[string]any{"ok": true, "started": true}, nil
}

// repairFlowWorker: التسلسل كامل في الخلفية.
func repairFlowWorker(c *command, started time.Time) {
	sum := map[string]any{}
	steps := []flowStepResult{}
	fail := func(step, why string, code int) {
		flowSet(func(s *flowState) {
			s.Phase = "failed"
			s.Why = why
			s.Ended = time.Now()
			s.Steps = append([]flowStepResult{}, steps...)
		})
		logEv("repair-flow-fail", map[string]any{"step": step, "why": why, "code": code})
		sum["ok"] = false
		sum["why"] = why
		sum["step"] = step
		sum["code"] = code
		sum["steps"] = steps
		if c != nil {
			publishResult(c, sum, false, why)
		}
	}
	stepStart := func(step string) {
		flowSet(func(s *flowState) { s.Step = step })
	}

	// ١) نقطة استعادة — بتتعمل بس لو مفيش نقطة صالحة في تشغيل الويندوز الحالي.
	stepStart(flowPhaseRestore)
	t0 := time.Now()
	if ok, _ := restoreGateForBoot(); ok {
		note := "موجودة ومتحققة"
		if w := restoreRecordWhen(); w != "" {
			note = "موجودة ومتحققة: " + scrubOut(w)
		}
		steps = append(steps, flowStepResult{Step: flowPhaseRestore, OK: true, Note: note, Took: int(time.Since(t0).Seconds())})
	} else {
		desc := restoreDesc(time.Now())
		res, err := createRestorePointFn(desc, time.Now())
		if err != nil {
			steps = append(steps, flowStepResult{Step: flowPhaseRestore, OK: false, Why: err.Error(), Took: int(time.Since(t0).Seconds())})
			fail(flowPhaseRestore, err.Error(), -1)
			return
		}
		when := res.Created
		if when == "" {
			when = time.Now().Format("2006-01-02 15:04")
		}
		if serr := saveRestoreRecord(res.Seq, when, desc); serr != nil {
			// النقطة اتعملت، بس السجل مش مكتوب: مفيش دليل يتحفظ، فبنقف.
			why := "نقطة الاستعادة اتعملت بس مش قادر أسجل دليلها على القرص: " + serr.Error()
			steps = append(steps, flowStepResult{Step: flowPhaseRestore, OK: false, Why: why, Took: int(time.Since(t0).Seconds())})
			fail(flowPhaseRestore, why, -1)
			return
		}
		restoreSet(func(s *restoreState) { s.Phase = "done"; s.Seq = res.Seq; s.When = when; s.Name = desc; s.Ended = time.Now() })
		steps = append(steps, flowStepResult{Step: flowPhaseRestore, OK: true, Code: res.Seq, Note: when, Took: int(time.Since(t0).Seconds())})
		logEv("repair-flow-restore", map[string]any{"seq": res.Seq, "when": when})
	}

	// ٢) sfc — محلي، من غير نت.
	stepStart(flowPhaseSFC)
	t1 := time.Now()
	code, out, why := runDismStepFn(dismStepSFC)
	if why != "" {
		steps = append(steps, flowStepResult{Step: flowPhaseSFC, OK: false, Code: code, Why: why, Took: int(time.Since(t1).Seconds())})
		fail(flowPhaseSFC, why, code)
		return
	}
	verdict := sfcVerdict(lastN(out, 400))
	steps = append(steps, flowStepResult{Step: flowPhaseSFC, OK: true, Code: code, Verdict: verdict, Took: int(time.Since(t1).Seconds())})
	logEv("repair-flow-sfc", map[string]any{"code": code, "verdict": verdict, "took": int(time.Since(t1).Seconds())})

	// ٣) restorehealth — محتاج نت، والفحص قبل ما يبدأ.
	stepStart(flowPhaseHeal)
	if why := dismNetGate(dismStepHeal); why != "" {
		steps = append(steps, flowStepResult{Step: flowPhaseHeal, OK: false, Why: why, Took: 0})
		fail(flowPhaseHeal, why, -1)
		return
	}
	t2 := time.Now()
	code2, out2, why2 := runDismStepFn(dismStepHeal)
	if why2 != "" {
		steps = append(steps, flowStepResult{Step: flowPhaseHeal, OK: false, Code: code2, Why: why2, Took: int(time.Since(t2).Seconds())})
		fail(flowPhaseHeal, why2, code2)
		return
	}
	steps = append(steps, flowStepResult{Step: flowPhaseHeal, OK: true, Code: code2, Took: int(time.Since(t2).Seconds())})
	logEv("repair-flow-heal", map[string]any{"code": code2, "took": int(time.Since(t2).Seconds())})
	_ = lastN(out2, 0)

	flowSet(func(s *flowState) {
		s.Phase = "done"
		s.Step = flowPhaseHeal
		s.Ended = time.Now()
		s.Steps = append([]flowStepResult{}, steps...)
	})
	sum["ok"] = true
	sum["steps"] = steps
	sum["took"] = int(time.Since(started).Seconds())
	logEv("repair-flow-done", map[string]any{"took": int(time.Since(started).Seconds())})
	if c != nil {
		publishResult(c, sum, true, "")
	}
}
