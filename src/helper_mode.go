package main

// وضع «جلسة المساعدة»: عملية مرفوعة واحدة بتحمل البنود اللي محتاجة مدير،
// واللوحة نفسها تفضل غير مرفوعة. الجلسة بتسمع على 127.0.0.1 بس، وبتقفل
// لوحدها بعد ١٠ دقايق من غير شغل أو بعد البند الوحيد، أو بأمر القفل من اللوحة.

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"time"
)

// helperFlag: الوسيط اللي بيشغّل الوضع ده. أي حاجة تانية = تشغيل عادي.
const helperFlag = "--helper-session"

// helperSingleFlag: جلسة اتفتحت مخصوص لبند واحد — تقفل بعد ما يخلص.
const helperSingleFlag = "--helper-single"

// helperSessionInfo: اللي بتكتبه الجلسة عشان اللوحة تعرف توصلها.
type helperSessionInfo struct {
	Port    int    `json:"port"`
	Token   string `json:"token"`
	PID     int    `json:"pid"`
	Started string `json:"started"`
	Idle    int    `json:"idleSec"`
}

func helperInfoPath() string { return filepath.Join(dataDirPath(), "helper-session.json") }

func writeHelperInfo(i helperSessionInfo) error {
	b, err := json.Marshal(i)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDirPath(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(helperInfoPath(), b, 0o600)
}

func readHelperInfo() (helperSessionInfo, bool) {
	b, err := os.ReadFile(helperInfoPath())
	if err != nil {
		return helperSessionInfo{}, false
	}
	var i helperSessionInfo
	if json.Unmarshal(b, &i) != nil || i.Port <= 0 || i.Token == "" {
		return helperSessionInfo{}, false
	}
	return i, true
}

func clearHelperInfo() { _ = os.Remove(helperInfoPath()) }

// helperRemoveThreatOnDevice: اللي الجلسة المرفوعة بتنفّذه على أمر موقّع بإزالة تهديد.
// بينادي نفس دالة الإزالة اللي بتقرا السجل بعد الأمر عشان النتيجة تبقى من
// الجهاز، مش من نجاح الأمر بس.
func helperRemoveThreatOnDevice(id int64) map[string]any {
	return removeThreatFromDevice(id, time.Now())
}

// runHelperSession: بتحط السيرفر، بتكتب ملف الجلسة، وبتقعد لحد ما تقفل.
// مفيش لوحة ومفيش متصفح ومفيش أي اتصال خارجي.
func runHelperSession(now time.Time) {
	key, ok := pendingKey()
	if !ok {
		logEv("helper-no-key", nil)
		return
	}
	sess, err := newHelperSession(now)
	if err != nil {
		logEv("helper-token-fail", nil)
		return
	}
	single := hasArg(helperSingleFlag)
	st := newHelperState(sess, single)
	closed := make(chan struct{})
	closeOnce := func() {
		select {
		case <-closed:
		default:
			close(closed)
		}
	}
	deps := helperDeps{
		Key: key,
		Now: time.Now,
		Run: startCleanJob,
		Job: jobSnapshot,
		Log: logEv,
		// 1.3.29: «امسحه» بيمشي على نفس الجلسة بأمر موقّع.
		RemoveThreat: helperRemoveThreatOnDevice,
		Close: func() {
			logEv("helper-close-requested", nil)
			closeOnce()
		},
	}
	h := helperHandler(st, deps)
	ln, addr, err := helperListen(h)
	if err != nil {
		logEv("helper-listen-fail", map[string]any{"err": err.Error()})
		return
	}
	port := ln.Addr().(*net.TCPAddr).Port
	info := helperSessionInfo{Port: port, Token: sess.Token, PID: os.Getpid(),
		Started: now.Format(time.RFC3339), Idle: int(helperIdle.Seconds())}
	if err := writeHelperInfo(info); err != nil {
		logEv("helper-info-write-fail", map[string]any{"err": err.Error()})
		ln.Close()
		return
	}
	logEv("helper-started", map[string]any{"port": port, "addr": addr, "single": single})
	tk := time.NewTicker(2 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-closed:
			clearHelperInfo()
			ln.Close()
			logEv("helper-exit", map[string]any{"why": "closed", "items": sess.Items})
			return
		case <-tk.C:
			if sess.Expired(time.Now(), single) {
				clearHelperInfo()
				ln.Close()
				logEv("helper-exit", map[string]any{"why": "idle-or-done", "items": sess.Items})
				return
			}
		}
	}
}

// hasArg: هل الوسيط موجود في سطر الأوامر؟
func hasArg(want string) bool {
	for _, a := range os.Args[1:] {
		if a == want {
			return true
		}
	}
	return false
}
