package main

// المساعد المستقل: بيشخّص على الجهاز نفسه، من غير شبكة، وبيقترح بس.
//
// قواعد ثابتة في الملف ده:
//   - مفيش تنفيذ من غير موافقة المستخدم على البند نفسه في اللحظة. المسار الوحيد
//     اللي بينفّذ هو autoAgentApprove، وبيتطلب confirmed=true ومعرّف بند موجود.
//     التشخيص والدورة التلقائية مابينادوش autoApply خالص.
//   - مفيش أي اتصال بالشبكة هنا. اختبار TestAutoAgentNoNetwork بيفشل لو اتضاف.
//   - مقفول افتراضيًا (config.autoAgentOn = false).
//   - دورة كل ٦ ساعات، وبس لما الجهاز يكون سايب، والكهرباء موصولة أو البطارية كويسة.
//   - سقف ٥٠٠ ميجابايت للبند الواحد، وسقف ٦٠ ثانية للفحص، وبيتنازل بين البنود.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	autoIntervalHours = 6
	autoMaxItemBytes  = int64(500 << 20) // ٥٠٠ ميجابايت
	autoMaxSeconds    = 60
	autoIdleSeconds   = 120 // لازم يكون سايب الجهاز دقيقتين على الأقل
	autoMinBatteryPct = 30

	autoStateProposed = "مقترح"
	autoStateApproved = "معتمد"
	autoStateApplied  = "اتنفّذ"
	autoStateRefused  = "مرفوض"
)

// متغيّر عشان الاختبارات تصغّره؛ القيمة الإنتاجية ٥٠ مللي ثانية بين البند والتاني.
var autoYieldMillis = 50

// عدّاد للاختبارات: بيتزوّد جوه autoApply بس، فالاختبار يقدر يثبت إن
// التشخيص أو الدورة التلقائية مانادوش التنفيذ.
var autoApplyCalls int

// autoApplyHook: بديل التنفيذ في الاختبارات فقط.
var autoApplyHook func(autoProposal) (before, after int64, err error)

type autoProposal struct {
	ID     string `json:"id"`     // معرّف البند من القائمة الثابتة
	Kind   string `json:"kind"`   // تنظيف فقط حاليًا
	Title  string `json:"title"`  // اسم البند بعربي
	Found  string `json:"found"`  // اللي لقاه بالأرقام
	Change string `json:"change"` // هيتغيّر إيه بالظبط
	Gain   string `json:"gain"`   // المتوقع
	Bytes  int64  `json:"bytes"`
	State  string `json:"state"`
	At     string `json:"at,omitempty"`
	Why    string `json:"why,omitempty"` // سبب الرفض لو مرفوض
}

type agentState struct {
	LastRun   string         `json:"lastRun,omitempty"`
	Proposals []autoProposal `json:"proposals,omitempty"`
	Stop      string         `json:"stop,omitempty"`
	Reason    string         `json:"reason,omitempty"`
}

func agentStatePath() string { return filepath.Join(dataDirPath(), "autoagent.json") }

func readAutoState() agentState {
	var st agentState
	if b, err := os.ReadFile(agentStatePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func writeAutoState(st agentState) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(agentStatePath(), b, 0o600)
}

// autoDue: هل فاتت ٦ ساعات من آخر دورة؟
func autoDue(last string, now time.Time) bool {
	if strings.TrimSpace(last) == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, last)
	if err != nil {
		return true
	}
	return now.Sub(t) >= autoIntervalHours*time.Hour
}

// autoFitsCap: البند الواحد تحت السقف؟ (اللي فوق السقف مابيتقترحش خالص)
func autoFitsCap(p autoProposal) bool { return p.Bytes <= autoMaxItemBytes }

// autoCollect: قراءة فقط. بيقيس أحجام بنود التنظيف الثابتة، وبيبني اقتراحات.
// بيسيب الجهاز بين بند وبند، وبيقف عند السقف الزمني ويرجّع السبب نصًّا.
func autoCollect(deadline time.Time) ([]autoProposal, string) {
	if runtime.GOOS != "windows" {
		return nil, "الفحص المحلي بيشتغل على ويندوز فقط"
	}
	_, drive := sysVars()
	items := []cleanItem{}
	for _, it := range cleanItems() {
		root := it.Root
		if it.Special == "recycle" {
			root = drive + `\$Recycle.Bin`
		}
		if root == "" || !rootAllowed(root) {
			continue
		}
		items = append(items, it)
	}
	return autoCollectWith(items, deadline, func(root string, limit time.Duration) (int64, bool) {
		b, _, ok := dirSize(root, limit)
		return b, ok
	})
}

