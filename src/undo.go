package main

// كارت التراجع: كل بند سرعة اتنفّذ بيتسجل هنا بحالته القديمة، والمستخدم يقدر
// يرجّعه بضغطة من جوه البرنامج. التنظيف مابيدخلش هنا لأنه حذف نهائي فعلاً —
// وبنقول ده بصراحة بدل ما نوعد بتراجع مش موجود.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type undoEntry struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`            // speed | bgapps | fx
	Name   string    `json:"name"`            // اسم البرنامج أو عنوان الإصلاح
	Hive   string    `json:"hive"`            // HKCU
	BackTo string    `json:"back_to"`         // الحالة اللي نرجّعها: on/off (بند بدء التشغيل)
	Prior  string    `json:"prior,omitempty"` // حالة الإصلاح القديمة كـJSON، بترجع زي ما كانت
	At     time.Time `json:"at"`
	Done   bool      `json:"done"`
}

var (
	undoMu   sync.Mutex
	undoList []undoEntry
	// opsStartupSet: نقطة الاستبدال في الاختبار — التنفيذ الحقيقي هو startupSet.
	opsStartupSet = startupSet
)

func undoPath() string { return filepath.Join(dataDirPath(), "undo.json") }

func loadUndo() {
	b, err := os.ReadFile(undoPath())
	if err != nil {
		return
	}
	var rows []undoEntry
	if json.Unmarshal(b, &rows) != nil {
		return
	}
	undoMu.Lock()
	undoList = rows
	undoMu.Unlock()
}

func saveUndoLocked() {
	rows := undoList
	if len(rows) > 30 {
		rows = rows[len(rows)-30:]
	}
	if b, err := json.Marshal(rows); err == nil {
		tmp := undoPath() + ".tmp"
		if os.WriteFile(tmp, b, 0o600) == nil {
			os.Rename(tmp, undoPath())
		}
	}
}

// undoAddSpeed: بيتسجل بعد تعديل ناجح بس. الحالة اللي نرجّعها هي اللي كانت قبل التعديل.
func undoAddSpeed(name, hive, before string) string {
	back := "on"
	if before == "off" {
		back = "off"
	}
	undoMu.Lock()
	defer undoMu.Unlock()
	e := undoEntry{
		ID:   newTicket(), // معرّف عشوائي لمرة واحدة، مش مشتق من الاسم
		Kind: "speed", Name: name, Hive: hive, BackTo: back, At: time.Now(),
	}
	undoList = append(undoList, e)
	saveUndoLocked()
	return e.ID
}

// undoAddRepair: بيتسجل بعد تنفيذ إصلاح اتقرا من الجهاز. prior هي الحالة
// القديمة بالظبط (أو "absent" لو القيمة ما كانتش موجودة).
func undoAddRepair(id, prior string) string {
	title := id
	hive := "HKCU"
	if d, ok := repairByID(id); ok {
		title = d.Title
	}
	if d, ok := repair2ByID(id); ok {
		title = d.Title
		if d.Admin {
			hive = "HKLM"
		}
	}
	undoMu.Lock()
	defer undoMu.Unlock()
	e := undoEntry{
		ID: newTicket(), Kind: id, Name: title, Hive: hive, Prior: prior, At: time.Now(),
	}
	undoList = append(undoList, e)
	saveUndoLocked()
	return e.ID
}

func undoPending() []undoEntry {
	undoMu.Lock()
	defer undoMu.Unlock()
	out := []undoEntry{}
	for _, e := range undoList {
		if !e.Done {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// undoRun: بترجّع بند واحد لحالته القديمة. لازم موافقة صريحة، وبند واحد بس في المرة.
func undoRun(id string, confirmed bool) (undoEntry, error) {
	if !confirmed {
		return undoEntry{}, errUndoNoConfirm
	}
	undoMu.Lock()
	var e *undoEntry
	for i := range undoList {
		if undoList[i].ID == id && !undoList[i].Done {
			e = &undoList[i]
			break
		}
	}
	undoMu.Unlock()
	if e == nil {
		return undoEntry{}, errUndoNotFound
	}
	// كل نوع بيرجع بطريقته: بند بدء التشغيل باسمه، والإصلاحات بحالتها القديمة.
	var err error
	switch e.Kind {
	case "speed":
		err = opsStartupSet(e.Hive, e.Name, e.BackTo)
	case "bgapps", "fx":
		err = opsRepairRestore(e.Kind, e.Prior)
	case "hibernate", "powerplan", "menudelay", "taskbaranim":
		err = opsRepair2Restore(e.Kind, e.Prior)
	default:
		return undoEntry{}, errUndoKind
	}
	if err != nil {
		// البند بيفضل معلّق: تراجع فشل مش تراجع تم.
		return *e, err
	}
	undoMu.Lock()
	for i := range undoList {
		if undoList[i].ID == id {
			undoList[i].Done = true
		}
	}
	saveUndoLocked()
	undoMu.Unlock()
	logEv("undo-run", map[string]any{"id": id, "kind": e.Kind})
	return *e, nil
}

type undoErr string

func (e undoErr) Error() string { return string(e) }

const (
	errUndoNoConfirm undoErr = "التراجع محتاج موافقتك الصريحة على الشاشة"
	errUndoNotFound  undoErr = "البند مش موجود أو اترجع قبل كده"
	errUndoKind      undoErr = "النوع ده مالوش تراجع"
)

func registerUndo(mux *http.ServeMux) {
	mux.HandleFunc("/api/undo", guard(func(w http.ResponseWriter, r *http.Request) {
		rows := undoPending()
		out := []map[string]any{}
		for _, e := range rows {
			text := "إرجاع «" + e.Name + "» إلى حالة " + stateWord(e.BackTo)
			if e.Kind != "speed" {
				text = "إرجاع «" + e.Name + "» للحالة اللي كانت قبل التنفيذ"
			}
			out = append(out, map[string]any{
				"id": e.ID, "name": e.Name, "at": e.At.Format("2006-01-02 15:04"),
				"kind": e.Kind, "back_to": e.BackTo,
				"text": text,
			})
		}
		js(w, map[string]any{"items": out, "count": len(out)})
	}))
	mux.HandleFunc("/api/undo/run", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			ID        string
			Confirmed bool
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&in)
		e, err := undoRun(in.ID, in.Confirmed)
		if err != nil {
			js(w, map[string]any{"ok": false, "why": err.Error()})
			return
		}
		js(w, map[string]any{"ok": true, "name": e.Name, "back_to": e.BackTo})
	}))
}

func stateWord(s string) string {
	if s == "off" {
		return "الإيقاف"
	}
	return "التشغيل"
}

// undoSummaryLine: سطر واحد بيتقال للمستخدم بعد أي تعديل سرعة: إيه اللي يقدر يرجّعه.
func undoSummaryLine(n int) string {
	if n <= 0 {
		return ""
	}
	return "وفيه كارت تراجع في تاب «السجل» لكل بند اتعمل."
}
