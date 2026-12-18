//go:build windows

package main

// 1.4.48: تنفيذ خطوة الإصلاح على ويندوز، وفحص النت.

import (
	"net"
	"strconv"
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
		// 1.4.53: سكوت المخرجات مش دليل توقف — النتيجة غير معروفة، مش فاشلة.
		return -1, r.Out, "الوقت المسموح خلص والنتيجة غير معروفة — العملية ممكن تكون لسه شغالة، مش هأفترض إنها فشلت"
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
