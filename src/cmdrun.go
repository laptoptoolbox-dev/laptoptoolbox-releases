package main

// تشغيل أمر بمهلة، بطريقة آمنة للاختبار المتوازي (race detector).
//
// السبب: النسخة القديمة كانت بتشغّل الأمر في goroutine وتقتل العملية من
// الـgoroutine التانية. `os/exec` بيكتب `cmd.Process` جوه Start، فلو المهلة
// خلصت قبل ما Start يرجع، بيحصل تعارض بين الكتابة والقراءة (ظهر في CI على
// ويندوز: exec.go:709 = c.Process = os.StartProcess). الحل هنا إن القتل
// بيتعمل بالـcontext جوه os/exec نفسه، ومفيش أي لمس لـcmd.Process من برّه.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// cmdResult نتيجة تشغيل أمر.
type cmdResult struct {
	Out      string
	Err      string
	TimedOut bool
	Code     int
}

// runCmdTimeout بينفّذ الأمر وبيرجّع مخرجاته، وأقصى مدة انتظار.
// بعد ما ترجع الدالة، مفيش أي goroutine بتكتب في المخازن اللي جوّاها.
func runCmdTimeout(name string, args []string, env []string, timeout time.Duration) cmdResult {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	hideWindow(cmd)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	// لو العملية سابت عمليات فرعية ماسكة الأنابيب، منستناش للأبد.
	cmd.WaitDelay = 2 * time.Second
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	out, err := cmd.Output()
	// 1.4.51: أدوات ويندوز (sfc) بتكتب UTF-16، وقراءتها كنص عادي بتطلع حروف
	// مفكوكة بينها أصفار. بنفك الترميز هنا مرة واحدة، فاللي بيوصل للمستخدم
	// واللي بيتسجل في السجل يبقى نص مفهوم.
	r := cmdResult{Out: strings.TrimSpace(decodeCmdOut(string(out))), Err: strings.TrimSpace(decodeCmdOut(errBuf.String()))}
	if ctx.Err() == context.DeadlineExceeded {
		r.TimedOut = true
		return r
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		r.Code = ee.ExitCode()
	}
	return r
}

// decodeCmdOut: بيفك UTF-16LE لو النص فيه أصفار كتير (زي مخرج sfc)، وبيرجّع
// النص زي ما هو لو UTF-8 عادي. مش بنخمّن: بنقيس نسبة الأصفار.
func decodeCmdOut(s string) string {
	if len(s) < 8 {
		return s
	}
	nul := 0
	for i := 0; i < len(s); i++ {
		if s[i] == 0 {
			nul++
		}
	}
	if nul*4 < len(s) {
		return s
	}
	b := []byte(s)
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		b = b[2:]
	}
	runes := make([]rune, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		runes = append(runes, rune(uint16(b[i])|uint16(b[i+1])<<8))
	}
	return string(runes)
}

// timeoutReason نص عربي موحّد لسبب التوقف.
func timeoutReason(timeout time.Duration) string {
	return "استغرق أكثر من " + itoa(int(timeout.Seconds())) + " ثانية فأُوقف"
}
