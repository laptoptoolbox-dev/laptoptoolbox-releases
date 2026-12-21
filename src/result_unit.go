package main

// 1.4.56 (مراجعة أنيسة): نتيجة الفحص بتتخزن كوحدة واحدة، وكل قرص بيتحفظ أول ما
// يجهز، وكل دورة فحص ليها معرّفها ووقتها.
//
// المشاكل اللي الكود ده بيسدّها:
//  ١) «خلص بكود 0» كان بيتعرض على إنه نجاح من غير حكم ولا دليل — والوحدة هنا
//     مرفوضة لو أي جزء منها ناقص، والبديل «غير معروف».
//  ٢) قراءة الأقراص كانت بتتحفظ في الآخر، فلو البرنامج اتقفل أو قرص علّق،
//     المقروء كان بيضيع. دلوقتي كل قرص بيتكتب على القرص أول ما يخلص.
//  ٣) «جاري» كانت بتفضل حالة معلّقة بعد الإغلاق. دلوقتي أي «جاري» عند الإقلاع
//     بتبقى «لم يكتمل» بسبب مكتوب.
//  ٤) فحص تلقائي ويدوي في نفس الوقت: نتيجة أقدم كانت بتلغي أحدث. كل دورة ليها
//     وقت بدايتها، والنتيجة الأقدم بتترفض.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// resultRulesVersion: إصدار قواعد الحكم. لو القواعد اتغيرت، الوحدات القديمة
// مابقتش تُقرأ على إنها حكم صالح.
const resultRulesVersion = 1

// حالات القياس — خمس حالات مختلفة، مش «مقروء/مش مقروء» بس.
const (
	stNotStarted = "لم يبدأ"
	stRunning    = "جاري"
	stMeasured   = "اتقاس"
	stFailed     = "فشل القياس"
	stIncomplete = "لم يكتمل"
)

// resultUnit: حكم + دليله + وقته + إصدار القواعد. مفيش حكم من غير دليل.
type resultUnit struct {
	Kind     string    `json:"kind"`
	Cycle    string    `json:"cycle"`
	Verdict  string    `json:"verdict"`
	Evidence string    `json:"evidence"`
	At       time.Time `json:"at"`
	Rules    int       `json:"rules"`
}

func resultUnitPath(kind string) string {
	return filepath.Join(dataDirPath(), "result-"+kind+".json")
}

