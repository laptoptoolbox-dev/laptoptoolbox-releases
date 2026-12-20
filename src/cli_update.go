package main

// 1.4.66: تحديث كامل من سطر الأوامر — من غير لوحة ومن غير متصفح.
// نفس مسار التحديث الحقيقي: مانيفست موقّع ← تحقق ← تنزيل ← خطة ← مساعد ←
// استبدال ← إعادة تشغيل. الفلاج مابيأثرش على الفتح العادي للبرنامج.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	updateCLIFlag    = "--check-update"
	updateCLIYesFlag = "--yes"
)

// waitHelperStartOrOutcome: المساعد بيكتب إشارة البدء في أول سطر، بس على جهاز
// سريع ممكن يخلص وينضّف المجلد قبل ما نشوفها — فالحكم بالفشل لمجرد إن الإشارة
// مش موجودة كان بيطلع «المساعد ما قامش» والتحديث ناجح فعلًا. قبل الفشل بنبص على
// نتيجة مقيسة: نتيجة المساعد، أو علامة النسخة الجديدة.
func waitHelperStartOrOutcome(d time.Duration, ver string) bool {
	deadline := time.Now().Add(d)
	for {
		if _, err := os.Stat(helperBeatPath()); err == nil {
			return true
		}
		if res, ok := readResult(); ok && res.OK && res.Version == ver {
			return true
		}
		if _, err := os.Stat(markerPath(updateDir(), ver)); err == nil {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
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
	if err := verifyManifest(m, now, version); err != nil {
		if errors.Is(err, errNotNewer) {
			fmt.Printf("UPDATE-CLI up-to-date version=%s\n", version)
			return 0
		}
		fmt.Printf("UPDATE-CLI fail: المانيفست مرفوض: %s\n", err.Error())
		return 4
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
	if !waitHelperStartOrOutcome(stageBeatWait, m.Version) {
		fmt.Println("UPDATE-CLI fail: المساعد ما قامش في الوقت المتوقع")
		return 10
	}
	fmt.Printf("UPDATE-CLI installing version=%s\n", m.Version)
	return 0
}