// autoCollectWith: نفس الحلقة بس بالبنود ودالة القياس من برّه، عشان تتختبر
// بالسقف الزمني والتنازل من غير ما تلمس القرص.
func autoCollectWith(items []cleanItem, deadline time.Time, size func(root string, limit time.Duration) (int64, bool)) ([]autoProposal, string) {
	out := []autoProposal{}
	for _, it := range items {
		if time.Now().After(deadline) {
			return out, "توقف عند السقف الزمني (" + autoNum(autoMaxSeconds) + " ثانية)"
		}
		root := it.Root
		if it.Special == "recycle" {
			_, drive := sysVars()
			root = drive + `\$Recycle.Bin`
		}
		left := time.Until(deadline)
		if left > 5*time.Second {
			left = 5 * time.Second
		}
		if left <= 0 {
			return out, "توقف عند السقف الزمني (" + autoNum(autoMaxSeconds) + " ثانية)"
		}
		b, ok := size(root, left)
		if !ok || b <= 0 {
			time.Sleep(time.Duration(autoYieldMillis) * time.Millisecond)
			continue
		}
		p := autoProposal{
			ID:     it.ID,
			Kind:   "تنظيف",
			Title:  it.Name,
			Found:  "الحجم المقيس: " + mbText(b) + " ميجابايت في «" + it.Name + "».",
			Change: "حذف الملفات المؤقتة الأقدم من يومين داخل «" + it.Name + "». الملفات الأحدث تُترك.",
			Gain:   "متوقع تحرير حتى " + mbText(b) + " ميجابايت من مساحة القرص.",
			Bytes:  b,
			State:  autoStateProposed,
			At:     time.Now().Format("2006-01-02 15:04"),
		}
		if it.Admin {
			p.Change += " البند ده بيطلب صلاحية مدير."
		}
		out = append(out, p)
		time.Sleep(time.Duration(autoYieldMillis) * time.Millisecond)
	}
	return out, ""
}

func autoNum(n int) string { return strconv.Itoa(n) }

func mbText(b int64) string {
	mb := float64(b) / (1 << 20)
	return ftoa(mb, 1)
}

// autoDeps: كل الحاجات اللي بتتعمل من بره، عشان الاختبارات تحط بدايل.
type autoDeps struct {
	Enabled  func() bool
	IdleSecs func() int
	OnAC     func() (bool, int, bool)
	Now      func() time.Time
	Collect  func(deadline time.Time) ([]autoProposal, string)
	Log      func(ev string, extra map[string]any)
}

func autoRealDeps() autoDeps {
	return autoDeps{
		Enabled:  func() bool { return appCfg.AutoAgentOn },
		IdleSecs: idleSeconds,
		OnAC:     onACPower,
		Now:      time.Now,
		Collect:  autoCollect,
		Log:      logEv,
	}
}

// autoAgentTick: الدورة التلقائية. بتشخّص وبتسجّل الاقتراحات، ومابنفّذش حاجة.
// بترجّع (اتعمل فحص؟، السبب النصّي).
func autoAgentTick(d autoDeps) (bool, string) {
	if d.Enabled == nil || !d.Enabled() {
		return false, "مقفول"
	}
	now := d.Now()
	st := readAutoState()
	if !autoDue(st.LastRun, now) {
		return false, "لسه مافاتش ٦ ساعات من آخر دورة"
	}
	if d.IdleSecs != nil && d.IdleSecs() < autoIdleSeconds {
		return false, "الجهاز مستخدم دلوقتي"
	}
	if d.OnAC != nil {
		onAC, pct, ok := d.OnAC()
		if ok && !onAC && pct < autoMinBatteryPct {
			return false, "الجهاز على البطارية ومحتاج شحن"
		}
	}

	props, stop := d.Collect(now.Add(autoMaxSeconds * time.Second))
	kept := []autoProposal{}
	for _, p := range props {
		if !autoFitsCap(p) {
			if d.Log != nil {
				d.Log("autoagent-over-cap", map[string]any{
					"msg":   "سبت بند «" + p.Title + "»: حجمه " + mbText(p.Bytes) + " ميجابايت، وأكبر من سقف ٥٠٠ ميجابايت.",
					"bytes": p.Bytes,
				})
			}
			continue
		}
		kept = append(kept, p)
	}
	st.Proposals = kept
	st.LastRun = now.Format(time.RFC3339)
	st.Stop = stop
	st.Reason = ""
	if err := writeAutoState(st); err != nil {
		if d.Log != nil {
			d.Log("autoagent-save-failed", map[string]any{"err": err.Error()})
		}
		return true, "الفحص عمل بس ماقدرتش أحفظ الاقتراحات: " + err.Error()
	}
	if d.Log != nil {
		extra := map[string]any{"count": len(kept), "stop": stop}
		extra["msg"] = "دورة تلقائية: لقيت " + autoNum(len(kept)) + " بندًا قابلًا للاقتراح." + autoStopText(stop)
		d.Log("autoagent-tick", extra)
	}
	return true, stop
}