// saveResultUnit: كتابة ذرّية — ملف مؤقت وبعده إعادة تسمية، فلو الكهربا قطعت
// في النص يفضل الملف القديم كامل ومفيش ملف نص-نص.
func saveResultUnit(u resultUnit) error {
	u.Rules = resultRulesVersion
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	p := resultUnitPath(u.Kind)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// loadResultUnit: الوحدة صالحة بس لو كاملة. أي نقص = غير معروف، مش نجاح.
func loadResultUnit(kind string) (resultUnit, bool) {
	b, err := os.ReadFile(resultUnitPath(kind))
	if err != nil {
		return resultUnit{}, false
	}
	var u resultUnit
	if err := json.Unmarshal(b, &u); err != nil {
		return resultUnit{}, false
	}
	if u.Kind == "" || u.Verdict == "" || u.Evidence == "" || u.At.IsZero() || u.Rules != resultRulesVersion {
		return resultUnit{}, false
	}
	return u, true
}

// resultUnitLine: سطر العرض. مفيش حكم = «غير معروف» بصراحة.
func resultUnitLine(kind, label string) string {
	u, ok := loadResultUnit(kind)
	if !ok {
		return label + ": غير معروف (السجل ناقص أو مقطوع)"
	}
	return label + " (" + u.At.Local().Format("2006-01-02 15:04") + "): " + u.Verdict
}

// ——— قراءة الأقراص: كل قرص بيتحفظ أول ما يجهز ———

type diskReadState struct {
	State string    `json:"state"`
	Free  int64     `json:"free"`
	Total int64     `json:"total"`
	At    time.Time `json:"at"`
}

type diskProgress struct {
	Cycle  string                   `json:"cycle"`
	At     time.Time                `json:"at"`
	Done   bool                     `json:"done"`
	Drives map[string]diskReadState `json:"drives"`
}

var diskProgMu sync.Mutex

func diskProgressPath() string { return filepath.Join(dataDirPath(), "disks-progress.json") }

func saveDiskProgress(p diskProgress) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	target := diskProgressPath()
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func loadDiskProgress() diskProgress {
	b, err := os.ReadFile(diskProgressPath())
	if err != nil {
		return diskProgress{Drives: map[string]diskReadState{}}
	}
	var p diskProgress
	if err := json.Unmarshal(b, &p); err != nil || p.Drives == nil {
		return diskProgress{Drives: map[string]diskReadState{}}
	}
	return p
}

// diskNote: تسجيل حالة قرص واحد فورًا على القرص.
func diskNote(letter, state string, free, total int64, now time.Time) {
	diskProgMu.Lock()
	defer diskProgMu.Unlock()
	p := loadDiskProgress()
	if p.Drives == nil {
		p.Drives = map[string]diskReadState{}
	}
	p.Drives[letter] = diskReadState{State: state, Free: free, Total: total, At: now}
	p.At = now
	if err := saveDiskProgress(p); err != nil {
		logEv("disk-progress-save-fail", map[string]any{"why": firstN(err.Error(), 120)})
	}
}

// diskProgressStart: بداية دورة قراءة أقراص جديدة.
func diskProgressStart(cycle string, now time.Time) {
	diskProgMu.Lock()
	defer diskProgMu.Unlock()
	_ = saveDiskProgress(diskProgress{Cycle: cycle, At: now, Drives: map[string]diskReadState{}})
}

// diskProgressDone: خلصت القراءة (كاملة أو بالميزانية).
func diskProgressDone(now time.Time) {
	diskProgMu.Lock()
	defer diskProgMu.Unlock()
	p := loadDiskProgress()
	p.Done = true
	p.At = now
	_ = saveDiskProgress(p)
}

// diskProgressOverall: «جزئية» لو أي حرف لسه ما اتقاسش أو فشل.
func diskProgressOverall(p diskProgress) string {
	if !p.Done {
		return "جزئية"
	}
	for _, st := range p.Drives {
		if st.State != stMeasured {
			return "جزئية"
		}
	}
	return "كاملة"
}

// settleDiskProgressOnBoot: أي «جاري» اتساب من تشغيل سابق بيبقى «لم يكتمل».
func settleDiskProgressOnBoot(now time.Time) int {
	diskProgMu.Lock()
	defer diskProgMu.Unlock()
	p := loadDiskProgress()
	n := 0
	for k, st := range p.Drives {
		if st.State == stRunning {
			st.State = stIncomplete
			st.At = now
			p.Drives[k] = st
			n++
		}
	}
	if n > 0 {
		p.Done = true
		p.At = now
		_ = saveDiskProgress(p)
		logEv("disk-progress-settled", map[string]any{"incomplete": n})
	}
	return n
}

// ——— دورات الفحص: كل دورة ليها وقتها، والأقدم مابيلغيش الأحدث ———

type cycleState struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	Phase   string    `json:"phase"`
	Started time.Time `json:"started"`
	Updated time.Time `json:"updated"`
}

var (
	cyclesMu   sync.Mutex
	cycleLog   = map[string]cycleState{}
	cycleOrder = []string{}
	// lastAccepted: وقت آخر نتيجة مقبولة لكل نوع — الأساس اللي بيترفض عليه الأقدم.
	lastAccepted = map[string]time.Time{}
)

func cyclesPath() string { return filepath.Join(dataDirPath(), "cycles.json") }

func saveCyclesLocked() {
	b, err := json.Marshal(cycleLog)
	if err != nil {
		return
	}
	target := cyclesPath()
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, target)
}

// beginCycle: دورة جديدة بوقتها هي — مش وقت الإقلاع.
func beginCycle(kind string, now time.Time) string {
	cyclesMu.Lock()
	defer cyclesMu.Unlock()
	id := kind + "-" + now.UTC().Format("20060102T150405.000000000")
	cycleLog[id] = cycleState{ID: id, Kind: kind, Phase: stRunning, Started: now, Updated: now}
	cycleOrder = append(cycleOrder, id)
	trimCyclesLocked()
	saveCyclesLocked()
	return id
}

