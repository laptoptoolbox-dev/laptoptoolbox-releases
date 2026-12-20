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

// backupRunning: فيه نسخة احتياطية شغالة دلوقتي؟ (بيستخدمه الخروج التلقائي)
func backupRunning() bool {
	bkMu.Lock()
	defer bkMu.Unlock()
	return bkRunning
}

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

// backupSourcesFn: المجلدات اللي بتتنسخ — بتتبدل في الاختبارات.
var backupSourcesFn = func() []string { return defaultBackupSources(backupHome()) }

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
	v["sameDisk"] = plan.SameDisk
	v["sameDiskKnown"] = plan.SameDiskKnown
	v["warn"] = backupSameDiskWarning(plan)
	return v
}

// backupSameDiskWarning: تحذير صريح في الواجهة. النسخة على نفس الهارد بتحمي من
// خطر الترقية، مش من عطل في الهارد. لو مش عارفين نفس الهارد ولا لأ، بنقولها.
func backupSameDiskWarning(plan *BackupPlan) string {
	if plan == nil {
		return ""
	}
	if !plan.SameDiskKnown {
		return "مكان النسخة على قرص مش مقروء: النسخة بتحمي من خطر الترقية، مش من عطل في الهارد."
	}
	if plan.SameDisk {
		return "مكان النسخة على نفس هارد الـC: النسخة بتحمي من خطر الترقية، مش من عطل في الهارد — لو الهارد باظ الاتنين بيروحوا."
	}
	return ""
}

// backupDestArg: مكان النسخة اللي جاي في أمر القناة — «dest=D:\Backups» أو
// مسار صريح لوحده. مفيش قيمة افتراضية ومفيش استنتاج.
func backupDestArg(arg string) string {
	s := strings.TrimSpace(arg)
	if k, v, ok := strings.Cut(s, "="); ok {
		if !strings.EqualFold(strings.TrimSpace(k), "dest") {
			return ""
		}
		return strings.TrimSpace(v)
	}
	return s
}

// ensureBackupDest: المكان اللي المستخدم حدده بالحرف هو اللي بيتعمل — مفيش أي
// مجلد تاني. لو المجلد نفسه مش موجود وحرفه (القرص) موجود، بنعمله هو بالظبط،
// لأنه هو المكان اللي ظاهر على كارت الموافقة اللي داس عليه.
func ensureBackupDest(dst string) string {
	dst = strings.TrimSpace(dst)
	if dst == "" {
		return ""
	}
	if st, err := os.Stat(dst); err == nil && st.IsDir() {
		return ""
	}
	vol := filepath.VolumeName(dst)
	if vol == "" {
		return "المكان لازم يكون مسارًا كاملًا، زي D:\\Backups."
	}
	root := vol + string(os.PathSeparator)
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return "القرص " + vol + " مش موجود على الجهاز."
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		logEv("backup-dest-create-fail", map[string]any{"err": err.Error()})
		return "مش قادر أعمل مجلد النسخة في المكان اللي اخترته."
	}
	logEv("backup-dest-created", map[string]any{"ok": true})
	return ""
}

// backupStartCmd: تنفيذ نسخة احتياطية من القناة. المكان بييجي من الأمر نفسه.
// النسخ بيكتب ملفات في مجلد جديد باسم فيه الوقت، ومابيمسحش ولا بيغيّر أي ملف.
func backupStartCmd(arg string, now time.Time) (map[string]any, error) {
	dst := backupDestArg(arg)
	if why := ensureBackupDest(dst); why != "" {
		return map[string]any{"ok": false, "why": why}, nil
	}
	srcs := backupSourcesFn()
	blocked, plan, _ := backupTargetWith(dst, srcs, now)
	if blocked != "" || plan == nil {
		return map[string]any{"ok": false, "why": blocked}, nil
	}
	bkMu.Lock()
	if bkRunning {
		bkMu.Unlock()
		return map[string]any{"ok": false, "why": "فيه نسخة شغالة بالفعل — استنى تخلص"}, nil
	}
	bkRunning = true
	bkMu.Unlock()
	defer func() {
		bkMu.Lock()
		bkRunning = false
		bkMu.Unlock()
	}()

	rep := runBackup(plan, now)
	if err := recordBackupRun(rep, now); err != nil {
		logEv("backup-state-save", map[string]any{"err": err.Error()})
	}
	logEv("backup-run", map[string]any{"ok": rep.OK, "verified": rep.Verified, "files": rep.Files, "bytes": rep.Bytes, "via": "channel"})
	out := map[string]any{
		"ok": rep.OK, "files": rep.Files, "bytes": rep.Bytes, "verified": rep.Verified,
		"sameDisk": plan.SameDisk, "sameDiskKnown": plan.SameDiskKnown,
		"took": int(rep.TookSeconds), "skipped": len(rep.Skipped), "failed": len(rep.Failed),
	}
	if rep.Reason != "" {
		out["why"] = scrubOut(rep.Reason)
	} else if !rep.OK {
		out["why"] = "النسخة ماخلصتش بنجاح، والسبب مش مسجّل"
	}
	return out, nil
}

// backupProgressPayload: نتيجة آخر نسخة احتياطية — من غير أي مسار.
func backupProgressPayload() map[string]any {
	bkMu.Lock()
	rep := bkLastRun
	running := bkRunning
	bkMu.Unlock()
	var savedAt time.Time
	if rep == nil {
		if saved, at, ok := loadBackupState(); ok {
			rep, savedAt = saved, at
		}
	}
	out := map[string]any{"ok": true, "running": running, "done": rep != nil}
	if !savedAt.IsZero() {
		out["at"] = savedAt.Format("2006-01-02 15:04")
	}
	if rep != nil {
		out["verified"] = rep.Verified
		out["backupOk"] = rep.OK
		out["files"] = rep.Files
		out["bytes"] = rep.Bytes
		out["skipped"] = len(rep.Skipped)
		if rep.Reason != "" {
			out["why"] = scrubOut(rep.Reason)
		}
	}
	return out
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
