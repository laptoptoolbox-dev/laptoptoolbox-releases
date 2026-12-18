package main

// 1.3.53: سجل عمليات واحد. كل تنظيف وكل إصلاح بيتسجّل هنا بسطر واحد، عشان
// المستخدم يقدر يقرا بعدين: إيه اللي حصل على جهازه، إمتى، وكام مساحة اتحررت،
// وفيه تراجع ولا لأ.
//
// الخصوصية: مفيش مسار ومفيش اسم ملف ومفيش اسم برنامج في السطر — اسم البند
// العربي اللي المستخدم شايفه على الشاشة، وأرقام. السجل ملف في مجلد بيانات
// البرنامج، وبيتقرا من تاب السجل.

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type opEntry struct {
	At      string `json:"at"`
	Kind    string `json:"kind"` // clean | repair | startup
	Item    string `json:"item"`
	OK      bool   `json:"ok"`
	FreedMB int64  `json:"freed_mb,omitempty"`
	Deleted int    `json:"deleted,omitempty"`
	Failed  int    `json:"failed,omitempty"`
	UndoID  string `json:"undo_id,omitempty"`
}

const opsLogMax = 500

var opsLogMu sync.Mutex

func opsLogPath() string { return filepath.Join(dataDirPath(), "ops.jsonl") }

// appendOpsLog: بيضيف سطر، وبيقصّ الملف على آخر ٥٠٠ سطر عشان مايكبرش بلا حد.
func appendOpsLog(e opEntry) {
	if e.At == "" {
		e.At = time.Now().Format("2006-01-02 15:04")
	}
	opsLogMu.Lock()
	defer opsLogMu.Unlock()
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	f, err := os.OpenFile(opsLogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, werr := f.Write(append(b, '\n'))
	f.Close()
	if werr != nil {
		return
	}
	// القص: بس لما الملف يكبر عن الضعف، عشان مايتكتبش كل مرة.
	if st, err := os.Stat(opsLogPath()); err == nil && st.Size() > 512*1024 {
		lines := readOpsLog(opsLogMax)
		tmp := opsLogPath() + ".tmp"
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		w := bufio.NewWriter(out)
		for _, l := range lines {
			b, _ := json.Marshal(l)
			w.Write(append(b, '\n'))
		}
		w.Flush()
		out.Close()
		os.Rename(tmp, opsLogPath())
	}
}

// readOpsLog: آخر n سطر بالترتيب من الأحدث للأقدم.
func readOpsLog(n int) []opEntry {
	b, err := os.ReadFile(opsLogPath())
	if err != nil {
		return nil
	}
	all := []opEntry{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e opEntry
		if json.Unmarshal([]byte(line), &e) == nil {
			all = append(all, e)
		}
	}
	out := []opEntry{}
	for i := len(all) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, all[i])
	}
	return out
}

func registerOpsLog(mux *http.ServeMux) {
	mux.HandleFunc("/api/ops/log", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"ok": true, "items": readOpsLog(50)})
	}))
}