func setCyclePhase(id, phase string, now time.Time) {
	cyclesMu.Lock()
	defer cyclesMu.Unlock()
	c, ok := cycleLog[id]
	if !ok {
		return
	}
	c.Phase = phase
	c.Updated = now
	cycleLog[id] = c
	saveCyclesLocked()
}

// maxCycles: سقف السجل — آخر ٥٠ دورة بس، عشان الملف مايكبرش بلا نهاية.
const maxCycles = 50

// trimCyclesLocked: بيقصّ الأقدم لما يعدّي السقف. لازم يتنده والقفل ممسوك.
func trimCyclesLocked() {
	for len(cycleOrder) > maxCycles {
		old := cycleOrder[0]
		cycleOrder = cycleOrder[1:]
		delete(cycleLog, old)
	}
}

func cancelCycle(id string, now time.Time) {
	setCyclePhase(id, stIncomplete, now)
}

func cyclesSnapshot() []cycleState {
	cyclesMu.Lock()
	defer cyclesMu.Unlock()
	out := make([]cycleState, 0, len(cycleLog))
	for _, id := range cycleOrder {
		if c, ok := cycleLog[id]; ok {
			out = append(out, c)
		}
	}
	return out
}

// settleCyclesOnBoot: أي «جاري» من تشغيل سابق بيبقى «لم يكتمل» بسبب.
func settleCyclesOnBoot(now time.Time) int {
	cyclesMu.Lock()
	defer cyclesMu.Unlock()
	// بنقرا الملف كمان، عشان تشغيل جديد يشوف دورات التشغيل اللي فات.
	if b, err := os.ReadFile(cyclesPath()); err == nil {
		var old map[string]cycleState
		if json.Unmarshal(b, &old) == nil {
			for id, c := range old {
				if _, seen := cycleLog[id]; !seen {
					cycleLog[id] = c
					cycleOrder = append(cycleOrder, id)
				}
			}
		}
	}
	n := 0
	for id, c := range cycleLog {
		if c.Phase == stRunning {
			c.Phase = stIncomplete
			c.Updated = now
			cycleLog[id] = c
			n++
		}
	}
	trimCyclesLocked()
	if n > 0 {
		saveCyclesLocked()
		logEv("cycles-settled", map[string]any{"incomplete": n})
	}
	return n
}

// acceptCycleResult: النتيجة بتتقبل بس لو دورتها مش أقدم من آخر نتيجة مقبولة.
// بيرجع false للأقدم — يعني مفيش نتيجة قديمة بتلغي أحدث.
func acceptCycleResult(kind, id string, now time.Time) bool {
	cyclesMu.Lock()
	defer cyclesMu.Unlock()
	c, ok := cycleLog[id]
	if !ok {
		return false
	}
	if c.Phase == stIncomplete || c.Phase == stFailed {
		return false
	}
	if prev, seen := lastAccepted[kind]; seen && c.Started.Before(prev) {
		return false
	}
	lastAccepted[kind] = c.Started
	return true
}

// maxDiskPartials: أقصى عدد رسائل جزئية للأمر الواحد (مراجعة QA الثانية).
const maxDiskPartials = 4

// diskNoteAll: كتابة كل الأقراص المقروءة مرة واحدة — مش ٢٦ كتابة ملف.
func diskNoteAll(drives []diskInfo, hung []string, now time.Time) {
	diskProgMu.Lock()
	defer diskProgMu.Unlock()
	p := loadDiskProgress()
	if p.Drives == nil {
		p.Drives = map[string]diskReadState{}
	}
	for _, d := range drives {
		p.Drives[d.Letter] = diskReadState{State: stMeasured, Free: d.Free, Total: d.Total, At: now}
	}
	for _, h := range hung {
		p.Drives[h] = diskReadState{State: stFailed, At: now}
	}
	p.At = now
	diskNoteWrites.Add(1)
	if err := saveDiskProgress(p); err != nil {
		logEv("disk-progress-save-fail", map[string]any{"why": firstN(err.Error(), 120)})
	}
}

// diskNoteWrites: عدّاد كتابات ملف تقدّم الأقراص — الاختبار بيتأكد إنها محدودة.
var diskNoteWrites atomic.Int64
