package main

// 1.4.48: إصلاح مكوّنات ويندوز — خطوتين منفصلتين، كل واحدة بكارت موافقة:
//   ١) sfc /scannow              — محلي، مابيحتاجش نت.
//   ٢) dism /online /cleanup-image /restorehealth — بيسحب من Windows Update، محتاج نت.
//
// القواعد: فحص النت قبل dism (مش بعده بعد ربع ساعة)، مفيش ريستارت تلقائي،
// والنتيجة بكودها وسببه العربي. مفيش أي حذف ولا تغيير إعدادات هنا.

import (
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	dismStepSFC   = "sfc"
	dismStepHeal  = "restorehealth"
	dismNetHost   = "download.windowsupdate.com:443"
	dismSfcMax    = 3 * time.Hour
	dismHealMax   = 3 * time.Hour
)

// dismRepairArg: الخطوة من نص الأمر — step=sfc أو step=restorehealth.
func dismRepairArg(arg string) (string, error) {
	s := strings.TrimSpace(strings.ToLower(arg))
	s = strings.TrimPrefix(s, "step=")
	s = strings.TrimSpace(s)
	switch s {
	case dismStepSFC, dismStepHeal:
		return s, nil
	}
	return "", errors.New("الخطوة لازم تكون sfc أو restorehealth — زي step=sfc")
}

func dismStepTitle(step string) string {
	if step == dismStepSFC {
		return "فحص وإصلاح ملفات النظام (sfc /scannow)"
	}
	return "إصلاح مخزن مكوّنات ويندوز (dism /online /cleanup-image /restorehealth)"
}

// dismStepNeedsNet: الخطوة محتاجة نت؟ الخطوة التانية بس.
func dismStepNeedsNet(step string) bool { return step == dismStepHeal }

// dismNetGate: سبب عربي للوقوف لو الخطوة محتاجة نت ومفيش نت. فاضي = كمّل.
// الخطوة المحلية (sfc) مابتعتمدش على النت خالص، فالبوابة بتعديها على طول.
func dismNetGate(step string) string {
	if !dismStepNeedsNet(step) {
		return ""
	}
	if why := netProbe(dismNetHost, 6*time.Second); why != "" {
		return "مفيش اتصال بالإنترنت، و" + dismStepTitle(step) +
			" بيسحب ملفات الإصلاح من Windows Update. اتصل بالنت وجرّب تاني — مفيش أي حاجة اتغيّرت على الجهاز."
	}
	return ""
}

type dismState struct {
	Phase   string    `json:"phase"` // idle | running | done | failed
	Step    string    `json:"step"`
	Code    int       `json:"code"`
	Why     string    `json:"why"`
	Out     string    `json:"out"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended"`
}

var (
	dismMu  sync.Mutex
	dismCur = &dismState{Phase: "idle"}
	// netProbe قابل للاستبدال في الاختبار — نفس نمط opsExit.
	netProbe = probeNet
)

func dismSnapshot() dismState {
	dismMu.Lock()
	defer dismMu.Unlock()
	return *dismCur
}

func dismSet(f func(*dismState)) {
	dismMu.Lock()
	defer dismMu.Unlock()
	f(dismCur)
}

func dismRunning() bool { return dismSnapshot().Phase == "running" }

// dismLine: سطر عربي لحالة الإصلاح.
func dismLine() string {
	s := dismSnapshot()
	switch s.Phase {
	case "running":
		return dismStepTitle(s.Step) + " شغال…"
	case "done":
		return "خلص: " + dismStepTitle(s.Step) + " (كود " + itoa64(int64(s.Code)) + ")"
	case "failed":
		return "فشل: " + scrubOut(s.Why)
	}
	return "مفيش إصلاح مكوّنات اتعمل من البرنامج في الجلسة دي"
}

func dismProgressPayload() map[string]any {
	s := dismSnapshot()
	out := map[string]any{"ok": true, "phase": s.Phase, "step": s.Step,
		"code": s.Code, "running": s.Phase == "running", "line": dismLine()}
	if s.Why != "" {
		out["why"] = scrubOut(s.Why)
	}
	if !s.Started.IsZero() {
		out["started"] = s.Started.UTC().Format(time.RFC3339)
	}
	if !s.Ended.IsZero() {
		out["took"] = int(s.Ended.Sub(s.Started).Seconds())
	}
	return out
}

