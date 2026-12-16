package main

// نسخة واحدة بس من البرنامج: لو فيه نسخة شغالة، النسخة الجديدة بتطلب منها تفتح اللوحة
// بتوكن جديد وتخرج. كده لو المستخدم قفل تاب اللوحة، يقدر يرجّعها بتشغيل البرنامج تاني
// من غير Task Manager. الطلب بيروح على 127.0.0.1 بس، ومحمي بسر في ملف صلاحياته للمالك.

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	panelPort  int
	instNonce  string
	instSecret string
)

func instPath() string { return filepath.Join(dataDirPath(), "instance.json") }

type instInfo struct {
	Port     int    `json:"port"`
	Secret   string `json:"secret"`
	Pid      int    `json:"pid"`
	Nonce    string `json:"nonce"`
	Exe      string `json:"exe"`
	Elevated bool   `json:"elevated"`
}

func writeInstance(port int) {
	if instSecret == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err == nil {
			instSecret = fmt.Sprintf("%x", b)
		}
	}
	exe, _ := os.Executable()
	nb := make([]byte, 12)
	_, _ = rand.Read(nb)
	instNonce = fmt.Sprintf("%x", nb)
	b, err := json.Marshal(instInfo{Port: port, Secret: instSecret, Pid: os.Getpid(), Nonce: instNonce, Exe: exe, Elevated: isElevated()})
	if err != nil {
		return
	}
	tmp := instPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	os.Rename(tmp, instPath())
}

func readInstance() *instInfo {
	b, err := os.ReadFile(instPath())
	if err != nil {
		return nil
	}
	var in instInfo
	if json.Unmarshal(b, &in) != nil {
		return nil
	}
	return &in
}

func hasPortArg(args []string) bool {
	for _, a := range args {
		if a == "--port" {
			return true
		}
	}
	return false
}

// reopenRunningInstance: لو فيه نسخة شغالة، بنطلب منها تفتح اللوحة.
// ok=true يعني النسخة دي فتحت تابها. ver هي نسختها لو قالتها؛ فاضية معناها
// نسخة أقدم من اللي بتضيف الترقيم في الرد — وساعتها مالناش حق نسيب الجهاز لها في صمت.
func reopenRunningInstance() (ok bool, ver string, elevated bool) {
	in := readInstance()
	if in == nil || in.Port <= 0 || in.Secret == "" {
		return false, "", false
	}
	c := &http.Client{Timeout: 3 * time.Second}
	body := strings.NewReader(fmt.Sprintf(`{"secret":%q}`, in.Secret))
	resp, err := c.Post(fmt.Sprintf("http://127.0.0.1:%d/api/reopen", in.Port), "application/json", body)
	if err != nil {
		return false, "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, "", false
	}
	var r struct {
		Version  string
		Elevated bool
		Pid      int
		Exe      string
	}
	json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&r)
	if !responderMatches(*in, r.Pid, r.Exe, procAlive) {
		logEv("reopen-foreign-responder", map[string]any{"pid": r.Pid})
		return false, "", false // اللي رد مش نسختنا — نتعامل معاه كإن محدش رد
	}
	return true, strings.TrimSpace(r.Version), r.Elevated
}

// registerReopen: فتح اللوحة من جديد بتوكن جديد — من اللوحة نفسها (كوكي) أو من نسخة تانية (سر الملف).
// responderMatches: إثبات إن اللي رد على البورت هو نفس العملية اللي كتبت ملف
// النسخة الشغالة (pid موجود وحي، ومسار الملف التنفيذي مطابق).
func responderMatches(want instInfo, pid int, exe string, alive func(int) bool) bool {
	if pid <= 0 || pid != want.Pid || !alive(pid) {
		return false
	}
	if want.Exe != "" && exe != "" && !strings.EqualFold(filepath.Clean(exe), filepath.Clean(want.Exe)) {
		return false
	}
	return true
}

