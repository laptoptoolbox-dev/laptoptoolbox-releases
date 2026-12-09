package main

// سيرفر جلسة المساعدة: بيسمع على 127.0.0.1 بس، وبيرفض أي طلب من غير التوكن،
// وأي أمر مش موقّع أو قديم أو مكرر بيترفض قبل التنفيذ ويتسجل.
//
// اللوحة الأصلية (غير مرفوعة) هي اللي بتبعت الأوامر الموقّعة وتقرا التقدّم.
// الجلسة نفسها مش بتفتح متصفح ومش بتخدم اللوحة، ومابتكلمش أي شبكة خارجية.

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// helperDeps: اللي السيرفر محتاجه من البرنامج، عشان الاختبار يبدّله.
type helperDeps struct {
	Key []byte
	Now func() time.Time
	Run func(cleanItem) *cleanJob
	// RemoveThreat: إزالة تهديد برقمه — بتنفّذ في الجلسة المرفوعة بس.
	RemoveThreat func(int64) map[string]any
	Job          func() map[string]any
	Log          func(ev string, extra map[string]any)
	Close        func() // بتنفّذ القفل الفوري للجلسة
}

// helperState: حالة السيرفر المشتركة.
type helperState struct {
	mu     sync.Mutex
	sess   *helperSession
	single bool
	seen   map[string]bool
}

func newHelperState(sess *helperSession, single bool) *helperState {
	return &helperState{sess: sess, single: single, seen: map[string]bool{}}
}

// helperHandler: كل الطلبات بتتحقق من التوكن الأول، وبعدها بس بتتحقق من الأمر.
func helperHandler(st *helperState, d helperDeps) http.Handler {
	mux := http.NewServeMux()
	deny := func(w http.ResponseWriter, why string) {
		if d.Log != nil {
			d.Log("helper-deny", map[string]any{"why": why})
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "why": why})
	}
	guard := func(h func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// 127.0.0.1 بس — أي عنوان تاني بيترفض حتى لو وصل للسوكيت.
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil || (host != "127.0.0.1" && host != "::1") {
				deny(w, "الجلسة بتقبل طلبات من الجهاز نفسه بس")
				return
			}
			if !st.sess.tokenOK(strings.TrimSpace(r.Header.Get("X-LTB-Token"))) {
				deny(w, "توكن الجلسة غلط أو ناقص")
				return
			}
			now := d.Now()
			if st.sess.Expired(now, st.single) {
				deny(w, "الجلسة قفلت (خلص وقتها أو خلص البند)")
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/run", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			deny(w, "الطلب لازم يكون POST")
			return
		}
		var c helperCmd
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&c); err != nil {
			deny(w, "الأمر غير مفهوم")
			return
		}
		st.mu.Lock()
		seen := func(n string) bool { return st.seen[n] }
		err := verifyHelperCmd(d.Key, c, d.Now(), seen)
		if err == nil {
			st.seen[c.Nonce] = true
		}
		st.mu.Unlock()
		if err != nil {
			deny(w, err.Error())
			return
		}
		it, ok := findItem(c.Item)
		if !ok {
			// 1.3.29: نوع أمر تاني — إزالة تهديد برقمه. الرقم جزء من الأمر الموقّع.
			kind, tid, pok := parseHelperItem(c.Item)
			if !pok || kind != "threat" {
				deny(w, "البند مش معروف")
				return
			}
			if d.RemoveThreat == nil {
				deny(w, "إزالة التهديد مش متاحة في الجلسة دي")
				return
			}
			res := d.RemoveThreat(tid)
			st.sess.Touch(d.Now())
			if d.Log != nil {
				d.Log("helper-threat-remove", map[string]any{"threatId": tid, "ok": res["ok"]})
			}
			// الأمر اتنفّذ فعلًا، فالرد 200 — والنتيجة الحقيقية جوه result.
			js(w, map[string]any{"ok": true, "kind": "threat", "threatId": tid, "result": res})
			return
		}
		j := d.Run(it)
		st.sess.Touch(d.Now())
		if d.Log != nil {
			d.Log("helper-run", map[string]any{"item": it.ID, "id": j.ID})
		}
		js(w, map[string]any{"ok": true, "id": j.ID, "item": it.ID})
	}))
	mux.HandleFunc("/job", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, d.Job())
	}))
	mux.HandleFunc("/state", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"ok": true, "elevated": true,
			"remaining_sec": int(st.sess.Remaining(d.Now()).Seconds()), "items": st.sess.Items})
	}))
	mux.HandleFunc("/close", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			deny(w, "الطلب لازم يكون POST")
			return
		}
		js(w, map[string]any{"ok": true, "closing": true})
		if d.Close != nil {
			go d.Close()
		}
	}))
	return mux
}

// helperListen: بيسمع على 127.0.0.1 بس، وبيرجّع العنوان الفعلي (بورت عشوائي).
func helperListen(h http.Handler) (net.Listener, string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	go http.Serve(ln, recoverer(secHeaders(h)))
	return ln, ln.Addr().String(), nil
}
