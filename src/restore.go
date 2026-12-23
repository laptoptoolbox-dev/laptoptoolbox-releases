package main

// 1.4.41: نقطة استعادة نظام قبل أي تغيير على الجهاز.
//
// القاعدة: لو النقطة ماعملتش أو مش متأكد إنها اتعملت، مفيش أي خطوة بعدها.
// مفيش أي إعداد في ويندوز بيتغيّر عشان نكسر حد الـ٢٤ ساعة — لو ويندوز رفض
// إنه يعمل نقطة، بنقول السبب بالعربي وبنقف.
//
// الإنشاء والتحقق في restore_windows.go. هنا الحالة والأوامر والنص العربي.

import (
	"strings"
	"sync"
	"time"
)

// restoreCreateTimeout: أقصى وقت لإنشاء نقطة استعادة. 1.4.52: ١٥ دقيقة بدل ٥،
// لأن ٥ كانت بتقطع الإنشاء على جهاز بطيء فعلًا (17 ديسمبر، جهاز المستخدم).
const restoreCreateTimeout = 15 * time.Minute

// restoreResult: اللي رجع من ويندوز بعد ما النقطة اتعملت واتأكدنا منها.
type restoreResult struct {
	Seq     int
	Created string
}

type restoreState struct {
	Phase   string    `json:"phase"` // idle | creating | done | failed
	Name    string    `json:"name"`
	When    string    `json:"when"`
	Seq     int       `json:"seq"`
	Why     string    `json:"why"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended"`
}

var (
	restoreMu  sync.Mutex
	restoreCur = &restoreState{Phase: "idle"}
)

func restoreSnapshot() restoreState {
	restoreMu.Lock()
	defer restoreMu.Unlock()
	return *restoreCur
}

func restoreSet(f func(*restoreState)) {
	restoreMu.Lock()
	defer restoreMu.Unlock()
	f(restoreCur)
}

func restoreRunning() bool { return restoreSnapshot().Phase == "creating" }

// restoreDesc: اسم النقطة. فيه النسخة والوقت عشان تتميّز في System Restore
// وتتلاقى بالاسم بعد الإنشاء.
func restoreDesc(now time.Time) string {
	return "LaptopToolbox " + version + " — " + now.Format("2006-01-02 15:04")
}

// restorePointCmd: بدء نقطة استعادة. بترد على طول، والشغل بيكمل في الخلفية
// (ممكن تاخد دقيقة على قرص بطيء)، والنتيجة بتتنشر لوحدها.
func restorePointCmd(c *command, now time.Time) (map[string]any, error) {
	if restoreRunning() {
		return map[string]any{"ok": false, "why": "فيه نقطة استعادة بتتعمل بالفعل — استنى تخلص"}, nil
	}
	if lcuRunning() {
		return map[string]any{"ok": false, "why": "فيه تحديث ويندوز شغال — نقطة الاستعادة بتتعمل قبله مش في نصه"}, nil
	}
	desc := restoreDesc(now)
	restoreSet(func(s *restoreState) { *s = restoreState{Phase: "creating", Name: desc, Started: now} })
	logEv("restore-start", map[string]any{"name": desc})
	go restoreWorker(c, desc, now)
	return map[string]any{"ok": true, "started": true, "name": desc}, nil
}

func restoreWorker(c *command, desc string, started time.Time) {
	sum := map[string]any{"name": desc}
	fail := func(why string) {
		restoreSet(func(s *restoreState) { s.Phase = "failed"; s.Why = why; s.Ended = time.Now() })
		logEv("restore-fail", map[string]any{"why": why})
		sum["ok"] = false
		sum["why"] = why
		if c != nil {
			publishResult(c, sum, false, why)
		}
	}
	res, err := createRestorePointFn(desc, started)
	if err != nil {
		fail(err.Error())
		return
	}
	when := strings.TrimSpace(res.Created)
	if when == "" {
		when = time.Now().Format("2006-01-02 15:04")
	}
	restoreSet(func(s *restoreState) {
		s.Phase = "done"
		s.Seq = res.Seq
		s.When = when
		s.Ended = time.Now()
	})
	sum["ok"] = true
	sum["seq"] = res.Seq
	sum["when"] = when
	// 1.4.51: الدليل على القرص مع وقت تشغيل الويندوز، عشان قفل البرنامج
	// وفتحه ميبطّلش الشرط، وإعادة تشغيل الويندوز تبطّله.
	if err := saveRestoreRecord(res.Seq, when, desc); err != nil {
		logEv("restore-record-fail", map[string]any{"err": err.Error()})
		sum["record"] = false
	} else {
		sum["record"] = true
	}
	logEv("restore-done", map[string]any{"seq": res.Seq, "when": when})
	if c != nil {
		publishResult(c, sum, true, "")
	}
}

