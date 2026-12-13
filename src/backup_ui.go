package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// backup_ui: توصيل محرك النسخة الاحتياطية بالواجهة.
// المعاينة قراءة بس. التنفيذ بيكتب نسخة، وما بيمسحش أي حاجة.

var (
	bkMu      sync.Mutex
	bkLastRun *BackupReport
	// آخر نسخة متحققة في الذاكرة — منفصلة عن آخر محاولة. المحاولة الفاشلة
	// ممنوع تغيّرها، في نفس الجلسة زي بعد إعادة التشغيل.
	bkLastVerified *BackupReport
	bkVerifiedAt   time.Time
	bkRunning      bool
)

// recordBackupRun: نقطة واحدة بتمسك نتيجة أي تشغيل. الذاكرة والقرص بيتحدّثوا
// مع بعض، وسجل «المتحققة» بيتغيّر بس لما النسخة تتحقق فعلًا.
func recordBackupRun(rep *BackupReport, at time.Time) error {
	bkMu.Lock()
	bkLastRun = rep
	if rep != nil && rep.Verified {
		bkLastVerified = rep
		bkVerifiedAt = at
	}
	bkMu.Unlock()
	return saveBackupState(rep, at)
}

// backupHome: مجلد المستخدم.
func backupHome() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return ""
}

// systemLetter: قرص النظام اللي البرنامج شغال عليه.
func systemLetter() string {
	if v := strings.TrimSpace(os.Getenv("SystemDrive")); v != "" {
		return v
	}
	return "C:"
}

// backupEstimate: بيجمع حجم وعدد الملفات اللي هتتنسخ (قراءة بس، مفيش كتابة).
func backupEstimate(srcs []string) (int64, int) {
	var total int64
	n := 0
	for _, s := range srcs {
		_ = filepath.Walk(s, func(p string, info os.FileInfo, err error) error {
			if err != nil || info == nil {
				return nil
			}
			if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return nil
			}
			total += info.Size()
			n++
			return nil
		})
	}
	return total, n
}

// backupTargetWith: بيبني الخطة من المكان اللي اختاره المستخدم بنفسه.
// مفصولة عن الشبكة عشان تتختبر. بيرجع (رسالة منع أو فاضي، الخطة، وصف المكان).
// 1.3.49: مفيش أي اختيار تلقائي لقرص — المكان بييجي من المستخدم وحده.
func backupTargetWith(dst string, srcs []string, now time.Time) (string, *BackupPlan, string) {
	if len(srcs) == 0 {
		return "مفيش مجلدات معروفة تنسخ منها.", nil, ""
	}
	if why := backupDstProblem(dst, srcs); why != "" {
		return why, nil, ""
	}
	plan := planBackup(srcs, dst, now)
	if plan.Blocked != "" {
		return plan.Blocked, plan, ""
	}
	return "", plan, "المكان اللي اختارته إنت: " + dst
}

// backupPlanView: الشكل اللي بيوصل للواجهة.
func backupPlanView(plan *BackupPlan, chooseWhy, blocked string) map[string]any {
	v := map[string]any{"ok": blocked == "", "blocked": blocked, "why": chooseWhy}
	if plan == nil {
		return v
	}
	v["srcs"] = plan.Srcs
	v["dst"] = plan.Dst
	v["dstDir"] = plan.DstDir
	v["files"] = plan.Files
	v["bytes"] = plan.Bytes
	v["bytesText"] = humanBytes(plan.Bytes)
	v["needBytes"] = plan.NeedBytes
	v["needText"] = humanBytes(plan.NeedBytes)
	v["freeText"] = humanBytes(plan.FreeBytes)
	v["freeKnown"] = plan.FreeKnown
	v["missingSrcs"] = plan.MissingSrcs
	return v
}