// dismRepairCmd: بدء خطوة إصلاح. بترد على طول والنتيجة بتتنشر لوحدها.
func dismRepairCmd(c *command, now time.Time) (map[string]any, error) {
	step, err := dismRepairArg(c.Arg)
	if err != nil {
		return map[string]any{"ok": false, "why": err.Error()}, nil
	}
	if dismRunning() {
		return map[string]any{"ok": false, "why": "فيه خطوة إصلاح شغالة بالفعل — استنى تخلص"}, nil
	}
	if lcuRunning() || restoreRunning() || restoreEnableSnapshot().Phase == "running" {
		return map[string]any{"ok": false, "why": "فيه مهمة تانية شغالة على الجهاز — الإصلاح بيتعمل لوحده"}, nil
	}
	dismSet(func(s *dismState) { *s = dismState{Phase: "running", Step: step, Started: now} })
	logEv("dism-repair-start", map[string]any{"step": step})
	go dismRepairWorker(c, step)
	return map[string]any{"ok": true, "started": true, "step": step}, nil
}

func dismRepairWorker(c *command, step string) {
	cycle := beginCycle("dism-repair", time.Now())
	sum := map[string]any{"step": step, "cycle": cycle}
	fail := func(why string, code int) {
		dismSet(func(s *dismState) { s.Phase = "failed"; s.Why = why; s.Code = code; s.Ended = time.Now() })
		setCyclePhase(cycle, stFailed, time.Now())
		// 1.4.56: الفشل بيتخزن كوحدة كاملة كمان — حكمه سببه ودليله.
		_ = saveResultUnit(resultUnit{Kind: "dism-repair", Cycle: cycle,
			Verdict: "فشل: " + scrubOut(why), Evidence: scrubOut(why), At: time.Now()})
		logEv("dism-repair-fail", map[string]any{"step": step, "why": why, "code": code})
		sum["ok"] = false
		sum["why"] = why
		sum["code"] = code
		if c != nil {
			publishResult(c, sum, false, why)
		}
	}
	// النت قبل dism، مش بعده: الفشل بياخد ربع ساعة عشان يبان، والفحص بياخد ثانية.
	if why := dismNetGate(step); why != "" {
		fail(why, 0)
		return
	}
	code, out, why := runDismStep(step)
	// 1.4.51: الحكم في آخر الناتج مش أوله (كان بيوصل «Beginning system scan»).
	out = lastN(scrubOut(out), 400)
	dismSet(func(s *dismState) { s.Out = out })
	if why != "" {
		fail(why, code)
		return
	}
	dismSet(func(s *dismState) {
		s.Phase = "done"
		s.Code = code
		s.Out = out
		s.Ended = time.Now()
	})
	sum["ok"] = true
	sum["code"] = code
	if out != "" {
		sum["out"] = out
	}
	verdict := ""
	if step == dismStepSFC {
		verdict = sfcVerdict(out)
		sum["verdict"] = verdict
	}
	if verdict == "" {
		verdict = "غير معروف"
	}
	// 1.4.56: الوحدة الكاملة — حكم + دليل (آخر الناتج) + وقت + إصدار القواعد.
	// الدليل فاضي = الوحدة مش مقبولة، والعرض بيقول «غير معروف» مش نجاح.
	if err := saveResultUnit(resultUnit{Kind: "dism-repair", Cycle: cycle,
		Verdict: verdict, Evidence: out, At: time.Now()}); err != nil {
		logEv("result-unit-save-fail", map[string]any{"why": firstN(err.Error(), 120)})
	}
	setCyclePhase(cycle, stMeasured, time.Now())
	ev := map[string]any{"step": step, "code": code, "cycle": cycle}
	if verdict != "" && verdict != "غير معروف" {
		// 1.4.56 (مراجعة QA): «خلص بكود 0» مش حكم. الحكم نفسه بيتكتب في
		// السجل، فاللي يقرا السجل بعد إعادة الفتح يعرف نتيجته.
		ev["verdict"] = verdict
	}
	logEv("dism-repair-done", ev)
	if c != nil {
		publishResult(c, sum, true, "")
	}
}

// sfcVerdict: قراءة نتيجة sfc من نصه. النص ممكن يكون عربي أو إنجليزي،
// ولو مش مفهوم بنقول «مش مقروء» مش «تم».
func sfcVerdict(out string) string {
	// النص ممكن يوصل UTF-16 من sfc — بنفك الترميز قبل أي مطابقة.
	out = decodeCmdOut(out)
	l := strings.ToLower(out)
	switch {
	case strings.Contains(l, "did not find any integrity violations"),
		strings.Contains(out, "لم يعثر على أي انتهاكات"):
		return "مفيش ملفات نظام تالفة"
	case strings.Contains(l, "successfully repaired"),
		strings.Contains(out, "تم إصلاحها بنجاح"):
		return "لقى ملفات تالفة وصلّحها"
	case strings.Contains(l, "unable to fix"),
		strings.Contains(out, "غير قادر على إصلاح"):
		return "لقى ملفات تالفة ومعرفش يصلّحها — الخطوة الجاية dism"
	}
	return "نتيجة sfc مش مقروءة من نصه"
}
