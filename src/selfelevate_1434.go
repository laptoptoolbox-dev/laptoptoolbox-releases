package main

import (
	"encoding/json"
	"os"
	"time"
)

// 1.4.34 (نسخة انتقالية): الغرض الوحيد منها إصلاح مسار التحديث نفسه.
//
// ليه: النسخ من 1.4.32 لـ1.4.33 مانيفستها requireAdministrator، والنسخة اللي
// عند المستخدم (1.4.31) غير مرفوعة، فالمساعد بتاعها بينادي على النسخة الجديدة
// بـCreateProcess عادي — وويندوز بيرفض ده على ملف requireAdministrator بخطأ 740،
// فالمساعد يحسب التحديث فاشل ويرجع النسخة القديمة.
//
// الحل هنا: مانيفست النسخة دي asInvoker عشان 1.4.31 يقدر يشغّلها، وأول ما تقوم
// بتعيد تشغيل نفسها مرفوعة مرة واحدة (runas)، والنسخة العادية بتخرج قبل ما تاخد
// القفل أو تفتح لوحة — فمفيش نسختين ومفيش إغلاق صامت. من هنا ورايح المساعد
// بيبقى مرفوع، فأي نسخة جاية بrequireAdministrator بتتثبّت عادي.

const elevatedAttemptFlag = "--elevated-attempt"

// maybeSelfElevate: true معناها «طلبت نسخة مرفوعة وخرجت» — اللي بعدها في main
// ممنوع يتنفّذ. false معناها كمّل عادي (إحنا مرفوعين أصلًا، أو المحاولة فشلت
// أو المستخدم رفض UAC، والبرنامج بيفضل شغال زي ما هو).
// shouldSelfElevate: القاعدة في مكان واحد عشان تتختبر من غير أي أثر جانبي.
func shouldSelfElevate(elevated, attempted bool) bool { return !elevated && !attempted }

func maybeSelfElevate() bool {
	if !shouldSelfElevate(isElevated(), hasArg(elevatedAttemptFlag)) {
		if !isElevated() {
			// جينا من محاولة رفع ولسه مش مرفوعين: مفيش محاولة تانية عشان ما
			// ندخلش في حلقة. بنكمل عادي، واللوحة بتقول للمستخدم السبب.
			logEv("self-elevate-declined", nil)
		}
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		logEv("self-elevate-noexe", map[string]any{"why": firstN(err.Error(), 200)})
		return false
	}
	args := append(append([]string{}, os.Args[1:]...), elevatedAttemptFlag)
	if err := relaunchElevated(exe, args); err != nil {
		// UAC اترفض أو ويندوز منع. البرنامج بيفضل شغال، والسبب بيتسجل.
		logEv("self-elevate-failed", map[string]any{"why": firstN(err.Error(), 200)})
		return false
	}
	logEv("self-elevate-spawned", nil)
	return true
}

// writeEarlyStartupMarker: علامة «النسخة الجديدة قامت» بتتكتب بدري، قبل أي
// إعادة تشغيل مرفوعة. ليه: النسخة القديمة (1.4.31) بتستنى العلامة دي ٣٠ ثانية
// وبعدها بترجع للنسخة القديمة؛ وإحنا بنقوم ونخرج على طول عشان نرفع نفسنا، فلو
// ما كتبناهاش بدري التحديث يتحسب فاشل والقديمة ترجع وهي شغالة.
func writeEarlyStartupMarker() {
	b, err := os.ReadFile(planPath())
	if err != nil {
		return
	}
	var pl updatePlan
	if json.Unmarshal(b, &pl) != nil {
		return
	}
	var m Manifest
	if json.Unmarshal(pl.Manifest, &m) != nil || m.Version != version {
		return
	}
	if err := os.MkdirAll(updateDir(), 0o700); err != nil {
		return
	}
	if err := os.WriteFile(markerPath(updateDir(), version), []byte(time.Now().UTC().Format(time.RFC3339)), 0o600); err != nil {
		return
	}
	logEv("startup-marker-early", map[string]any{"version": version})
}
