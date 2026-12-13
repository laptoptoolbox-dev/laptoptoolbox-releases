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
	r := cmdResult{Out: strings.TrimSpace(string(out)), Err: strings.TrimSpace(errBuf.String())}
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

// timeoutReason نص عربي موحّد لسبب التوقف.
func timeoutReason(timeout time.Duration) string {
	return "استغرق أكثر من " + itoa(int(timeout.Seconds())) + " ثانية فأُوقف"
}