// registerBackup: معاينة النسخة وتنفيذها من الواجهة.
func registerBackup(mux *http.ServeMux) {
	mux.HandleFunc("/api/backup/plan", guard(func(w http.ResponseWriter, r *http.Request) {
		srcs := defaultBackupSources(backupHome())
		dst := strings.TrimSpace(appCfg.BackupDst)
		blocked, plan, why := backupTargetWith(dst, srcs, time.Now())
		out := backupPlanView(plan, why, blocked)
		// 1.3.46: نفس السبب في الحقلين (blocked و why) عشان اللوحة تعرضه مهما
		// كان اسم الحقل اللي بتقراه.
		if blocked != "" {
			out["why"] = blocked
		}
		out["dst"] = dst
		js(w, out)
	}))

	// /api/backup/dest: المكان اللي المستخدم اختاره بنفسه. ده المصدر الوحيد
	// لأي مكان نسخة — مفيش قيمة افتراضية ومفيش استنتاج.
	mux.HandleFunc("/api/backup/dest", guard(func(w http.ResponseWriter, r *http.Request) {
		srcs := defaultBackupSources(backupHome())
		if r.Method == "POST" {
			var in struct {
				Dst string `json:"dst"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				js(w, map[string]any{"ok": false, "why": "الطلب مش مفهوم", "dst": strings.TrimSpace(appCfg.BackupDst)})
				return
			}
			dst := strings.TrimSpace(in.Dst)
			if why := backupDstProblem(dst, srcs); why != "" {
				js(w, map[string]any{"ok": false, "why": why, "dst": strings.TrimSpace(appCfg.BackupDst)})
				return
			}
			appCfg.BackupDst = dst
			saveConfig()
			// المسار نفسه مايتسجلش: السجل بيتقرا ويتشارك، والمسار بيانات شخصية.
			logEv("backup-dst-set", map[string]any{"ok": true})
			js(w, map[string]any{"ok": true, "dst": dst})
			return
		}
		dst := strings.TrimSpace(appCfg.BackupDst)
		js(w, map[string]any{"ok": true, "dst": dst, "why": backupDstProblem(dst, srcs)})
	}))

	mux.HandleFunc("/api/backup/run", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			js(w, map[string]any{"ok": false, "why": "الطلب لازم يكون إرسالًا (POST)"})
			return
		}
		bkMu.Lock()
		if bkRunning {
			bkMu.Unlock()
			js(w, map[string]any{"ok": false, "why": "فيه نسخة شغالة بالفعل"})
			return
		}
		bkRunning = true
		bkMu.Unlock()
		defer func() {
			bkMu.Lock()
			bkRunning = false
			bkMu.Unlock()
		}()

		srcs := defaultBackupSources(backupHome())
		blocked, plan, _ := backupTargetWith(strings.TrimSpace(appCfg.BackupDst), srcs, time.Now())
		if blocked != "" || plan == nil {
			js(w, map[string]any{"ok": false, "why": blocked})
			return
		}
		rep := runBackup(plan, time.Now())
		if err := recordBackupRun(rep, time.Now()); err != nil {
			logEv("backup-state-save", map[string]any{"err": err.Error()})
		}
		logEv("backup-run", map[string]any{"ok": rep.OK, "verified": rep.Verified, "files": rep.Files, "bytes": rep.Bytes})
		js(w, map[string]any{"ok": rep.OK, "report": rep, "dst": plan.Dst, "bytesText": humanBytes(rep.Bytes)})
	}))

	mux.HandleFunc("/api/backup/state", guard(func(w http.ResponseWriter, r *http.Request) {
		bkMu.Lock()
		rep := bkLastRun
		running := bkRunning
		bkMu.Unlock()
		var savedAt time.Time
		if rep == nil {
			// إعادة تشغيل البرنامج مش معناها إن النسخة اختفت.
			if saved, at, ok := loadBackupState(); ok {
				rep, savedAt = saved, at
			}
		}
		out := map[string]any{"running": running, "done": rep != nil}
		if !savedAt.IsZero() {
			out["savedAt"] = savedAt.Format("2006-01-02 15:04")
		}
		if rep != nil {
			out["verified"] = rep.Verified
			out["ok"] = rep.OK
			out["dstDir"] = rep.DstDir
			out["files"] = rep.Files
			out["bytesText"] = humanBytes(rep.Bytes)
			out["reason"] = rep.Reason
		}
		js(w, out)
	}))
}

// reasonTail: بيلزق سبب الفشل بعد النص العربي من غير ما يطول.
func reasonTail(why string) string {
	why = strings.TrimSpace(why)
	if why == "" {
		return ""
	}
	if len(why) > 120 {
		why = why[:120]
	}
	return " — " + why
}