func registerQuit(mux *http.ServeMux) {
	mux.HandleFunc("/api/exit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || !isLoopback(r) || !panelHostAllowed(r.Host) {
			jerr(w, http.StatusForbidden, "الطلب مرفوض: مش من الجهاز نفسه")
			return
		}
		if !constantTimeEq(r.Header.Get("X-LTB-Secret"), instSecret) || instSecret == "" {
			jerr(w, http.StatusForbidden, "الطلب مرفوض: مش من الجهاز نفسه")
			return
		}
		// 1.4.43: الخروج مبقى بيتعقّد غير وقت التحديث نفسه — ده اللي كان بيسيب
		// نسخة معلقة في الخلفية وماسكة الملف.
		if updating.Load() {
			logEv("exit-refused-updating", nil)
			w.WriteHeader(http.StatusConflict)
			js(w, map[string]any{"ok": false, "why": "فيه تحديث جاري"})
			return
		}
		if busy, why := appBusy(); busy {
			logEv("exit-busy-but-leaving", map[string]any{"why": why})
		}
		exe, _ := os.Executable()
		logEv("exit-accepted", nil)
		js(w, map[string]any{"ok": true, "nonce": instNonce, "pid": os.Getpid(), "exe": exe})
		exitFn := exitByRequest
		go func() {
			time.Sleep(250 * time.Millisecond)
			exitFn()
		}()
	})
}

func registerReopen(mux *http.ServeMux) {
	mux.HandleFunc("/api/reopen", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || !isLoopback(r) {
			jerr(w, http.StatusForbidden, "الطلب مرفوض: مش من الجهاز نفسه")
			return
		}
		authed := false
		if c, err := r.Cookie("lc"); err == nil && c.Value == token {
			authed = true
		}
		if !authed {
			var in struct{ Secret string }
			json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&in)
			if in.Secret != "" && in.Secret == instSecret {
				authed = true
			}
		}
		if !authed {
			jerr(w, http.StatusForbidden, "الطلب مرفوض: مش من الجهاز نفسه")
			return
		}
		if !openPanel(fmt.Sprintf("http://127.0.0.1:%d/t/%s", panelPort, newTicket())) {
			logEv("panel-open-failed", map[string]any{"port": panelPort})
			js(w, map[string]any{"ok": false, "why": "مش قادر أفتح نافذة المتصفح", "port": panelPort})
			return
		}
		logEv("panel-reopen", nil)
		exe, _ := os.Executable()
		el, known, why := elevState()
		js(w, map[string]any{"ok": true, "version": version, "elevated": el,
			"elevKnown": known, "elevWhy": why, "pid": os.Getpid(), "exe": exe})
	})
}