// restoreLine: سطر واحد عربي لحالة نقطة الاستعادة.
func restoreLine() string {
	s := restoreSnapshot()
	switch s.Phase {
	case "creating":
		return "نقطة الاستعادة بتتعمل…"
	case "done":
		return "نقطة الاستعادة اتعملت: " + s.Name + " — " + s.When
	case "failed":
		return "نقطة الاستعادة فشلت: " + scrubOut(s.Why)
	}
	return "مفيش نقطة استعادة اتعملت من البرنامج في الجلسة دي"
}

// restoreProgressPayload: الحالة للقناة والواجهة — من غير أي مسار.
func restoreProgressPayload() map[string]any {
	s := restoreSnapshot()
	out := map[string]any{
		"ok":      true,
		"phase":   s.Phase,
		"name":    s.Name,
		"when":    s.When,
		"seq":     s.Seq,
		"running": s.Phase == "creating",
		"line":    restoreLine(),
	}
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

// restoreWmiTime: وقت WMI/CIM الخام («20261216153000.000000+120») إلى
// «2026-12-16 15:30». أي شكل تاني بيرجع زي ما هو — مش بنخترع وقت.
func restoreWmiTime(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) < 14 {
		return s
	}
	for i := 0; i < 14; i++ {
		if s[i] < '0' || s[i] > '9' {
			return s
		}
	}
	return s[0:4] + "-" + s[4:6] + "-" + s[6:8] + " " + s[8:10] + ":" + s[10:12]
}

// wmiTimeLocal: وقت WMI/CIM الخام («20261216213200.000000+120») إلى وقت
// بالتوقيت المحلي للجهاز. أي شكل تاني بيرجع false — مش بنخترع وقت.
func wmiTimeLocal(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if len(s) < 14 {
		return time.Time{}, false
	}
	for i := 0; i < 14; i++ {
		if s[i] < '0' || s[i] > '9' {
			return time.Time{}, false
		}
	}
	t, err := time.ParseInLocation("20060102150405", s[:14], time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// restorePointFresh: النقطة دي حديثة كفاية تبقى طريق رجوع؟ (مش في المستقبل، ومش أقدم من maxAge)
func restorePointFresh(raw string, maxAge time.Duration, now time.Time) bool {
	t, ok := wmiTimeLocal(raw)
	if !ok {
		return false
	}
	age := now.Sub(t)
	if age < -time.Hour {
		return false
	}
	return age <= maxAge
}

// restoreWhyArabic: سبب رفض ويندوز لإنشاء النقطة، بالعربي.
func restoreWhyArabic(why string) string {
	w := strings.TrimSpace(why)
	switch {
	case w == "":
		return "ويندوز مارجّعش سبب لرفض نقطة الاستعادة"
	case strings.Contains(w, "__NOPOINT__"):
		return "ويندوز ماعملش نقطة استعادة جديدة: حماية النظام محدودة بمرة كل ٢٤ ساعة، أو مقفولة على القرص ده"
	case strings.Contains(strings.ToLower(w), "disabled"),
		strings.Contains(strings.ToLower(w), "system protection"),
		strings.Contains(strings.ToLower(w), "0x8007043c"),
		strings.Contains(strings.ToLower(w), "0x8004230c"):
		return "حماية النظام (System Protection) مقفولة على القرص، فنقطة الاستعادة مش ممكنة"
	case strings.Contains(strings.ToLower(w), "access is denied"),
		strings.Contains(strings.ToLower(w), "0x80070005"):
		return "ويندوز رفض إنشاء نقطة الاستعادة: الصلاحية مش كفاية"
	}
	return "ويندوز رفض إنشاء نقطة استعادة: " + scrubOut(w)
}
