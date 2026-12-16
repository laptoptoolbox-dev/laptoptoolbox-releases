package main

// 1.3.19: النسخة المرفوعة بتاخد اللوحة دايمًا.
// كان العيب: لو النسخة القديمة ما ردّتش على طلب فتح اللوحة في ٣ ثواني (لأنها
// كانت مشغولة)، النسخة المرفوعة كانت تطلّع ديالوج «نسخة تانية ماسكة اللوحة»
// وتقفل. يعني المستخدم يرفع البرنامج ويقابله ديالوج بدل ما يشتغل.
// الترتيب الجديد: نطلب من القديمة تقفل بنفسها، نستنى ٥ ثواني، ولو ما قفلتش
// ننهيها، وبعدها نكمل. إحنا مش بنقفل.

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type takeOverEnv struct {
	Instance    func() *instInfo
	RequestExit func(port int, secret string) error
	TryLock     func() bool
	Terminate   func(pid int) error
	Alive       func(pid int) bool
	Sleep       func(time.Duration)
}

const takeOverWait = 5 * time.Second

// manualKillHint: آخر طريق لما البرنامج مش قادر يقفل النسخة القديمة بنفسه.
// من غير PID بنقول الأمر العام بس — مفيش سطر «اكتب:» وبعده فراغ.
func manualKillHint(pid int) string {
	m := "\n\nأمر الإغلاق اليدوي:\nافتح Run واكتب:\n"
	if pid > 0 {
		m += "taskkill /F /PID " + strconv.Itoa(pid) + "\nأو قفل كل نسخ البرنامج مرة واحدة:\n"
	}
	m += "taskkill /F /IM LaptopToolbox.exe\nوبعدها شغّل البرنامج تاني."
	return m
}

// takeOverRunning: (نجح، سبب الفشل).
func takeOverRunning(env takeOverEnv) (bool, string) {
	waitLock := func(d time.Duration) bool {
		deadline := time.Now().Add(d)
		for {
			if env.TryLock() {
				return true
			}
			if time.Now().After(deadline) {
				return false
			}
			env.Sleep(200 * time.Millisecond)
		}
	}
	in := env.Instance()
	if in == nil {
		if waitLock(takeOverWait) {
			return true, ""
		}
		return false, "مفيش ملف نسخة شغالة، ومقدرتش أحجز القفل"
	}
	exitErr := error(nil)
	if in.Port > 0 && in.Secret != "" {
		exitErr = env.RequestExit(in.Port, in.Secret)
	}
	if waitLock(takeOverWait) {
		return true, ""
	}
	if in.Pid > 0 && env.Terminate != nil {
		if err := env.Terminate(in.Pid); err != nil {
			return false, fmt.Sprintf("النسخة القديمة (رقم العملية %d) ما قفلتش لوحدها، ومقدرتش أنهيها: %v", in.Pid, err)
		}
		// 1.4.43: التأكد إن العملية قفلت فعلًا قبل ما نلمس أي ملف — مش بس القفل.
		if env.Alive != nil && !waitGone(env, in.Pid, takeOverWait) {
			return false, fmt.Sprintf("النسخة القديمة (رقم العملية %d) لسه شغالة بعد محاولة الإنهاء", in.Pid)
		}
		if waitLock(takeOverWait) {
			return true, ""
		}
		return false, fmt.Sprintf("قفلت النسخة القديمة (رقم العملية %d) بس القفل لسه ماسك", in.Pid)
	}
	why := ""
	if exitErr != nil {
		why = "، وطلب القفل رجع: " + exitErr.Error()
	}
	return false, fmt.Sprintf("النسخة القديمة (رقم العملية %d) ما قفلتش في ٥ ثواني%s", in.Pid, why)
}

// waitGone: بنستنى العملية تختفي من النظام لحد المهلة.
func waitGone(env takeOverEnv, pid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if !env.Alive(pid) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		env.Sleep(200 * time.Millisecond)
	}
}

// requestExitRunning: طلب خروج مهذّب للنسخة الشغالة، بنفس سر ملف النسخة.
func requestExitRunning(port int, secret string) error {
	c := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/exit", port), nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-LTB-Secret", secret)
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	if resp.StatusCode == http.StatusConflict {
		return fmt.Errorf("النسخة القديمة مشغولة (409)")
	}
	return fmt.Errorf("رمز %d", resp.StatusCode)
}

// takeOverFailedMsg: آخر رسالة قبل ما نقفل — بالعربي وبسبب واضح.
// جملة «شغّلت كمسؤول» بتظهر بس لما نكون مرفوعين فعلًا، والـPID بيتبعت
// عشان أمر الإغلاق يبقى محدد مش عام.
func takeOverFailedMsg(why string, pid int, elevated bool) string {
	m := "مقدرتش أستلم اللوحة من النسخة اللي شغالة."
	if elevated {
		m = "شغّلت البرنامج كمسؤول، بس مقدرتش أستلم اللوحة من النسخة اللي شغالة."
	}
	if strings.TrimSpace(why) != "" {
		m += "\n\nالسبب: " + why
	}
	m += manualKillHint(pid)
	return m
}