// constantTimeEq: مقارنة ثابتة الزمن للسر.
func constantTimeEq(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

// appBusy: هل فيه شغل جوه البرنامج ما يصحش نقفل في نصه؟
func appBusy() (bool, string) {
	if updating.Load() {
		return true, "فيه تحديث جاري"
	}
	if remoteBusy() {
		return true, "فيه جلسة تحكم من الهاتف جارية"
	}
	if !cleanMu.TryLock() {
		return true, "فيه تنظيف شغال"
	}
	cleanMu.Unlock()
	return false, ""
}

// handoffOps: خطوات تسليم التحديث من النسخة المرفوعة للعادية.
type handoffOps struct {
	spawn     func() error
	release   func()
	closePort func()
	waitNew   func() bool
	reopen    func() error
	acquire   func()
}

// handoffUpdate: نفتح العادية، نحرر القفل ونقفل البورت، نستنى العادية ترد،
// وبعدها المرفوعة تخرج. لو ما ردّتش، المرفوعة ترجع تاخد القفل والبورت وتفضل
// شغالة — مفيش سيناريو جهاز من غير نسخة.
func handoffUpdate(o handoffOps) error {
	if err := o.spawn(); err != nil {
		return err
	}
	o.release()
	o.closePort()
	if o.waitNew() {
		return nil
	}
	if err := o.reopen(); err != nil {
		return errors.New("النسخة العادية ما فتحتش، ومقدرتش أرجع أفتح اللوحة: " + err.Error() + ". اعمل ريستارت للجهاز.")
	}
	o.acquire()
	return errors.New("النسخة العادية ما فتحتش في الوقت المتوقع، فرجعت أشتغل زي ما كنت. جرّب تاني، ولو ما فتحتش برضه اعمل ريستارت للجهاز.")
}

// waitForNormalInstance: بنستنى نسخة تانية (غير نسختنا) تكون حيّة وبتسمع فعلًا.
// البورت بناخده من ملف النسخة نفسها، مش من اللي إحنا قفلناه، عشان لو العادية
// قامت على بورت تاني ما نفضلش مستنيين على الفاضي.
func waitForNormalInstance(prevPid int, tries int, pause func()) bool {
	for i := 0; i < tries; i++ {
		if in := readInstance(); in != nil && in.Pid != prevPid && procAlive(in.Pid) && portAnswers(in.Port) {
			return true
		}
		pause()
	}
	return false
}

func portAnswers(port int) bool {
	if port <= 0 {
		return false
	}
	d := net.Dialer{Timeout: 700 * time.Millisecond}
	c, err := d.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// waitForInstanceFile: القفل ماسكاه نسخة والبورت لسه مش بيرد (لسه بتقوم).
// بنستنى ملف النسخة يظهر بدل ما نسلّم على أول محاولة.
func waitForInstanceFile(d time.Duration) *instInfo {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if in := readInstance(); in != nil && in.Pid > 0 && in.Pid != os.Getpid() && procAlive(in.Pid) {
			return in
		}
		time.Sleep(250 * time.Millisecond)
	}
	return nil
}

// waitForLock: بنحاول ناخد القفل لفترة قبل ما نستسلم.
func waitForLock(acquire func() bool, tries int, pause func()) bool {
	for i := 0; i < tries; i++ {
		if acquire() {
			return true
		}
		pause()
	}
	return false
}

// takeoverFlag: النسخة اللي فتحها زرار «اقفل وحدّث» لازم تستنى القفل يتحرر،
// مش تعمل زي أي نسخة عادية وتخرج.
const takeoverFlag = "--takeover-update"

func hasTakeoverFlag(args []string) bool {
	for _, a := range args {
		if a == takeoverFlag {
			return true
		}
	}
	return false
}

// exitNow: نقطة استبدال لـos.Exit عشان الاختبارات تقدر تقيس الخروج من غير ما تموت.
var exitNow = os.Exit

// exitFull: الخروج الكامل — القناة والمراقب والمستمع والقفل وملف النسخة،
// وبعدها العملية نفسها. مفيش نسخة تفضل في الخلفية.
func exitFull(reason string) {
	logEv("app-exit", map[string]any{"why": reason})
	rStop(reason)
	closePanelListener()
	releaseSingle()
	_ = os.Remove(instPath())
	exitNow(0)
}

// exitByRequest: الخروج الفعلي لطلب /api/exit. نقطة استبدال للاختبار.
var exitByRequest = func() {
	exitFull("exit-request")
}

var panelMu sync.Mutex
var panelLn net.Listener
var panelMux http.Handler

func setPanelListener(ln net.Listener) {
	panelMu.Lock()
	panelLn = ln
	panelMu.Unlock()
}

// closePanelListener: بنقفل السماع عشان العادية تلاقي البورت فاضي.
func closePanelListener() {
	panelMu.Lock()
	if panelLn != nil {
		panelLn.Close()
		panelLn = nil
	}
	panelMu.Unlock()
}

// reopenPanelListener: لو التسليم فشل، المرفوعة ترجع تسمع تاني.
func reopenPanelListener() error {
	panelMu.Lock()
	defer panelMu.Unlock()
	if panelLn != nil {
		return nil
	}
	ln, port, err := bindPanel(prefPort, true)
	if err != nil {
		return err
	}
	panelLn = ln
	panelPort = port
	go http.Serve(ln, recoverer(secHeaders(panelMux)))
	return nil
}

// startupLock: النسخة العادية بتاخد القفل فورًا. النسخة اللي فتحها زرار
// «اقفل وحدّث» (--takeover-update) هي اللي بتستنى المرفوعة تسلّم القفل،
// بدل ما تشوف القفل ماسكاه وتخرج في أقل من ثانية.
func startupLock(args []string, acquire func() bool, tries int, pause func()) bool {
	if acquire() {
		return true
	}
	if hasPortArg(args) || !hasTakeoverFlag(args) {
		return false
	}
	return waitForLock(acquire, tries, pause)
}

// bindLocalRetry: بعد ما ننهي النسخة القديمة، نظام التشغيل مش بيسيب البورت
// في نفس اللحظة. محاولة واحدة كانت بتخلّي البرنامج يطلع برسالة «برنامج تاني
// واخده» والبورت أصله لسه بيتحرر من العملية اللي إحنا قافلينها.
func bindLocalRetry(pref int, d time.Duration) (net.Listener, int, error) {
	deadline := time.Now().Add(d)
	for {
		ln, port, err := bindLocal(pref)
		if err == nil {
			return ln, port, nil
		}
		if !time.Now().Before(deadline) {
			return nil, 0, err
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// bindLocalFallback: آخر محاولة قبل ما نسيب الجهاز من غير لوحة خالص.
func bindLocalFallback(pref int, n int) (net.Listener, int, error) {
	var last error
	for p := pref + 1; p <= pref+n; p++ {
		ln, port, err := bindLocal(p)
		if err == nil {
			return ln, port, nil
		}
		last = err
	}
	if last == nil {
		last = fmt.Errorf("مفيش بورت فاضي")
	}
	return nil, 0, last
}

// bindPanel: البورت واحد وثابت. الاستثناء الوحيد: لو إحنا لسه قافلين نسخة
// كانت ماسكاه، بنستنى لحد ما يتحرر، ولو ما تحررش بنحاول على بورت قريب
// بدل ما نسيب المستخدم من غير لوحة.
func bindPanel(pref int, afterTakeover bool) (net.Listener, int, error) {
	ln, port, err := bindLocal(pref)
	if err == nil {
		return ln, port, nil
	}
	// 1.4.36: البورت المفضّل مش متاح — بناخد أول بورت فاضي من مدى معروف.
	// قبل كده كان البرنامج بيقف برسالة «البورت مشغول» لما برنامج تاني ياخد
	// 8099، وده اللي منع اللوحة إنها تفتح خالص على جهاز فيه 8099 محجوز.
	if afterTakeover {
		if ln, port, err = bindLocalRetry(pref, 3*time.Second); err == nil {
			return ln, port, nil
		}
	}
	// قبل ما ننزاح لبورت تاني: لو اللي ماسكه نسخة من برنامجنا (زي الحالة اللي
	// حصلت: العملية 13656 ماسكة 8099 ومش بترد على طلب الفتح)، بنقفلها وناخد
	// البورت. ولو برنامج تاني، البورت بتاعه وبناخد بورت فاضي.
	if portTakeover(pref, func(pid int) error { return killPIDFn(pid) }, portFree) {
		if ln, port, err2 := bindLocal(pref); err2 == nil {
			logEv("port-taken-over", map[string]any{"port": pref})
			return ln, port, nil
		}
	}
	if ln, port, err2 := bindLocalFallback(pref, 60); err2 == nil {
		logEv("port-fallback", map[string]any{"pref": pref, "port": port})
		return ln, port, nil
	}
	return nil, 0, err
}

// portTakeover: نقطة استبدال للاختبار — الاختبار بيمسك بورت بنفسه، وممنوع
// أي استيلاء يقتل عملية الاختبار.
var portTakeover = takeOverPortFromOurs

// noFreePortMsg: الحالة النادرة إن المدى كله مشغول. مش بنقول للمستخدم إن
// «البورت 8099 مشغول» لأن البورت بقى ديناميكي — بنقول الحقيقة.
func noFreePortMsg(pref int) string {
	return fmt.Sprintf("مش لاقي بورت فاضي على الجهاز (جرّبت من %d لـ%d).\n\n"+
		"ده معناه إن فيه برامج كتير واخدة البورتات المحلية. اعمل ريستارت للجهاز وشغّل LaptopToolbox تاني.", pref, pref+60)
}

// portBusyAfterTakeoverMsg: الرسالة الصادقة لما البورت يرفض بعد الاستيلاء.
// ممنوع نقول للمستخدم يقفل برنامج إحنا نفسنا قافلينه.
func portBusyAfterTakeoverMsg(port int, err error) string {
	return fmt.Sprintf("قفلت النسخة القديمة اللي كانت ماسكة اللوحة، وبعدها مقدرتش أحجز البورت %d (%v).\n\n"+
		"جرّب تشغّل LaptopToolbox تاني. لو ما فتحش، اعمل ريستارت للجهاز.", port, err)
}
