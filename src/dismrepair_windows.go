//go:build windows

package main

// 1.4.48: تنفيذ خطوة الإصلاح على ويندوز، وفحص النت.

import (
	"net"
	"strconv"
	"strings"
	"time"
)

// probeNet: بيرجّع سبب عربي لو مفيش اتصال، وفاضي لو فيه. TCP خام، مش HTTP.
func probeNet(host string, timeout time.Duration) string {
	conn, err := net.DialTimeout("tcp", host, timeout)
	if err != nil {
		return "الاتصال فشل: " + firstN(err.Error(), 120)
	}
	conn.Close()
	return ""
}

// dismSfcArgs / dismHealArgs: أوامر الخطوتين بالحرف.
func dismSfcArgs() []string  { return []string{"/scannow"} }
func dismHealArgs() []string { return []string{"/online", "/cleanup-image", "/restorehealth"} }

// runDismStep: بينفّذ خطوة واحدة وبيرجّع كودها ونصها وسببه العربي.
func runDismStep(step string) (int, string, string) {
	if !isElevated() {
		return -1, "", "الإصلاح محتاج البرنامج يشتغل بصلاحية مسؤول"
	}
	var r cmdResult
	max := dismSfcMax
	if step == dismStepSFC {
		r = runCmdTimeout("sfc.exe", dismSfcArgs(), nil, max)
	} else {
		max = dismHealMax
		r = runCmdTimeout("dism.exe", dismHealArgs(), nil, max)
	}
	if r.TimedOut {
		return -1, r.Out, "خد وقت أطول من المسموح فوقفت — ومش متأكد إنه خلص"
	}
	if r.Code == 0 {
		return 0, r.Out, ""
	}
	why := "ويندوز رجّع كود " + strconv.Itoa(r.Code) + " (" + dismCodeArabic(r.Code) + ")"
	if r.Err != "" {
		why += ": " + firstN(scrubOut(r.Err), 160)
	}
	return r.Code, r.Out, why
}

// sfcVerdict: قراءة نتيجة sfc من نصه. النص ممكن يكون عربي أو إنجليزي،
// ولو مش مفهوم بنقول «مش مقروء» مش «تم».
func sfcVerdict(out string) string {
	l := strings.ToLower(out)
	switch {
	case strings.Contains(l, "did not find any integrity violations"),
		strings.Contains(out, "لم يعثر على أي انتهاكات"):
		return "مفيش ملفات نظام تالفة"
	case strings.Contains(l, "successfully repaired"),
		strings.Contains(out, "تم إصلاحها بنجاح"):
		return "لقى ملفات تالفة وصلّحها"
	case strings.Contains(l, "unable to fix"),
		strings.Contains(out, "غير قادر على إصلاح"):
		return "لقى ملفات تالفة ومعرفش يصلّحها — الخطوة الجاية dism"
	}
	return "نتيجة sfc مش مقروءة من نصه"
}