func autoStopText(stop string) string {
	if strings.TrimSpace(stop) == "" {
		return ""
	}
	return " " + stop + "."
}

// autoRunNow: فحص بضغطة المستخدم. بيتخطى بوابة الوقت والبطارية (لأنه هو اللي طالب)،
// ومابنفّذش حاجة برضه.
func autoRunNow(now time.Time) agentState {
	st := readAutoState()
	props, stop := autoCollect(now.Add(autoMaxSeconds * time.Second))
	kept := []autoProposal{}
	for _, p := range props {
		if autoFitsCap(p) {
			kept = append(kept, p)
		} else {
			logEv("autoagent-over-cap", map[string]any{
				"msg":   "سبت بند «" + p.Title + "»: حجمه " + mbText(p.Bytes) + " ميجابايت، وأكبر من سقف ٥٠٠ ميجابايت.",
				"bytes": p.Bytes,
			})
		}
	}
	st.Proposals = kept
	st.LastRun = now.Format(time.RFC3339)
	st.Stop = stop
	if err := writeAutoState(st); err != nil {
		st.Reason = "الفحص عمل بس ماقدرتش أحفظ الاقتراحات: " + err.Error()
	}
	logEv("autoagent-manual", map[string]any{
		"msg":   "فحص بضغطة: " + autoNum(len(kept)) + " بندًا قابلًا للاقتراح." + autoStopText(stop),
		"count": len(kept),
	})
	return st
}

// autoApply: المسار الوحيد اللي بيغيّر حاجة على القرص. مابيتنادى إلا من autoAgentApprove.
func autoApply(p autoProposal) (before, after int64, err error) {
	autoApplyCalls++
	if autoApplyHook != nil {
		return autoApplyHook(p)
	}
	if runtime.GOOS != "windows" {
		return 0, 0, autoErr("التنفيذ بيشتغل على ويندوز فقط")
	}
	it, ok := findItem(p.ID)
	if !ok {
		return 0, 0, errAutoItemUnknown
	}
	_, drive := sysVars()
	before, _, _ = freeBytes(drive + `\`)
	if _, _, e := runItem(it); e != nil {
		return before, before, e
	}
	after, _, _ = freeBytes(drive + `\`)
	return before, after, nil
}

type autoErr string

func (e autoErr) Error() string { return string(e) }

const (
	errAutoItemUnknown = autoErr("البند مش من القائمة الثابتة")
	errAutoNoApproval  = autoErr("مفيش موافقة صريحة على البند ده")
	errAutoNeedAdmin   = autoErr("البند ده بيطلب صلاحية مدير، والبرنامج مش شغال كمسؤول")
)

// autoAgentApprove: بينفّذ بندًا واحدًا بعد موافقة صريحة على الشاشة.
func autoAgentApprove(id string, confirmed bool) (map[string]any, error) {
	if !confirmed {
		return nil, errAutoNoApproval
	}
	st := readAutoState()
	idx := -1
	for i := range st.Proposals {
		if st.Proposals[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, errAutoItemUnknown
	}
	p := st.Proposals[idx]
	it, ok := findItem(p.ID)
	if !ok {
		return nil, errAutoItemUnknown
	}
	if it.Admin && !isElevated() {
		return nil, errAutoNeedAdmin
	}
	st.Proposals[idx].State = autoStateApproved
	_ = writeAutoState(st)

	before, after, err := autoApply(p)
	now := time.Now().Format("2006-01-02 15:04")
	if err != nil {
		st.Proposals[idx].State = autoStateRefused
		st.Proposals[idx].Why = err.Error()
		_ = writeAutoState(st)
		logEv("autoagent-apply-failed", map[string]any{
			"msg":  "محاولة تنفيذ «" + p.Title + "» فشلت: " + err.Error() + ".",
			"item": p.ID,
		})
		return nil, err
	}
	st.Proposals[idx].State = autoStateApplied
	st.Proposals[idx].At = now
	_ = writeAutoState(st)
	gainMB := mbText(after - before)
	if after < before {
		gainMB = "0.0"
	}
	logEv("autoagent-apply", map[string]any{
		"msg":    "نفّذت «" + p.Title + "» بموافقتك: المساحة الحرة قبل " + mbText(before) + " ميجابايت، وبعد " + mbText(after) + " ميجابايت.",
		"item":   p.ID,
		"before": before,
		"after":  after,
	})
	return map[string]any{
		"ok": true, "item": p.ID, "title": p.Title,
		"before": before, "after": after, "gainMB": gainMB,
		"msg": "اتنفّذ «" + p.Title + "»: المساحة الحرة قبل " + mbText(before) + " ميجابايت، وبعد " + mbText(after) + " ميجابايت.",
	}, nil
}

