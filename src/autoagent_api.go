package main

// مسارات المساعد المستقل. الملف ده فيه net/http، وautoagent.go مافيهوش شبكة خالص.
// مفيش هنا أي مسار بينفّذ أكتر من بند واحد بموافقة صريحة على البند نفسه.

import (
	"encoding/json"
	"net/http"
	"time"
)

func agentStateReply(st agentState) map[string]any {
	return map[string]any{
		"ok":            true,
		"enabled":       appCfg.AutoAgentOn,
		"lastRun":       st.LastRun,
		"stop":          st.Stop,
		"reason":        st.Reason,
		"proposals":     st.Proposals,
		"count":         len(st.Proposals),
		"intervalHours": autoIntervalHours,
		"caps":          map[string]any{"itemMB": 500, "seconds": autoMaxSeconds},
		"note":          "المساعد المستقل بيشخّص ويقترح بس. مفيش حاجة بتتنفذ غير لما توافق على البند نفسه، وكل تنفيذ بيتسجل بالمساحة قبل وبعد.",
	}
}

func registerAutoAgent(mux *http.ServeMux) {
	mux.HandleFunc("/api/autoagent", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون GET")
			return
		}
		js(w, agentStateReply(readAutoState()))
	}))

	mux.HandleFunc("/api/autoagent/toggle", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			On bool `json:"on"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in); err != nil {
			jerr(w, http.StatusBadRequest, "الطلب غير مفهوم")
			return
		}
		appCfg.AutoAgentOn = in.On
		saveConfig()
		state := "مقفول"
		if in.On {
			state = "مفتوح"
		}
		logEv("autoagent-toggle", map[string]any{
			"msg": "المساعد المستقل بقى " + state + " بقرارك. وهو بيشخّص ويقترح بس، ومابينفّذش غير بموافقتك على البند.",
			"on":  in.On,
		})
		js(w, map[string]any{"ok": true, "enabled": appCfg.AutoAgentOn})
	}))

	mux.HandleFunc("/api/autoagent/run", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		st := autoRunNow(time.Now())
		js(w, agentStateReply(st))
	}))

	mux.HandleFunc("/api/autoagent/approve", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			ID        string `json:"id"`
			Confirmed bool   `json:"confirmed"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in); err != nil {
			jerr(w, http.StatusBadRequest, "الطلب غير مفهوم")
			return
		}
		res, err := autoAgentApprove(in.ID, in.Confirmed)
		if err != nil {
			js(w, map[string]any{"ok": false, "reason": err.Error()})
			return
		}
		js(w, res)
	}))

	mux.HandleFunc("/api/autoagent/reject", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in); err != nil {
			jerr(w, http.StatusBadRequest, "الطلب غير مفهوم")
			return
		}
		st := readAutoState()
		for i := range st.Proposals {
			if st.Proposals[i].ID == in.ID {
				st.Proposals[i].State = autoStateRefused
				st.Proposals[i].Why = "رفضته أنت"
			}
		}
		_ = writeAutoState(st)
		logEv("autoagent-reject", map[string]any{
			"msg":  "رفضت البند «" + in.ID + "» فمش هيتنفّذ.",
			"item": in.ID,
		})
		js(w, agentStateReply(st))
	}))
}
