package main

// 1.4.41: نقطة الاستعادة وتشخيص التحديث من لوحة البرنامج نفسها.
//
// الضغط على الزرار في اللوحة هو الموافقة — مفيش تنفيذ من غير ضغطة.
// التشخيص قراءة فقط.

import (
	"net/http"
	"time"
)

func registerRestoreUI(mux *http.ServeMux) {
	mux.HandleFunc("/api/restore", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			out, err := restorePointCmd(nil, time.Now())
			if err != nil {
				jerr(w, http.StatusInternalServerError, err.Error())
				return
			}
			js(w, out)
			return
		}
		js(w, restoreProgressPayload())
	}))
	mux.HandleFunc("/api/wudiag", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, wudiagPayload())
	}))
}
