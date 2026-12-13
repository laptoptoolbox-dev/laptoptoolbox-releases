package main

// تسليم التحديث من نسخة مرفوعة لنسخة عادية (1.4.7).
//
// العيب اللي اتصلح: زرار «اقفل وحدّث» كان بيفتح النسخة العادية عن طريق explorer
// وبيسلّمها القفل، لكن explorer مابيوصّلش علم --takeover-update، فالنسخة العادية
// كانت بتشوف المرفوعة لسه حيّة وتخرج برسالة «البرنامج شغال كمسؤول بالفعل».
//
// الحل: المرفوعة بتكتب علامة تسليم على القرص (رقم عمليتها ووقتها) قبل ما تفتح
// العادية، والعادية بتقرا العلامة وتستنى القفل يتحرر بدل ما تخرج.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// handoffFresh: علامة التسليم بتتحسب قديمة بعد المدة دي، عشان ما نستناش
// عملية ماتت من زمان.
const handoffFresh = 90 * time.Second

type handoffMark struct {
	Pid int    `json:"pid"`
	At  string `json:"at"`
}

func handoffPath() string { return filepath.Join(dataDirPath(), "handoff.json") }

func writeHandoff(pid int, now time.Time) error {
	b, err := json.Marshal(handoffMark{Pid: pid, At: now.UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	return os.WriteFile(handoffPath(), b, 0o600)
}

func readHandoff() *handoffMark {
	b, err := os.ReadFile(handoffPath())
	if err != nil {
		return nil
	}
	var m handoffMark
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return &m
}

func clearHandoff() { _ = os.Remove(handoffPath()) }

// handoffWaiting: فيه تسليم جاري؟ العلامة حديثة، وصاحبها لسه حيّ، وهو مش إحنا.
func handoffWaiting(now time.Time, self int) bool {
	m := readHandoff()
	if m == nil || m.Pid <= 0 || m.Pid == self {
		return false
	}
	at, err := time.Parse(time.RFC3339, m.At)
	if err != nil || now.Sub(at) > handoffFresh || now.Sub(at) < -time.Minute {
		return false
	}
	return procAlive(m.Pid)
}

// waitHandoffLock: بنستنى القفل يتحرر من النسخة اللي بتسلّم، بدل ما نطلع
// برسالة «البرنامج شغال كمسؤول». بيرجع true لو القفل بقى معانا.
func waitHandoffLock(now time.Time, self int, acquire func() bool, pause func()) bool {
	if !handoffWaiting(now, self) {
		return false
	}
	for i := 0; i < 40; i++ {
		if acquire() {
			clearHandoff()
			return true
		}
		if !handoffWaiting(time.Now(), self) {
			return false
		}
		pause()
	}
	return false
}
