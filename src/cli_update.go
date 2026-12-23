package main

// 1.4.66: تحديث كامل من سطر الأوامر — من غير لوحة ومن غير متصفح.
// نفس مسار التحديث الحقيقي: مانيفست موقّع ← تحقق ← تنزيل ← خطة ← مساعد ←
// استبدال ← إعادة تشغيل. الفلاج مابيأثرش على الفتح العادي للبرنامج.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	updateCLIFlag    = "--check-update"
	updateCLIYesFlag = "--yes"
)

// helperOutcome: نتيجة انتظار المساعد. الحكم بيتاخد على دليل مقيس، مش على
// توقيت إشارة: على جهاز سريع المساعد بيخلص وينضّف المجلد قبل ما نشوف الإشارة،
// فالحكم بالفشل لمجرد غيابها كان بيطلع «المساعد ما قامش» والتحديث ناجح، وكان
// بيطلّع نفس الكلام لما المساعد يرجع النسخة القديمة فعلًا.
type helperOutcome int

const (
	helperRunning helperOutcome = iota // إشارة البدء ظهرت والتحديث ماشي
	helperDone                         // المساعد خلص ورجّع نجاح للنسخة الجديدة
	helperFailed                       // المساعد رجّع نتيجة فاشلة بسبب مقروء
	helperSilent                       // مفيش إشارة ومفيش نتيجة
)

// awaitHelper: أول فحص فورًا بعد الإطلاق (مش بعد أول فترة)، والنتيجة المقيسة
// بتتغلب على الإشارة، والفشل ما بيتقالش غير لما النتيجة تكون ناقصة فعلًا.
func awaitHelper(d time.Duration, ver string) (helperOutcome, updateResult) {
	deadline := time.Now().Add(d)
	for {
		if res, ok := readResult(); ok {
			if res.OK && res.Version == ver {
				return helperDone, res
			}
			return helperFailed, res
		}
		if _, err := os.Stat(helperBeatPath()); err == nil {
			return helperRunning, updateResult{}
		}
		if _, err := os.Stat(markerPath(updateDir(), ver)); err == nil {
			return helperDone, updateResult{OK: true, Version: ver}
		}
		if !time.Now().Before(deadline) {
			return helperSilent, updateResult{}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// cliManifestVerdict: يحوّل نتيجة التحقق من المانيفست لكود خروج وسطر واحد.
// -1 معناه «المانيفست سليم وأحدث، كمّل».
func cliManifestVerdict(err error) (int, string) {
	switch {
	case err == nil:
		return -1, ""
	case errors.Is(err, errNotNewer):
		return 0, fmt.Sprintf("UPDATE-CLI up-to-date version=%s", version)
	default:
		return 4, fmt.Sprintf("UPDATE-CLI fail: المانيفست مرفوض: %s", err.Error())
	}
}

// runUpdateCLI: بيرجّع كود خروج، وبيطبع سطور UPDATE-CLI عشان تتقرا من لوج.
func runUpdateCLI(now time.Time, install bool) int {
	u := updateManifestURL()
	if u == "" {
		fmt.Println("UPDATE-CLI fail: مفيش عنوان تحديث مضبوط")
		return 2
	}
	cur, err := os.Executable()
	if err != nil {
		fmt.Println("UPDATE-CLI fail: مش قادر أعرف مسار البرنامج")
		return 2
	}
	m, err := fetchManifest(u)
	if err != nil {
		fmt.Printf("UPDATE-CLI fail: المانيفست مش متاح: %s\n", err.Error())
		return 3
	}
	if code, line := cliManifestVerdict(verifyManifest(m, now, version)); code >= 0 {
		fmt.Println(line)
		return code
	}
	fmt.Printf("UPDATE-CLI found version=%s size=%d sha256=%s\n", m.Version, m.Size, m.SHA256)
	if !install {
		return 0
	}
	// التحديث بيستبدل ملف البرنامج — ممنوع وإحنا شغالين كنسخة بتخدم.
	if in := readInstance(); in != nil && !procGone(in.Pid) {
		fmt.Printf("UPDATE-CLI fail: البرنامج شغال (العملية %d)، اقفله الأول\n", in.Pid)
		return 5
	}
	if err := checkCurExe(cur); err != nil {
		fmt.Printf("UPDATE-CLI fail: %s\n", err.Error())
		return 6
	}
	newExe := filepath.Join(updateDir(), "LaptopToolbox-"+m.Version+".exe")
	if err := downloadUpdate(m, newExe); err != nil {
		fmt.Printf("UPDATE-CLI fail: التنزيل: %s\n", err.Error())
		return 7
	}
	if _, err := writePlan(m, newExe, cur); err != nil {
		fmt.Printf("UPDATE-CLI fail: تجهيز الخطة: %s\n", err.Error())
		return 8
	}
	_ = os.Remove(resultPath())
	_ = os.Remove(helperBeatPath())
	helper := stageHelperPath()
	if err := os.MkdirAll(stageDir(), 0o755); err != nil {
		fmt.Printf("UPDATE-CLI fail: مجلد المساعد: %s\n", err.Error())
		return 9
	}
	if err := copySelfVerified(cur, helper); err != nil {
		fmt.Printf("UPDATE-CLI fail: نسخ المساعد: %s\n", err.Error())
		return 9
	}
	if err := stagedHelperOK(helper, cur); err != nil {
		fmt.Printf("UPDATE-CLI fail: المساعد مش مطابق: %s\n", err.Error())
		return 9
	}
	if _, err := spawnDetached(helper, "--apply-update", cur); err != nil {
		fmt.Printf("UPDATE-CLI fail: تشغيل المساعد: %s\n", err.Error())
		return 9
	}
	switch out, res := awaitHelper(stageBeatWait, m.Version); out {
	case helperFailed:
		// المساعد قام ورجّع نتيجة — الفشل سببه مقروء ولازم يتقال، مش «ما قامش».
		why := strings.TrimSpace(res.Why)
		if why == "" {
			why = "المساعد ما كتبش السبب"
		}
		fmt.Printf("UPDATE-CLI fail: المساعد رجّع فشل: %s (version=%q state=%q)\n", why, res.Version, res.State)
		return 11
	case helperSilent:
		fmt.Println("UPDATE-CLI fail: المساعد ما قامش في الوقت المتوقع")
		return 10
	case helperDone:
		fmt.Printf("UPDATE-CLI installed version=%s\n", m.Version)
		return 0
	}
	fmt.Printf("UPDATE-CLI installing version=%s\n", m.Version)
	return 0
}
