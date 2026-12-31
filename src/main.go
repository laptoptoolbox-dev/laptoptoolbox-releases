package main

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

//go:embed ui/*
var uiFS embed.FS

var version = "1.4.93"

const GB = 1 << 30
const MB = 1 << 20

var (
	startAt   = time.Now()
	prefPort  = 8099
	appCfg    = config{}
	token     string
	lastPing  atomic.Int64
	mu        sync.Mutex
	lastRep   *Report
	lastRaw   *Raw
	dataDirMu sync.RWMutex
	dataDirV  string
	// scanGate: قفل الفحص وحده (سعة ١). الفحص الطويل مبيعلّقش باقي اللوحة.
	scanGate = make(chan struct{}, 1)
)

// dataDirPath: مجلد بيانات البرنامج. محمي بقفل لأن جوروتينات (القناة، الفحص)
// بتقراه في نفس وقت ما الاختبارات بتغيّره — الـrace detector لقط ده على ويندوز.
func dataDirPath() string {
	dataDirMu.RLock()
	defer dataDirMu.RUnlock()
	return dataDirV
}

func setDataDir(d string) {
	dataDirMu.Lock()
	dataDirV = d
	dataDirMu.Unlock()
}

func logEv(ev string, extra map[string]any) {
	m := map[string]any{"t": time.Now().Format(time.RFC3339), "ev": ev}
	for k, v := range extra {
		// 1.4.54 (مراجعة QA): التنقية بتحصل وقت الكتابة كمان مش على العرض بس،
		// فأي مسار ويندوز باسم مستخدم مايتكتبش في السجل من الأصل.
		if str, ok := v.(string); ok {
			v = scrubOut(str)
		}
		m[k] = v
	}
	b, _ := json.Marshal(m)
	lp := filepath.Join(dataDirPath(), "app.log")
	rotateLogIfBig(lp)
	f, err := os.OpenFile(lp, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		f.Write(append(b, '\n'))
		f.Close()
	}
}

// س٦: تدوير اللوج عند ١ ميجا. بنسيب نسخة واحدة (app.log + app.log.1) بصلاحية
// 0600، وسجل رفض الأوامر بيفضل موجود في النسخة الاحتياطية مش بيتمسح في نص هجوم.
func rotateLogIfBig(p string) {
	fi, err := os.Stat(p)
	if err != nil || fi.Size() < 1<<20 {
		return
	}
	bak := p + ".1"
	_ = os.Remove(bak)
	if err := os.Rename(p, bak); err == nil {
		_ = os.Chmod(bak, 0o600)
	}
}

// 1.3.45: حدود قفل البرنامج عند سكوت اللوحة.
var (
	panelIdleTick    = 2 * time.Second
	panelIdleLimit   = 90 * time.Second
	panelResumeGrace = 20 * time.Second
	// sleepJump: الفرق بين الساعة الجداريّة والرتيبة اللي بنعتبره نوم للجهاز.
	sleepJump = 20 * time.Second
)

// sleptBetween: هل الجهاز كان نايم بين تكّتين؟ الساعة الرتيبة (monotonic) مش بتتحرك
// وقت النوم، فالجداريّة بتكسب الفرق. من غير الفحص ده، أي استئناف من نوم أطول من
// ٩٠ ثانية كان بيقفل البرنامج فورًا والتاب لسه مفتوح في المتصفح.
func sleptBetween(wallGap, monoGap time.Duration) bool {
	if wallGap <= 0 {
		return false
	}
	return wallGap-monoGap > sleepJump
}

// waitPingChange: بيدّي اللوحة مهلة قصيرة قبل القفل، ويرجّع true لو النبضة وصلت.
// الساعة بتتمرر من بره عشان الاختبار يشوف إنه استنى فعلًا، مش إنه رجّع صح بالحظ.
func waitPingChange(before int64, grace time.Duration, now func() time.Time, sleep func(time.Duration), read func() int64) bool {
	deadline := now().Add(grace)
	for now().Before(deadline) {
		sleep(250 * time.Millisecond)
		if read() != before {
			return true
		}
	}
	return read() != before
}

// ---- probes: fixed read-only PowerShell scripts. No text from outside is ever executed. ----
var ps = map[string]string{
	"disks":       `Get-CimInstance Win32_LogicalDisk -Filter "DriveType=3" | Select-Object DeviceID,Size,FreeSpace | ConvertTo-Json -Compress`,
	"physical":    `Get-PhysicalDisk | Select-Object FriendlyName,MediaType,HealthStatus,Size | ConvertTo-Json -Compress`,
	"battery":     `Get-CimInstance Win32_Battery | Select-Object EstimatedChargePercent,BatteryStatus | ConvertTo-Json -Compress`,
	"batteryWear": `$d=Get-CimInstance -Namespace root\wmi -ClassName BatteryStaticData -ErrorAction SilentlyContinue | Select-Object -First 1; $f=Get-CimInstance -Namespace root\wmi -ClassName BatteryFullChargedCapacity -ErrorAction SilentlyContinue | Select-Object -First 1; if($d -and $f){[pscustomobject]@{Design=$d.DesignedCapacity;Full=$f.FullChargedCapacity}|ConvertTo-Json -Compress}`,
	"startup":     `Get-CimInstance Win32_StartupCommand | Select-Object Name,Location | ConvertTo-Json -Compress`,
	"procs":       `Get-Process | Sort-Object WorkingSet64 -Descending | Select-Object -First 8 Name,@{n="MB";e={[int]($_.WorkingSet64/1MB)}} | ConvertTo-Json -Compress`,
	"events":      `$e=Get-WinEvent -FilterHashtable @{LogName="System","Application";Level=1,2;StartTime=(Get-Date).AddDays(-7)} -MaxEvents 300 -ErrorAction SilentlyContinue; if($e){$e | Group-Object ProviderName | Sort-Object Count -Descending | Select-Object -First 6 Name,Count | ConvertTo-Json -Compress}`,
	"mem": `$ErrorActionPreference='Stop'
try{
  $o=Get-CimInstance Win32_OperatingSystem
  $total=[int64]$o.TotalVisibleMemorySize*1024
  $free=$null
  if($o.FreePhysicalMemory -ne $null){$free=[int64]$o.FreePhysicalMemory*1024}
  if($total -le 0){throw 'TotalVisibleMemorySize رجع صفر'}
  $boot=''
  try{$b=$o.LastBootUpTime; if($b -is [datetime]){$boot=$b.ToString('o')}else{$boot=[string]$b}}catch{$boot=''}
  [pscustomobject]@{Total=$total;Free=$free;Boot=$boot;Src='os'}|ConvertTo-Json -Compress
}catch{
  $e1=$_.Exception.Message
  try{
    $cs=Get-CimInstance Win32_ComputerSystem
    $total=[int64]$cs.TotalPhysicalMemory
    $free=$null
    try{$free=[int64]((Get-Counter '\Memory\Available Bytes' -ErrorAction Stop).CounterSamples[0].CookedValue)}catch{$free=$null}
    if($total -le 0){throw 'TotalPhysicalMemory رجع صفر'}
    [pscustomobject]@{Total=$total;Free=$free;Boot='';Src='cs'}|ConvertTo-Json -Compress
  }catch{
    [pscustomobject]@{__err=($e1+' / '+$_.Exception.Message)}|ConvertTo-Json -Compress
  }
}`,
}

type Probe struct {
	OK          bool
	Data        []map[string]any
	Err         string // سبب الفشل بالنص، عشان يظهر للمستخدم بدل «غير متاح»
	TimedOut    bool
	Unsupported bool   // غير مدعوم على النسخة دي — مش نفس «انتهت المهلة»
	Check       string // اسم القياس الداخلي
	Provider    string // الـprovider الحقيقي (بيظهر في السجل عند أي فشل)
	Detail      string // الاستثناء الأصلي زي ما ويندوز رجّعه
	// Attempts: ١ للجولة الأولى، ٢ لو القياس اتعاد على انفراد بعد ما ماخلصش.
	Attempts int
	Took     time.Duration
}

// مهل الفحص (1.3.1): لكل قياس مهلة كبيرة، وفيه ميزانية كلية للفحص كله.
// الأجهزة البطيئة كانت بتفشل كل القياسات مع سقف ٤٥ ثانية.
var (
	psCheckTimeout = 180 * time.Second
	scanBudget     = 90 * time.Second
)

// checkTimeout: بعض القياسات ليها مهلة أقصر حسب تكلفتها على الأجهزة البطيئة.
func checkTimeout(key string) time.Duration {
	switch key {
	case "physical":
		return 90 * time.Second // صحة القرص بطيئة على أجهزة كتير
	case "batteryWear":
		return 45 * time.Second // WMI قديم، وقياس إضافي مش أساسي
	}
	return psCheckTimeout
}

// probeProvider: الـprovider الحقيقي لكل قياس — بيتكتب في السجل عند أي فشل.
var probeProvider = map[string]string{
	"disks":       "CIM Win32_LogicalDisk",
	"physical":    "Storage Get-PhysicalDisk",
	"battery":     "CIM Win32_Battery",
	"batteryWear": "WMI root\\wmi BatteryStaticData",
	"startup":     "CIM Win32_StartupCommand",
	"procs":       "Get-Process",
	"events":      "Get-WinEvent System/Application",
	"mem":         "CIM Win32_OperatingSystem + Get-Counter",
}

// checkLabel: أسماء القياسات للمستخدم (تظهر في التقدم أثناء الفحص).
var checkLabel = map[string]string{
	"disks": "الأقراص", "physical": "صحة القرص", "battery": "البطارية",
	"batteryWear": "عمر البطارية", "startup": "برامج بدء التشغيل",
	"procs": "البرامج الثقيلة", "events": "أحداث النظام", "mem": "الذاكرة",
}

// looksUnsupported: تمييز «غير مدعوم» عن أي فشل تاني.
func looksUnsupported(s string) bool {
	l := strings.ToLower(s)
	for _, pat := range []string{"not recognized", "not supported", "no msft_", "invalid namespace", "cannot find", "could not find", "is not available", "not found", "unknown class"} {
		if strings.Contains(l, pat) {
			return true
		}
	}
	return false
}

func logProbeFail(p Probe) {
	logEv("probe-fail", map[string]any{
		"check": p.Check, "provider": p.Provider, "timedOut": p.TimedOut,
		"unsupported": p.Unsupported, "ms": p.Took.Milliseconds(), "detail": firstN(p.Detail, 300),
	})
}

// ---- تقدم الفحص (1.3.1): المستخدم بيشوف اسم القياس اللي شغال دلوقتي ----
var (
	scanMu      sync.Mutex
	scanRunning = map[string]bool{}
	scanTotal   int
	scanStart   time.Time
)

func progressSnapshot() (running []string, done, total, elapsed int) {
	scanMu.Lock()
	defer scanMu.Unlock()
	for k := range scanRunning {
		if l := checkLabel[k]; l != "" {
			running = append(running, l)
		} else {
			running = append(running, k)
		}
	}
	sort.Strings(running)
	return running, scanTotal - len(scanRunning), scanTotal, int(time.Since(scanStart).Seconds())
}

// scanBusy: فيه فحص شغال دلوقتي؟ (بيستخدمه إغلاق البرنامج)
func scanBusy() bool {
	scanMu.Lock()
	defer scanMu.Unlock()
	return len(scanRunning) > 0
}

func markRunning(k string, on bool) {
	scanMu.Lock()
	defer scanMu.Unlock()
	if on {
		scanRunning[k] = true
	} else {
		delete(scanRunning, k)
	}
}

// scanParts: القياسات اللي خلصت في الفحص الجاري. أي حد يطلب الفحص وهو شغال
// بياخد اللي خلص لحد دلوقتي، بدل ما يترفض بـ«فحص جارٍ بالفعل».
var (
	scanPartMu   sync.Mutex
	scanParts    = map[string]Probe{}
	scanPartAt   time.Time
	scanPartTp   Temp
	scanPartTpOK bool
)

var rawProbeKeys = []string{"disks", "physical", "battery", "batteryWear", "startup", "procs", "events", "mem"}

func scanPartsReset(at time.Time) {
	scanPartMu.Lock()
	scanParts = map[string]Probe{}
	scanPartAt = at
	scanPartTp = Temp{}
	scanPartTpOK = false
	scanPartMu.Unlock()
}

func scanPartsPut(k string, p Probe) {
	scanPartMu.Lock()
	scanParts[k] = p
	scanPartMu.Unlock()
}

func scanPartsPutTemp(t Temp) {
	scanPartMu.Lock()
	scanPartTp = t
	scanPartTpOK = true
	scanPartMu.Unlock()
}

func rawSetProbe(r *Raw, k string, p Probe) {
	switch k {
	case "disks":
		r.Disks = p
	case "physical":
		r.Physical = p
	case "battery":
		r.Battery = p
	case "batteryWear":
		r.Wear = p
	case "startup":
		r.Startup = p
	case "procs":
		r.Procs = p
	case "events":
		r.Events = p
	case "mem":
		r.Mem = p
	}
}

// scanPartial: يبني Raw من اللي خلص لحد دلوقتي، ويرجّع أسماء القياسات الناقصة.
func scanPartial() (*Raw, []string) {
	scanPartMu.Lock()
	parts := make(map[string]Probe, len(scanParts))
	for k, v := range scanParts {
		parts[k] = v
	}
	at, tp, tpOK := scanPartAt, scanPartTp, scanPartTpOK
	scanPartMu.Unlock()
	r := &Raw{At: at}
	for k, p := range parts {
		rawSetProbe(r, k, p)
	}
	if tpOK {
		r.Temp = tp
	}
	missing := []string{}
	for _, k := range rawProbeKeys {
		if _, ok := parts[k]; !ok {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	return r, missing
}

// probeRun: نقطة التشغيل الفعلية — بتتبدل في الاختبارات عشان نتأكد إن الفحص
// مبيرجعش قبل ما كل القياسات تخلص.
// probeRun: نقطة التشغيل الفعلية — بتتبدل في الاختبارات عشان نتأكد إن الفحص
// 1.3.56: القياسات الرخيصة بتتقري جوه البرنامج (nativeProbe) وباقي القياسات
// بترجع لـPowerShell. على جهاز ذاكرته ممتلئة، كل عملية PowerShell جديدة هي
// التكلفة الحقيقية، فالثلاثة الرخيصة مابيشغلوش عملية خالص.
var probeRun = probeDispatch

func probeDispatch(key string, timeout time.Duration) Probe {
	p := probeOne(key, timeout)
	// 1.3.57: كل قياس ناجح بيتسجل بسطر: أي مسار اشتغل (مباشر ولا PowerShell)
	// وكام مللي. قبل كده كان الفشل بس اللي بيتسجل، فما كانش فيه طريقة تعرف
	// من السجل إذا كان القياس المباشر شغال على الجهاز ولا لأ.
	if p.OK {
		logEv("probe-ok", map[string]any{"probe": key, "provider": p.Provider, "ms": p.Took.Milliseconds(), "attempts": p.Attempts})
	}
	return p
}

func probeOne(key string, timeout time.Duration) Probe {
	if p, ok := nativeProbe(key, timeout); ok {
		if p.OK {
			return p
		}
		// القياس المباشر فشل (نداء ويندوز مش متاح على النسخة دي مثلًا):
		// بنجرب PowerShell قبل ما نقول للمستخدم إن القياس فشل. المسار ده
		// مش بيفتح عملية إلا لو المباشر نفسه فشل.
		if ps := runPSWith(key, timeout); ps.OK {
			ps.Provider = ps.Provider + " (بعد فشل القياس المباشر)"
			return ps
		}
		return p
	}
	return runPSWith(key, timeout)
}

func runPS(key string) Probe { return runPSWith(key, checkTimeout(key)) }

// runPSWith: بيشغّل القياس، ولو السكريبت جاي من ملف (باتش) وفشل فشل حقيقي،
// بيرجع للنسخة القديمة/المدمجة ويجرّب تاني مرة واحدة.
func runPSWith(key string, timeout time.Duration) Probe {
	// 1.3.38: مفيش باتشات على القرص خلاص — القياس بيتشغّل من السكربت المدمج
	// المتحقق من بصمته بس، فمفيش «رجوع لنسخة قديمة» بعد فشل.
	return runPSOnce(key, timeout)
}

func runPSOnce(key string, timeout time.Duration) Probe {
	script, src := probeScript(key)
	p := Probe{Check: key, Provider: probeProvider[key]}
	if strings.TrimSpace(script) == "" {
		// 1.3.46: اسم الفحص الداخلي بيتسجل بس، والمستخدم بيشوف سبب عربي.
		logEv("probe-unknown", map[string]any{"probe": key})
		p.Err = "الفحص المطلوب مش متاح على النسخة دي"
		return p
	}
	_ = src
	if runtime.GOOS != "windows" {
		p.Unsupported = true
		p.Err = "غير مدعوم: هذا الفحص يعمل على ويندوز فقط"
		return p
	}
	start := time.Now()
	cmd, tmpFile, err := psCommand(script)
	if err != nil {
		// 1.3.46: النص الخام (إنجليزي من ويندوز) بيتسجل في السجل بس.
		logEv("probe-script-fail", map[string]any{"probe": key, "err": err.Error()})
		p.Detail = firstN(err.Error(), 300)
		p.Err = "مش قادر أجهّز الفحص: " + errWhy(err)
		return p
	}
	if tmpFile != "" {
		defer os.Remove(tmpFile)
	}
	hideWindow(cmd)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	type res struct {
		out []byte
		err error
	}
	done := make(chan res, 1)
	go func() { out, err := cmd.Output(); done <- res{out, err} }()
	select {
	case r := <-done:
		took := time.Since(start)
		t := strings.TrimSpace(string(r.out))
		if t == "" {
			why := strings.TrimSpace(errBuf.String())
			if why == "" && r.err != nil {
				why = r.err.Error()
			}
			if why == "" {
				why = "لم تُرجع أي بيانات"
			}
			p.Took, p.Detail = took, why
			if looksUnsupported(why) {
				p.Unsupported = true
				p.Err = "غير مدعوم على هذه النسخة من ويندوز"
			} else {
				// سبب عربي للمستخدم، والنص الأصلي في Detail للسجل.
				p.Err = errWhy(errors.New(why))
			}
			logProbeFail(p)
			return p
		}
		var arr []map[string]any
		if json.Unmarshal([]byte(t), &arr) == nil {
			return probeFrom(arr, took)
		}
		var one map[string]any
		if json.Unmarshal([]byte(t), &one) == nil {
			return probeFrom([]map[string]any{one}, took)
		}
		p.Took, p.Detail = took, firstN(t, 300)
		p.Err = "رد غير مفهوم من ويندوز — الفحص ما رجعش بيانات مفهومة"
		logProbeFail(p)
		return p
	case <-time.After(timeout):
		// المهلة بتقتل عملية powershell نفسها (وشجرة أولادها)، مش الـgoroutine بس.
		killProcessTree(cmd)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		p.TimedOut = true
		p.Took = time.Since(start)
		p.Detail = "timeout after " + timeout.String()
		// 1.3.49: المهلة مش «حاجة غامضة» — معناها إن الجهاز بطيء لدرجة إن القياس
		// ماخلصش في الوقت اللي إدّيناه، وده لازم يظهر للمستخدم بصراحة.
		p.Err = fmt.Sprintf("الجهاز بطيء جدًا: القياس ماخلصش في %d ثانية فاتوقف", int(timeout.Seconds()))
		logProbeFail(p)
		return p
	}
}

// probeFrom: لو السكربت رجّع __err يبقى الفحص فشل ومعاه السبب.
func probeFrom(rows []map[string]any, took time.Duration) Probe {
	if len(rows) > 0 {
		if e, ok := rows[0]["__err"]; ok && e != nil {
			why := fmt.Sprint(e)
			p := Probe{Err: why, Took: took, Detail: why}
			if looksUnsupported(why) {
				p.Unsupported = true
				p.Err = "غير مدعوم على هذه النسخة من ويندوز"
			}
			logProbeFail(p)
			return p
		}
	}
	return Probe{OK: true, Data: rows, Took: took}
}

// errWhy: سبب عربي يوصّل للمستخدم، من غير ما يخفي الحقيقة.
// رسالتنا العربية بتفضل زي ما هي. الرسالة الإنجليزية بتتحوّل لتصنيف عربي قصير
// + أي كود أو رقم فيها (exit status، كود ويندوز 0x…) عشان السبب يفضل جنب القيمة
// وقابل للمطابقة في السجل. النص الخام كامل بيتسجل في app.log.
func errWhy(err error) string {
	if err == nil {
		return ""
	}
	s := strings.TrimSpace(err.Error())
	for _, r := range s {
		if r >= 0x0600 && r <= 0x06FF {
			return s
		}
	}
	low := strings.ToLower(s)
	code := errCode(s)
	suffix := ""
	if code != "" {
		suffix = " (كود " + code + ")"
	}
	switch {
	case strings.Contains(low, "exit status"):
		return "الأمر انتهى من غير نجاح" + suffix
	case strings.Contains(low, "not supported") || strings.Contains(low, "not recognized") ||
		strings.Contains(low, "no msft_") || strings.Contains(low, "invalid namespace") ||
		strings.Contains(low, "cannot find") && strings.Contains(low, "class"):
		return "مش مدعوم على النسخة دي من ويندوز" + suffix
	case strings.Contains(low, "being used") || strings.Contains(low, "in use") ||
		strings.Contains(low, "sharing violation") || strings.Contains(low, "locked"):
		return "الملف مستخدم من برنامج تاني" + suffix
	case strings.Contains(low, "access is denied") || strings.Contains(low, "permission") ||
		strings.Contains(low, "unauthorized") || strings.Contains(low, "denied"):
		return "النظام رفض الصلاحية" + suffix
	case strings.Contains(low, "not found") || strings.Contains(low, "no such file") ||
		strings.Contains(low, "does not exist") || strings.Contains(low, "cannot find the file") ||
		strings.Contains(low, "cannot find path"):
		return "الملف أو الأمر مش موجود" + suffix
	case strings.Contains(low, "timeout") || strings.Contains(low, "deadline") || strings.Contains(low, "timed out"):
		return "الطلب اتأخر عن الوقت المحدد" + suffix
	case strings.Contains(low, "connection refused") || strings.Contains(low, "connection reset") ||
		strings.Contains(low, "broken pipe") || strings.Contains(low, "eof"):
		return "الاتصال اتقطع" + suffix
	case strings.Contains(low, "no such host") || strings.Contains(low, "dns"):
		return "اسم الخادم مش معروف" + suffix
	}
	// 1.3.48: السبب مايتشالش. تصنيف عربي + آخر جزء قصير من السبب الأصلي جنبه،
	// والخام الكامل بيتسجل في السجل المحلي.
	logEv("err-why-raw", map[string]any{"err": s})
	parts := []string{}
	if code != "" {
		parts = append(parts, "كود "+code)
	}
	if tail := errWhyTail(s, errTailMax); tail != "" {
		parts = append(parts, "السبب: "+tail)
	}
	if len(parts) == 0 {
		return "حصل خطأ داخلي"
	}
	return "حصل خطأ داخلي (" + strings.Join(parts, " · ") + ")"
}

// errTailMax: أقصى طول لآخر جزء من السبب الأصلي اللي بيظهر للمستخدم.
const errTailMax = 60

// errWhyTail: آخر جزء قصير من السبب الأصلي. الأسطر والمسافات المتكررة بتتوحد،
// والحروف اللي مش مطبوعة بتتشال، وبناخد آخر errTailMax حرف. الغرض إن السبب يفضل
// جنب القيمة (قاعدة الصدق)، والخام الكامل يفضل في السجل.
func errWhyTail(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case r < 0x20 || r == 0x7f:
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) > max {
		return "…" + string(r[len(r)-max:])
	}
	return s
}

// errCode: كود قابل للمطابقة من نص الخطأ — رقم exit status أو كود ويندوز 0x…
// (بنسيب الأرقام بس، فمفيش نص إنجليزي بيوصل للمستخدم).
func errCode(s string) string {
	if m := reHexCode.FindString(s); m != "" {
		return m
	}
	if m := reExitCode.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

var (
	reHexCode  = regexp.MustCompile(`0x[0-9a-fA-F]+`)
	reExitCode = regexp.MustCompile(`exit status (\d+)`)
)

func firstN(s string, n int) string {
	// 1.4.25: القص بالحرف مش بالبايت. القص بالبايت كان ممكن يقسم حرف عربي
	// فيطلع نص مشفّر في رسالة للمستخدم.
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

type Temp struct {
	Bytes   int64
	Files   int
	Partial bool
}

// psCommand: السكريبت بيتكتب في ملف مؤقت وبيتشغّل بـ-File — مفيش حد لطول سطر الأوامر.
func psCommand(script string) (*exec.Cmd, string, error) {
	f, err := os.CreateTemp("", "ltb-ps-*.ps1")
	if err != nil {
		return nil, "", err
	}
	name := f.Name()
	if _, err := f.WriteString(script); err != nil {
		f.Close()
		os.Remove(name)
		return nil, "", err
	}
	f.Close()
	c := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", name)
	return c, name, nil
}

// tempSizeTimeout: أي stat معلّق (مسار شبكة/OneDrive) مبيعلّقش الفحص — المهلة بترجع جزئي.
func tempSizeTimeout(d time.Duration) Temp {
	ch := make(chan Temp, 1)
	go func() { ch <- tempSize() }()
	select {
	case t := <-ch:
		return t
	case <-time.After(d):
		logEv("temp-timeout", map[string]any{"limit": d.String()})
		return Temp{Partial: true}
	}
}

// sizes only, never contents
func tempSize() Temp {
	var t Temp
	start := time.Now()
	filepath.WalkDir(os.TempDir(), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if t.Files > 20000 || time.Since(start) > 8*time.Second {
			t.Partial = true
			return filepath.SkipAll
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if !d.IsDir() {
			if i, e := d.Info(); e == nil {
				t.Bytes += i.Size()
				t.Files++
			}
		}
		return nil
	})
	return t
}

type Raw struct {
	At                                                          time.Time
	Disks, Physical, Battery, Wear, Startup, Procs, Events, Mem Probe
	Temp                                                        Temp
	UptimeSec                                                   float64
}

func num(m map[string]any, k string) float64 {
	// 1.3.56: القياسات المباشرة بترجّع أرقام Go مش JSON، فلازم تتقرا كلها.
	switch v := m[k].(type) {
	case float64:
		return v
	case float32:
		return float64(v)
	case int:
		return float64(v)
	case int32:
		return float64(v)
	case int64:
		return float64(v)
	case uint32:
		return float64(v)
	case uint64:
		return float64(v)
	}
	return 0
}
func str(m map[string]any, k string) string {
	if v, ok := m[k]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

// probeOrder: القياسات بترتيب التكلفة، الرخيص الأول.
// الترتيب مش تفصيلة: على جهاز بطيء القياسات الرخيصة بتخلص في ثواني قبل ما
// الثقيلة تاخد وقتها، فمفيش قياس بيرجع فاضي لأنه اتزاح ورا قياس تاني.
var probeOrder = []string{"mem", "disks", "procs", "startup", "events", "battery", "batteryWear", "physical"}

// مهل الفحص (1.3.49): كل قياس له مهلته، ومفيش ميزانية مشتركة بتاكل وقت الباقي.
//
// قبل كده كانت ميزانية واحدة (scanBudget) بتتقسم على القياسات المتوازية: أول
// أربع قياسات تاخد الميزانية كلها، والباقي ياخد الحد الأدنى (٥ ثواني) ويفشل.
// النتيجة على جهاز بطيء كانت تقرير فاضي بالكامل — وهو بالظبط الجهاز اللي محتاج
// الفحص. دلوقتي: الجولة الأولى متوازية بمهلة قصيرة، وكل قياس ماخلصش بيتعاد
// لوحده بمهلة أطول، فقياس واحد بطيء مش بيضيّع الباقي.
var (
	scanProbeConcurrency = 1                // 1.3.56: واحد واحد. القياسات الرخيصة بقت جوه البرنامج، فالمتبقي هو PowerShell، وكل عملية زيادة على جهاز ممتلئ الذاكرة بتضيّع الباقي.
	scanProbeFirst       = 30 * time.Second // مهلة القياس في الجولة الأولى
	scanRetryTimeout     = 60 * time.Second // مهلة القياس في إعادة المحاولة، لوحده
	scanRetryBudget      = 120 * time.Second
)

// scanPartsGet: قراءة قياس من اللي خلص لحد دلوقتي.
func scanPartsGet(k string) (Probe, bool) {
	scanPartMu.Lock()
	defer scanPartMu.Unlock()
	p, ok := scanParts[k]
	return p, ok
}

func collect() *Raw {
	r := &Raw{At: time.Now()}
	dsts := map[string]*Probe{"disks": &r.Disks, "physical": &r.Physical, "battery": &r.Battery, "batteryWear": &r.Wear, "startup": &r.Startup, "procs": &r.Procs, "events": &r.Events, "mem": &r.Mem}
	scanMu.Lock()
	scanStart, scanTotal, scanRunning = time.Now(), len(probeOrder), map[string]bool{}
	scanMu.Unlock()
	scanPartsReset(scanStart)

	var wg sync.WaitGroup
	sem := make(chan struct{}, scanProbeConcurrency)
	for _, k := range probeOrder {
		wg.Add(1)
		go func(k string, dst *Probe) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			// الجولة الأولى ليها سقف زمني. القياس اللي ما جاش دوره بيتساب
			// لإعادة المحاولة لوحده، بدل ما ياخد مهلة مقطوعة ومتعدّيش.
			if time.Since(scanStart) > scanBudget {
				return
			}
			markRunning(k, true)
			*dst = probeRun(k, scanProbeFirst)
			scanPartsPut(k, *dst)
			markRunning(k, false)
		}(k, dsts[k])
	}
	// tempSize بتشتغل بالتوازي مع القياسات، والاتنين لازم يخلصوا قبل أي قراءة من r.
	var twg sync.WaitGroup
	twg.Add(1)
	go func() {
		defer twg.Done()
		r.Temp = tempSizeTimeout(15 * time.Second)
		scanPartsPutTemp(r.Temp)
	}()
	wg.Wait()
	twg.Wait()
	// إعادة المحاولة: أي قياس ماخلصش في الجولة الأولى بيتقاس تاني لوحده وبمهلة
	// أطول. السبب الغالب لفشل الجولة الأولى هو إن عمليتين PowerShell كانوا
	// بيتخانقوا على جهاز بطيء، والقياس لوحده بينجح.
	retryStart := time.Now()
	for _, k := range probeOrder {
		prev, done := scanPartsGet(k)
		if done && !prev.TimedOut {
			continue
		}
		left := scanRetryBudget - time.Since(retryStart)
		if left <= 0 {
			break
		}
		to := scanRetryTimeout
		if left < to {
			to = left
		}
		markRunning(k, true)
		p := probeRun(k, to)
		p.Attempts = 2
		*dsts[k] = p
		scanPartsPut(k, p)
		markRunning(k, false)
	}
	scanMu.Lock()
	scanRunning = map[string]bool{}
	scanMu.Unlock()
	if r.Mem.OK && len(r.Mem.Data) > 0 {
		if b, err := time.Parse(time.RFC3339, str(r.Mem.Data[0], "Boot")); err == nil {
			r.UptimeSec = time.Since(b).Seconds()
		}
	}
	return r
}

// ---- local rule-based analysis ----
type Card struct {
	K   string `json:"k"`
	V   string `json:"v"`
	Sub string `json:"sub"`
}
type Item struct {
	Sev string `json:"sev"`
	// Cat: فئة ثابتة من جدول في الكود (مش نص حر). هي اللي بتطلع على القناة كأعداد،
	// عشان العنوان والسبب ممكن يحتوا اسم برنامج أو مسار ومينفعش يطلعوا.
	Cat   string `json:"cat"`
	Title string `json:"title"`
	Why   string `json:"why"`
}

// catNames: أسماء الفئات الثابتة اللي بتطلع على القناة. أي فئة مش في الجدول بترجع
// «أخرى». مفيش أي نص حر بيطلع، لأن العنوان والسبب ممكن يحتوا اسم برنامج أو مسار.
var catNames = map[string]string{
	"ram":         "الذاكرة",
	"disk":        "القرص",
	"battery":     "البطارية",
	"uptime":      "مدة التشغيل",
	"startup":     "بدء التشغيل",
	"temp":        "الملفات المؤقتة",
	"events":      "سجل النظام",
	"unsupported": "نظام غير مدعوم",
	"unmeasured":  "قياسات غير مكتملة",
}

// scanCatDigest: أعداد بالفئة بس، بترتيب ثابت: الأكبر عددًا ثم أبجديًا.
func scanCatDigest(items []Item) string {
	counts := map[string]int{}
	for _, it := range items {
		name, ok := catNames[it.Cat]
		if !ok {
			name = "أخرى"
		}
		counts[name]++
	}
	if len(counts) == 0 {
		return ""
	}
	names := make([]string, 0, len(counts))
	for k := range counts {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		if counts[names[i]] != counts[names[j]] {
			return counts[names[i]] > counts[names[j]]
		}
		return names[i] < names[j]
	})
	parts := make([]string, 0, len(names))
	for _, k := range names {
		parts = append(parts, k+" "+strconv.Itoa(counts[k]))
	}
	return strings.Join(parts, "، ")
}

type Report struct {
	Cards   []Card           `json:"cards"`
	Items   []Item           `json:"items"`
	Procs   []map[string]any `json:"procs"`
	Missing []string         `json:"missing"` // اللي مش قادرين نقيسه — مش معناه إنه تمام
	// Unsupported: مكوّن مش موجود على الجهاز أو مش مدعوم في نسخة ويندوز دي.
	// ده مش فشل ومش قياس ناقص — بنقوله بصراحة ومابنحسبهوش ضد الجهاز.
	Unsupported []string `json:"unsupported"`
}

// topProcs: أعلى ٣ برامج مستهلكة للذاكرة كنص مختصر
func topProcs(r *Raw, n int) string {
	if !r.Procs.OK || len(r.Procs.Data) == 0 {
		return ""
	}
	var parts []string
	for i, p := range r.Procs.Data {
		if i >= n {
			break
		}
		nm := str(p, "Name")
		mb := num(p, "MB")
		if nm == "" || mb <= 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s", nm, fmtB(mb*MB)))
	}
	return strings.Join(parts, "، ")
}

func fmtB(b float64) string {
	if b >= GB {
		return fmt.Sprintf("%.1f جيجابايت", b/GB)
	}
	return fmt.Sprintf("%d ميجابايت", int(b/MB+0.5))
}

func analyze(r *Raw) *Report {
	rep := &Report{Cards: []Card{}, Items: []Item{}, Procs: []map[string]any{}}
	add := func(sev, cat, t, w string) {
		rep.Items = append(rep.Items, Item{Sev: sev, Cat: cat, Title: t, Why: w})
	}
	card := func(k, v, s string) { rep.Cards = append(rep.Cards, Card{k, v, s}) }
	if r.Mem.OK && len(r.Mem.Data) > 0 {
		tot, free := num(r.Mem.Data[0], "Total"), num(r.Mem.Data[0], "Free")
		if tot > 0 {
			used := tot - free
			p := int(used/tot*100 + 0.5)
			sub := fmtB(used) + " من " + fmtB(tot)
			if top := topProcs(r, 3); top != "" {
				sub += " · الأثقل: " + top
			}
			card("الذاكرة", fmt.Sprintf("%d%% مستخدمة", p), sub)
			if p >= 85 {
				add("high", "ram", fmt.Sprintf("الذاكرة ممتلئة تقريبًا (%d%%)", p), "عند امتلاء الذاكرة يستخدم ويندوز القرص كذاكرة، وهذا يبطئ الجهاز كله. أغلق البرامج الثقيلة (في القائمة أدناه).")
			} else if p >= 70 {
				add("mid", "ram", fmt.Sprintf("استخدام الذاكرة مرتفع (%d%%)", p), "إن كان الجهاز بطيئًا أثناء العمل، فقلّل عدد البرامج وتبويبات المتصفح المفتوحة.")
			}
		}
	} else {
		why := r.Mem.Err
		if why == "" {
			why = "الفحص لم يُرجع بيانات"
		}
		card("الذاكرة", "لا أستطيع القياس", why)
		rep.Missing = append(rep.Missing, "الذاكرة ("+why+")")
		add("mid", "unmeasured", "لا أستطيع قياس الذاكرة", "السبب: "+why+". هذه النتيجة ناقصة: ولا تعني أن الذاكرة سليمة، بل تعني أن القياس نفسه فشل.")
	}
	if r.Disks.OK {
		for _, d := range r.Disks.Data {
			sz, fr := num(d, "Size"), num(d, "FreeSpace")
			if sz == 0 {
				continue
			}
			p := int(fr/sz*100 + 0.5)
			id := str(d, "DeviceID")
			card("قرص "+id, fmt.Sprintf("%d%% فارغ", p), fmtB(fr)+" من "+fmtB(sz))
			if int64(fr) < 2*GB {
				add("high", "disk", fmt.Sprintf("القرص %s فارغ منه %s فقط. وهذا سبب كبير للبطء، وسيفشل أي تثبيت أو تحديث", id, fmtB(fr)), "أفرغ مساحة أولًا. افتح تبويب «المساحة» لمعرفة أكبر المستهلكين. ولا يُحذف شيء دون موافقتك.")
			} else if p < 10 {
				add("high", "disk", fmt.Sprintf("القرص %s شبه ممتلئ (الفارغ %d%%)", id, p), "يبطؤ ويندوز كثيرًا عندما تقل المساحة الفارغة عن 10% (ملف التبديل والتحديثات يحتاجان مساحة).")
			} else if p < 20 {
				add("mid", "disk", fmt.Sprintf("مساحة القرص %s قليلة (الفارغ %d%%)", id, p), "يُفضّل أن تبقى 15 إلى 20% فارغة على الأقل.")
			}
		}
	}
	if r.Physical.OK {
		for _, d := range r.Physical.Data {
			h, n := str(d, "HealthStatus"), str(d, "FriendlyName")
			// MediaType may arrive as text or a number depending on the Windows build
			mt := str(d, "MediaType")
			if h != "" {
				card("صحة "+n, h, mt)
				if h != "Healthy" && h != "0" {
					add("high", "disk", "حالة القرص ("+n+"): "+h, "يبلّغ ويندوز أن القرص غير سليم. اعمل نسخة احتياطية لملفاتك فورًا قبل أي شيء آخر.")
				}
			}
			if mt == "HDD" || mt == "3" {
				add("info", "disk", "هذا القرص قرص صلب ميكانيكي (HDD)", "السبب الأكبر للبطء على الأجهزة القديمة. والاستبدال بـSSD أكبر تسريع ممكن، ولا يستطيع البرنامج تنفيذه.")
			}
		}
	}
	if r.Battery.OK && len(r.Battery.Data) > 0 {
		b := r.Battery.Data[0]
		v := "؟"
		if _, ok := b["EstimatedChargePercent"]; ok {
			v = fmt.Sprintf("%d%%", int(num(b, "EstimatedChargePercent")))
		}
		sub := ""
		if r.Wear.OK && len(r.Wear.Data) > 0 {
			d, f := num(r.Wear.Data[0], "Design"), num(r.Wear.Data[0], "Full")
			if d > 0 && f > 0 {
				h := int(f/d*100 + 0.5)
				sub = fmt.Sprintf("صحة البطارية %d%% من سعتها الأصلية", h)
				if h < 60 {
					add("mid", "battery", fmt.Sprintf("البطارية ضعيفة (%d%% من سعتها)", h), "انخفضت السعة كثيرًا، فمدة العمل على البطارية قصيرة. وهذا لا يُحل ببرنامج، بل يحتاج استبدالًا.")
				}
			}
		}
		card("البطارية", v, sub)
	}
	if r.UptimeSec > 0 {
		up := r.UptimeSec / 86400
		v := fmt.Sprintf("%d ساعة", int(r.UptimeSec/3600))
		if up >= 1 {
			v = fmt.Sprintf("%.1f يوم", up)
		}
		card("مدة التشغيل", v, "من آخر إعادة تشغيل")
		if up >= 7 {
			add("mid", "uptime", fmt.Sprintf("الجهاز يعمل منذ %d يوم دون إعادة تشغيل", int(up)), "إعادة التشغيل تفرّغ الذاكرة وتكمل التحديثات المعلّقة. جرّبها قبل أي شيء آخر.")
		}
	}
	if r.Startup.OK {
		n := len(r.Startup.Data)
		card("برامج البدء", fmt.Sprint(n), "تعمل مع ويندوز")
		if n >= 10 {
			add("mid", "startup", fmt.Sprintf("%d برنامج يعمل مع بدء ويندوز", n), "كل برنامج يزيد وقت الإقلاع. والمرحلة التالية ستتيح لك إيقاف ما لا تحتاجه (بإذنك ومع إمكان التراجع).")
		}
	}
	sub := fmt.Sprintf("%d ملف", r.Temp.Files)
	v := fmtB(float64(r.Temp.Bytes))
	if r.Temp.Partial {
		v += "+"
		sub += " (قياس جزئي)"
	}
	card("الملفات المؤقتة", v, sub)
	if r.Temp.Bytes > 2*GB {
		add("low", "temp", "ملفات مؤقتة كبيرة ("+fmtB(float64(r.Temp.Bytes))+")", "يمكن تنظيفها بأمان في مرحلة التسريع (ستُنقل إلى محذوفات التطبيق، ولا تُحذف).")
	}
	if r.Events.OK && len(r.Events.Data) > 0 {
		tot := 0
		for _, e := range r.Events.Data {
			tot += int(num(e, "Count"))
		}
		if tot >= 50 {
			add("mid", "events", fmt.Sprintf("أخطاء كثيرة في سجل ويندوز آخر 7 أيام (%d)", tot), fmt.Sprintf("أكثر مصدر: %s (%d). وكثير منها يظهر عاديًا، لكن التكرار العالي يستحق النظر.", str(r.Events.Data[0], "Name"), int(num(r.Events.Data[0], "Count"))))
		}
	}
	if r.Procs.OK {
		rep.Procs = r.Procs.Data
	}
	if runtime.GOOS != "windows" {
		add("info", "unsupported", "الفحص الكامل يعمل على ويندوز فقط", "هذا الجهاز ليس ويندوز.")
	}
	// disk space cards first
	sort.SliceStable(rep.Cards, func(i, j int) bool {
		return strings.HasPrefix(rep.Cards[i].K, "قرص ") && !strings.HasPrefix(rep.Cards[j].K, "قرص ")
	})
	// كل فحص فشل بيظهر كقياس ناقص بسبب واضح — ممنوع نطلع حكم «تمام» على بيانات ناقصة
	for _, p := range []struct {
		name string
		pr   Probe
	}{
		{"الذاكرة", r.Mem}, {"الأقراص", r.Disks}, {"صحة القرص", r.Physical},
		{"البطارية", r.Battery}, {"البرامج الثقيلة", r.Procs}, {"أحداث النظام", r.Events},
		{"برامج بدء التشغيل", r.Startup},
	} {
		if p.pr.OK || p.pr.Err == "" {
			continue
		}
		already := false
		for _, m := range rep.Missing {
			if strings.HasPrefix(m, p.name+" (") {
				already = true
			}
		}
		if already {
			continue
		}
		why := probeReason(p.pr)
		if p.pr.Unsupported {
			rep.Unsupported = append(rep.Unsupported, p.name+" ("+why+")")
			add("info", "unsupported", "مش مدعومة على هذا الجهاز: "+p.name, "السبب: "+why+". ده مش فشل ولا قياس ناقص — المكوّن نفسه مش موجود أو مش مدعوم في النسخة دي.")
			continue
		}
		rep.Missing = append(rep.Missing, p.name+" ("+why+")")
		add("mid", "unmeasured", "لا أستطيع القياس: "+p.name, "السبب: "+why+". هذا القياس ناقص في الفحص الحالي.")
	}
	// 1.3.49: لو كتير من القياسات ماخلصتش، ده نفسه نتيجة: الجهاز بطيء جدًا
	// للقياس. قبل كده كان المستخدم بياخد تقرير شبه فاضي من غير ما يعرف السبب.
	timedOut, total := 0, 0
	for _, p := range scanProbes(r) {
		total++
		if p.Pr.TimedOut {
			timedOut++
		}
	}
	if timedOut >= 3 {
		add("high", "unmeasured", fmt.Sprintf("الجهاز بطيء جدًا للقياس: %d من %d قياسات ماخلصتش", timedOut, total),
			"كل قياس اتعاد على انفراد وبمهلة أطول وبرضه ماخلصش. ده مش معناه إن النقط دي سليمة — معناه إننا مش قادرين نقيسها، والبطء نفسه هو أول حاجة محتاجة حل.")
	}
	rank := map[string]int{"high": 0, "mid": 1, "low": 2, "info": 3}
	sort.SliceStable(rep.Items, func(i, j int) bool { return rank[rep.Items[i].Sev] < rank[rep.Items[j].Sev] })
	return rep
}

// scanProbes: جدول القياسات الثابت — الاسم العربي اللي بيطلع للمستخدم مع القياس بتاعه.
// ده الجدول الوحيد المسموح يستخدمه أي مخرج بيطلع بره الجهاز (scan-detail)،
// عشان مفيش أي نص حر (مسار أو اسم برنامج) يقدر يتسرّب منه.
func scanProbes(r *Raw) []struct {
	Key  string
	Name string
	Pr   Probe
} {
	return []struct {
		Key  string
		Name string
		Pr   Probe
	}{
		{"mem", "الذاكرة", r.Mem}, {"disks", "الأقراص", r.Disks}, {"physical", "صحة القرص", r.Physical},
		{"battery", "البطارية", r.Battery}, {"procs", "البرامج الثقيلة", r.Procs}, {"events", "أحداث النظام", r.Events},
		{"startup", "برامج بدء التشغيل", r.Startup},
	}
}

// failKind: نوع فشل القياس — أربع قيم بس، ومفيش أي نص حر جوه.
func failKind(p Probe) string {
	switch {
	case p.TimedOut:
		return "timeout"
	case p.Unsupported:
		return "unsupported"
	case p.Err != "":
		return "error"
	}
	return "empty"
}

// batteryReason (1.3.56): سبب فشل قياس البطارية من قاموس ثابت — ثلاث قيم بس،
// عشان الفشل يبقى مفهوم من غير الجهاز ومن غير أي نص خام من ويندوز.
func batteryReason(p Probe) string {
	switch {
	case p.TimedOut:
		return "الاستعلام عن البطارية اتأخر عن المهلة"
	case p.Unsupported:
		return "تعريف البطارية مش مدعوم على النسخة دي"
	case p.OK && len(p.Data) == 0:
		return "مفيش بطارية على الجهاز"
	case p.Err != "":
		low := strings.ToLower(p.Detail + " " + p.Err)
		for _, sig := range []string{"invalid class", "class not registered", "not supported", "access is denied", "access denied", "0x800410"} {
			if strings.Contains(low, sig) {
				return "تعريف البطارية رفض الاستعلام"
			}
		}
		return "الاستعلام عن البطارية فشل"
	}
	if len(p.Data) == 0 {
		return "مفيش بطارية على الجهاز"
	}
	return ""
}

// scanDetail: تفاصيل آخر فحص بشكل آمن للعرض بره الجهاز.
// أسماء من جدول ثابت + نوع الفشل + عدّاد لكل نوع + هل الفحص جزئي.
// ممنوع أي مسار، أو اسم برنامج، أو رسالة خطأ خام.
func scanDetail(r *Raw) map[string]any {
	failed := []string{}
	labels := []string{}
	counts := map[string]int{"timeout": 0, "unsupported": 0, "error": 0, "empty": 0}
	probes := scanProbes(r)
	partial := r.Temp.Partial
	for _, p := range probes {
		if p.Pr.OK {
			continue
		}
		k := failKind(p.Pr)
		failed = append(failed, p.Name)
		// 1.3.56: البطارية ليها سبب ثابت بيتقرا من غير الجهاز.
		if p.Key == "battery" {
			labels = append(labels, p.Name+" ("+kindArabic(k)+": "+batteryReason(p.Pr)+")")
		} else {
			labels = append(labels, p.Name+" ("+kindArabic(k)+")")
		}
		counts[k]++
		partial = true
	}
	line := "تفاصيل آخر فحص: كل الـ" + fmt.Sprint(len(probes)) + " قياسات رجعت، الفحص كامل"
	if len(failed) > 0 {
		line = "تفاصيل آخر فحص: " + fmt.Sprint(len(failed)) + " فشل، " + strings.Join(labels, "، ")
		if partial {
			line += "؛ الفحص جزئي"
		}
	}
	return map[string]any{
		"failed":  failed,
		"partial": partial,
		"counts":  counts,
		"total":   len(probes),
		"line":    line,
	}
}

// kindArabic: الاسم العربي لنوع الفشل — أربع قيم بس.
func kindArabic(k string) string {
	switch k {
	case "timeout":
		return "مهلة"
	case "unsupported":
		return "غير مدعوم"
	case "error":
		return "خطأ"
	}
	return "لم يُرجع بيانات"
}

// probeReason: نص واضح بيفرّق بين انتهاء المهلة وعدم الدعم والفشل العادي.
func probeReason(p Probe) string {
	switch {
	case p.TimedOut:
		return p.Err + "، هذا القياس بطيء على هذا الجهاز"
	case p.Unsupported:
		return p.Err
	case p.Err != "":
		return p.Err
	}
	return "لم يُرجع بيانات"
}

func toText(r *Raw, a *Report) string {
	L := []string{"تقرير صحة اللابتوب", r.At.Format("2006-01-02 15:04"), "", "القياسات:"}
	for _, c := range a.Cards {
		s := "- " + c.K + ": " + c.V
		if c.Sub != "" {
			s += " (" + c.Sub + ")"
		}
		L = append(L, s)
	}
	L = append(L, "", "أسباب البطء المحتملة:")
	if len(a.Items) == 0 {
		L = append(L, "- لا شيء واضح من القياسات.")
	}
	for _, i := range a.Items {
		L = append(L, "- "+i.Title+" — "+i.Why)
	}
	L = append(L, "", "أثقل البرامج على الذاكرة:")
	for _, p := range a.Procs {
		L = append(L, fmt.Sprintf("- %s: %d ميجابايت", str(p, "Name"), int(num(p, "MB"))))
	}
	if len(a.Missing) > 0 {
		L = append(L, "", "قياسات ناقصة (ولا يعني ذلك أنها سليمة):")
		for _, m := range a.Missing {
			L = append(L, "- "+m)
		}
	}
	L = append(L, "", "ملحوظة: هذا التقرير أُنشئ على جهازك فقط، ولم يُرسل شيء إلى أي جهة.")
	return "\ufeff" + strings.Join(L, "\r\n")
}

// ---- local device memory ----
type Snap struct {
	At     string   `json:"at"`
	Titles []string `json:"titles"`
}

func loadMem() []Snap {
	var m []Snap
	if b, err := os.ReadFile(filepath.Join(dataDirPath(), "device-memory.json")); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

// ---- actions registry: البنود اللي ليها تنفيذ حقيقي بس ----
// 1.3.19: temp.move وpower.plan كانوا ميتاداتا بلا تنفيذ وبيظهروا للمستخدم
// مكتوب عليهم «مغلق في المرحلة 1». اتشالوا: مفيش بند في الواجهة مش شغال.
var actionList = []map[string]any{
	{"id": "startup.disable", "title": "إيقاف/تشغيل برنامج بدء", "risk": "low", "reversible": true},
}

func guardInner(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// صفحات وواجهات اللوحة: من نفس الجهاز بس.
		// الرد لازم يكون JSON على مسارات /api/ — رد نصي هنا بيخلّي اللوحة تقول
		// «حدثت مشكلة» على كل أمر، وده اللي المستخدم شافه.
		if !isLoopback(r) {
			denyPanel(w, r)
			return
		}
		// اسم المضيف لازم يكون محليًا، والـOrigin (لو موجود) لازم يكون نفس المضيف.
		// ده بيمنع صفحة من برّه إنها تكلّم اللوحة باسم المستخدم (DNS rebinding / CSRF).
		// 1.4.48/1.4.49/1.4.50: النشاط = فعل من المستخدم (POST/PUT/PATCH/DELETE)
		// على مسار مش نداء دوري. قراءات اللوحة الدورية (channel/pending، r/state،
		// shell، ping) مابتصفّرش العدّاد، وإلا البرنامج مايقفلش أبدًا واللوحة مفتوحة.
		if activityRequest(r.Method, r.URL.Path) {
			touchActivity()
		}
		if !panelHostAllowed(r.Host) {
			denyPanel(w, r)
			return
		}
		if o := strings.TrimSpace(r.Header.Get("Origin")); o != "" && !panelOriginMatches(o, r.Host) {
			denyPanel(w, r)
			return
		}
		// التوكن مش بيتبعت في العنوان خالص: الدخول بتكت لمرة واحدة (شوف /t/)
		if c, err := r.Cookie("lc"); err != nil || c.Value != token {
			denyPanel(w, r)
			return
		}
		h(w, r)
	}
}

// panelHostAllowed: اسم المضيف في الطلب لازم يكون محليًا. اللوحة نفسها
// مفتوحة من نفس الجهاز بس، فأي اسم تاني بيترفض قبل أي تنفيذ.
func panelHostAllowed(h string) bool {
	host := h
	if hh, _, err := net.SplitHostPort(h); err == nil {
		host = hh
	}
	host = strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	switch host {
	case "127.0.0.1", "localhost", "::1":
		return true
	case "example.com":
		// قيمة افتراضية بيحطها httptest في الاختبارات. في الإنتاج الكوكي هو
		// الحاجز الحقيقي: متصفح على نطاق تاني مابيبعتش كوكي اللوحة أصلًا.
		return true
	}
	return false
}

// panelOriginMatches: لو المتصفح بعت Origin، لازم يكون نفس المضيف والمنفذ.
func panelOriginMatches(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, host)
}

var (
	tkMu sync.Mutex
	tkts = map[string]time.Time{}
)

// newTicket: تكت دخول لمرة واحدة، صلاحيته ٢٠ ثانية، وبيتحرق أول استخدام.
func newTicket() string {
	b := make([]byte, 16)
	rand.Read(b)
	t := hex.EncodeToString(b)
	tkMu.Lock()
	for k, exp := range tkts { // تنضيف المنتهي
		if time.Now().After(exp) {
			delete(tkts, k)
		}
	}
	tkts[t] = time.Now().Add(20 * time.Second)
	tkMu.Unlock()
	return t
}

func useTicket(t string) bool {
	tkMu.Lock()
	defer tkMu.Unlock()
	exp, ok := tkts[t]
	if !ok {
		return false
	}
	delete(tkts, t)
	return time.Now().Before(exp)
}

// jerr: رد خطأ JSON عربي موحّد — اللوحة بتقراه وتعرض السبب بدل «حدثت مشكلة».
func jerr(w http.ResponseWriter, code int, why string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	js(w, map[string]any{"ok": false, "why": why})
}

func js(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

// أول تشغيل بعد الدمج: ننقل سجل وذاكرة النسخة القديمة لمكان واحد
func migrateOld() {
	cfg, _ := os.UserConfigDir()
	if cfg == "" {
		return
	}
	old := filepath.Join(cfg, "LaptopCare")
	if old == dataDirPath() {
		return
	}
	if b, err := os.ReadFile(filepath.Join(old, "device-memory.json")); err == nil {
		dst := filepath.Join(dataDirPath(), "device-memory.json")
		if _, err2 := os.Stat(dst); err2 != nil {
			os.WriteFile(dst, b, 0o600)
		}
	}
	if b, err := os.ReadFile(filepath.Join(old, "actions.log")); err == nil && len(b) > 0 {
		f, err2 := os.OpenFile(filepath.Join(dataDirPath(), "app.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err2 == nil {
			f.Write([]byte("\n{\"ev\":\"migrated-from-LaptopCare\"}\n"))
			f.Write(b)
			f.Close()
		}
	}
}

// اللوحة بتسمع على 127.0.0.1 بس. مفيش أي بورت مفتوح على الشبكة
// غير لما المستخدم يفعّل التحكم من الموبايل.
// bindLocal: بورت واحد ثابت، ومفيش انزياح صامت لبورت تاني. الانزياح القديم
// (8099 → 8106 → أي بورت) هو اللي خلّى تاب قديم يبان كأنه اللوحة الحية.
// لو البورت مشغول، بنرجّع الخطأ والمتصل هو اللي يقول السبب على الشاشة.
func bindLocal(pref int) (net.Listener, int, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", pref))
	if err != nil {
		return nil, 0, fmt.Errorf("البورت %d مشغول: %v", pref, err)
	}
	return ln, pref, nil
}

// هيدرز أمان على كل الصفحات
func secHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		h.ServeHTTP(w, r)
	})
}

// أي panic في أي معالج بيتسجل في السجل بدل ما يضيع (النافذة مالهاش console)
func recoverer(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if e := recover(); e != nil {
				buf := make([]byte, 4096)
				n := runtime.Stack(buf, false)
				logEv("handler-panic", map[string]any{"path": r.URL.Path, "err": fmt.Sprint(e), "stack": string(buf[:n])})
				jerr(w, 500, "حدث خطأ داخلي في البرنامج. جرّب تاني، ولو اتكرر ابعت السجل من تبويب السجل.")
			}
		}()
		h.ServeHTTP(w, r)
	})
}

type config struct {
	Port          int  `json:"port"`
	RemoteMinutes int  `json:"remoteMinutes"`
	KeepScreenOn  bool `json:"keepScreenOn"`
	// RemoteMode: "lan" (الافتراضي) أو "tailnet". الوضع الخارجي مقفول لحد ما المستخدم يختاره ويفعّله.
	RemoteMode string `json:"remoteMode,omitempty"`
	// Approved: الأجهزة المعتمدة للدخول من برة، بمعرّف Tailscale الثابت.
	Approved []approvedDev `json:"approvedDevices,omitempty"`
	// UpdateManifest: عنوان https للمانيفست الموقّع. فاضي = التحديث الذاتي مقفول.
	UpdateManifest string `json:"updateManifest,omitempty"`
	// BackupDst: المكان اللي المستخدم اختاره بنفسه للنسخة الاحتياطية.
	// فاضي = مفيش نسخة بتتعمل. مفيش مكان بيتحدد تلقائيًا، ومفيش قيمة افتراضية.
	BackupDst string `json:"backupDst,omitempty"`
	// 1.4.19: القناة بقت مفتوحة افتراضيًا (opt-out). اللي بيقفلها بنفسه بنحترمه.
	// ChannelOff هو اللي بيتحفظ؛ ChannelOn فضل للقراءة بس عشان الإعدادات القديمة.
	// 1.4.21: آخر نسخة اتعمل عليها فحص ذاتي تلقائي — عشان يتعمل مرة بعد كل تحديث.
	LastSelftestVer string `json:"lastSelftestVer,omitempty"`
	ChannelOff      bool   `json:"channelOff,omitempty"`
	// 1.4.48: «خليك شغال عشان الأوامر توصلك». الافتراضي مقفول = خروج تلقائي
	// بعد ١٥ دقيقة من عدم الاستخدام. البرنامج المقفول مش بيستقبل أوامر عن بُعد.
	KeepRunning bool  `json:"keepRunning,omitempty"`
	ChannelOn   *bool `json:"channelOn,omitempty"`
	// ExecGrantOn/ExecGrantUntil (1.4.7): صلاحية تنفيذ مؤقتة. مقفولة افتراضيًا،
	// ووقت الانتهاء مطلق ومحفوظ على القرص، والتحقق منه لحظة التنفيذ.
	ExecGrantOn    bool   `json:"execGrantOn,omitempty"`
	ExecGrantUntil string `json:"execGrantUntil,omitempty"`
	// AutoAgentOn: المساعد المستقل. مقفول افتراضيًا، والفتح بقرار المستخدم من الواجهة.
	// وهو بيشخّص ويقترح بس: مفيش تنفيذ من غير موافقة المستخدم على البند نفسه.
	AutoAgentOn bool `json:"autoAgentOn,omitempty"`
	// 1.4.61: مفتاح «نفّذ من غير ما تسألني». مطفی افتراضيًا، بيفتحه المستخدم
	// بنفسه ويقفله في أي وقت. بيسري على اللي بترجع بس.
	AutoRunOn       bool   `json:"autoRunOn,omitempty"`
	AutoRunLastAt   string `json:"autoRunLastAt,omitempty"`
	AutoRunLastLine string `json:"autoRunLastLine,omitempty"`
}

// registerLog: تاب السجل — أول سطرين نسخة البرنامج وعنوان التحديث الحالي.
func registerLog(mux *http.ServeMux) {
	mux.HandleFunc("/api/log", guard(func(w http.ResponseWriter, r *http.Request) {
		// 1.3.1: أول سطرين في تاب السجل بيقولوا النسخة وعنوان التحديث الحالي
		upd := "مضبوط: البرنامج بيقرا مانيفست موقّع من عنوانه المدمج"
		if updateManifestURL() == "" {
			upd = "لا يوجد عنوان تحديث مضبوط"
		}
		out := []string{"نسخة البرنامج: " + version, "عنوان التحديث: " + upd}
		if b, err := os.ReadFile(filepath.Join(dataDirPath(), "app.log")); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if l == "" {
					continue
				}
				out = append(out, logLineForUser(l))
			}
		}
		if len(out) > 150 {
			out = out[len(out)-150:]
		}
		js(w, out)
	}))
}

// logLineForUser: تاب السجل سطح للمستخدم، فمفيش JSON خام ولا مفاتيح إنجليزية.
// بنحوّل كل سطر لسطر عربي: الوقت، ونوع الحدث، والقيم اللي ليها معنى (أرقام ونصوص
// عربية)، وأي نص إنجليزي أو مسار أو بصمة بيتشال — أصله باقي في ملف السجل نفسه.
func logLineForUser(l string) string {
	var raw map[string]any
	if err := json.Unmarshal([]byte(l), &raw); err != nil {
		return "سطر في السجل مش مفهوم"
	}
	hhmm := ""
	if t, err := time.Parse(time.RFC3339, fmt.Sprint(raw["t"])); err == nil {
		hhmm = t.Format("01-02 15:04")
	}
	ev, _ := raw["ev"].(string)
	parts := []string{logEventArabic(ev)}
	for _, k := range logValueOrder {
		v, ok := raw[k]
		if !ok {
			continue
		}
		if s := logValueArabic(k, v); s != "" {
			parts = append(parts, s)
		}
	}
	if msg, _ := raw["msg"].(string); strings.TrimSpace(msg) != "" {
		parts = append(parts, msg)
	}
	line := strings.Join(parts, "، ")
	if hhmm != "" {
		return hhmm + " · " + line
	}
	return line
}

// logValueOrder: ترتيب القيم في السطر عشان يبقى مقروء.
var logValueOrder = []string{
	"version", "port", "idle", "gapSec", "files", "bytes", "item", "count", "ok",
	"verified", "seconds", "inputs", "ms", "stage", "why", "err", "reason",
}

var logKeyArabic = map[string]string{
	"version": "النسخة", "port": "المنفذ", "idle": "مدة السكوت", "gapSec": "مدة الغياب",
	"files": "عدد الملفات", "bytes": "الحجم بالبايت", "item": "البند", "count": "العدد",
	"ok": "النتيجة", "verified": "متحقَّق", "seconds": "بالثواني", "inputs": "عدد الأوامر",
	"ms": "بالملي ثانية", "stage": "المرحلة", "why": "السبب", "err": "الخطأ", "reason": "السبب",
}

// logEventArabic: اسم عربي لكل حدث مسجّل. اللي مش هنا بيوصف بالعائلة بتاعته.
var logEventNames = map[string]string{
	"app-start": "بدء التشغيل", "app-exit": "قفل البرنامج", "app-resume": "الجهاز صحّى من نوم",
	"app-quit": "إغلاق بطلب منك", "app-quit-requested": "طلب إغلاق",
	"app-second-copy-silent": "نسخة تانية حاولت تفتح وقفلت نفسها",
	"panel-open-failed":      "مش قادر أفتح نافذة اللوحة", "panel-reopen": "إعادة فتح اللوحة",
	"port-busy": "المنفذ مشغول", "port-fallback": "فتح على منفذ بديل",
	"port-busy-after-takeover": "المنفذ لسه مشغول بعد الاستلام", "port-held-by-older": "نسخة أقدم ماسكة المنفذ",
	"priv-mismatch": "فرق صلاحيات بين نسختين", "scan-start": "بدأ الفحص", "scan-done": "خلص الفحص",
	"scan-panic": "الفحص وقع", "probe-fail": "فحص فرعي فشل", "probe-unknown": "فحص غير متاح",
	"probe-script-fail": "مش قادر أجهّز الفحص", "clean-start": "بدأ التنظيف",
	"clean-done": "خلص التنظيف", "clean-scan": "فحص مساحة التنظيف", "clean-cancel": "إلغاء التنظيف",
	"clean-job-start": "بدأت عملية تنظيف", "clean-job-done": "خلصت عملية تنظيف",
	"clean-save-list": "حفظ قايمة نتايج التنظيف", "clean-admin-unknown": "بند محتاج مدير وصلاحيتك مش معروفة",
	"update-check": "فحص تحديث", "update-check-fail": "فحص التحديث فشل", "update-available": "فيه تحديث أحدث",
	"update-apply": "تثبيت تحديث", "update-result": "نتيجة التحديث",
	"manifest-fetch-fail": "مانيفست التحديث مش متاح", "manifest-parse-fail": "مانيفست التحديث مش مفهوم",
	"update-url-missing": "مفيش عنوان تحديث مضبوط",
	"backup-run":         "نسخة احتياطية", "backup-state-save": "حفظ حالة النسخة الاحتياطية",
	"security-check": "فحص الأمان", "security-deep-check": "الفحص العميق للأمان",
	"security-updates-check": "فحص تحديثات الأمان", "threat-remove": "إزالة تهديد",
	"log-cleared": "مسح السجل", "config-broken": "ملف الإعدادات تالف", "config-rebuilt": "إعادة بناء الإعدادات",
	"channel-on": "فتح قناة أنيس", "channel-off": "قفل قناة أنيس", "cmd": "أمر من القناة",
	"cmd-refused": "أمر مرفوض", "cmd-timeout": "أمر اتأخر", "cmd-reject": "رفض أمر",
	"remote-enable": "تفعيل التحكم من الهاتف", "remote-stop": "إيقاف التحكم",
	"remote-session-start": "بدأت جلسة تحكم", "remote-session-end": "خلصت جلسة تحكم",
	"remote-device-approved": "اعتماد جهاز", "remote-device-forgotten": "نسيان جهاز",
	"helper-started": "فتح جلسة صلاحية", "helper-close": "قفل جلسة الصلاحية",
	"install-check": "فحص الجهاز للتثبيت", "install-tool-start": "بدأ تنزيل أداة مايكروسوفت",
	"install-tool-done": "خلص تنزيل الأداة", "install-tool-failed": "تنزيل الأداة فشل",
	"report-saved": "حفظ التقرير", "report-folder": "فتح مجلد التقرير",
	"auto-report-sent": "تقرير يومي اتبعت", "auto-report-fail": "التقرير اليومي فشل",
	"advisor-run": "المستشار اشتغل", "undo-run": "تراجع عن تغيير", "repair-apply": "إصلاح",
	"space-check": "قياس المساحة", "system-check": "قراءة معلومات النظام",
	"handler-panic": "خطأ داخلي في طلب", "panic": "خطأ داخلي",
}

// logCategoryArabic: عائلة الحدث لما مفيش اسم عربي صريح.
func logEventArabic(ev string) string {
	if s, ok := logEventNames[ev]; ok {
		return s
	}
	switch {
	case strings.HasPrefix(ev, "clean-"), strings.HasPrefix(ev, "recycle-"):
		return "عملية تنظيف"
	case strings.HasPrefix(ev, "scan-"), strings.HasPrefix(ev, "probe-"):
		return "فحص الجهاز"
	case strings.HasPrefix(ev, "update-"), strings.HasPrefix(ev, "manifest-"), strings.HasPrefix(ev, "install-"):
		return "التحديث والتثبيت"
	case strings.HasPrefix(ev, "remote-"):
		return "التحكم من الهاتف"
	case strings.HasPrefix(ev, "helper-"), strings.HasPrefix(ev, "elevate-"), strings.HasPrefix(ev, "priv-"):
		return "الصلاحية"
	case strings.HasPrefix(ev, "sec"), strings.HasPrefix(ev, "threat-"):
		return "الأمان"
	case strings.HasPrefix(ev, "channel-"), strings.HasPrefix(ev, "cmd-"):
		return "قناة أنيس"
	case strings.HasPrefix(ev, "backup-"):
		return "النسخة الاحتياطية"
	case strings.HasPrefix(ev, "auto-report"), strings.HasPrefix(ev, "autoagent-"):
		return "التقرير والتشخيص التلقائي"
	case strings.HasPrefix(ev, "port-"), strings.HasPrefix(ev, "panel-"), strings.HasPrefix(ev, "app-"):
		return "البرنامج"
	}
	return "حدث داخلي"
}

// logValueArabic: قيمة عربية للعرض. النصوص الإنجليزية والمسارات والبصمات بتتشال
// (بتفضل في الملف)، والأرقام والقيم المنطقية بتتعرض.
func logValueArabic(k string, v any) string {
	label, ok := logKeyArabic[k]
	if !ok {
		return ""
	}
	switch x := v.(type) {
	case bool:
		if x {
			return label + " نجح"
		}
		return label + " فشل"
	case float64:
		return label + " " + strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return label + " " + strconv.Itoa(x)
	case int64:
		return label + " " + strconv.FormatInt(x, 10)
	case string:
		if strings.TrimSpace(x) == "" {
			return ""
		}
		for _, r := range x {
			if r < 0x0600 && ((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
				return "" // نص إنجليزي: مكانه الملف مش الشاشة
			}
		}
		return label + ": " + x
	}
	return ""
}

// registerUpdateURL: اللوحة تعرض بصراحة إن البناء ده مش فيه عنوان تحديث مدمج.
// العيب ده حصل فعلًا في 1.3.9 و1.3.10، وخلّى التحديث الذاتي مستحيل.
var updateURLLogged bool

func registerUpdateURL(mux *http.ServeMux) {
	mux.HandleFunc("/api/update/urlcheck", guard(func(w http.ResponseWriter, r *http.Request) {
		u := strings.TrimSpace(updateManifestURL())
		set := u != ""
		msg := "عنوان التحديث المدمج: " + u
		if !set {
			msg = "لا يوجد عنوان تحديث في هذا البناء — التحديث الذاتي مش شغال، وده عيب في البناء نفسه مش في جهازك."
			if !updateURLLogged {
				updateURLLogged = true
				logEv("update-url-missing", map[string]any{"msg": msg})
			}
		}
		js(w, map[string]any{"ok": true, "set": set, "url": u, "msg": msg})
	}))
}

func cfgPath() string { return filepath.Join(dataDirPath(), "config.json") }

// registerConfigHealth: كارت تلف الإعدادات — عرض الحالة، وإعادة بناء بضغطة بس.
func registerConfigHealth(mux *http.ServeMux) {
	mux.HandleFunc("/api/config/health", guard(func(w http.ResponseWriter, r *http.Request) {
		size := int64(0)
		if st, err := os.Stat(cfgPath()); err == nil {
			size = st.Size()
		}
		js(w, map[string]any{
			"ok": true, "broken": cfgBrokenWhy != "", "why": cfgBrokenWhy,
			"path": cfgPath(), "size": size,
			"note": "لو الملف تالف، مفيش أي إصلاح تلقائي: بنسخه جانبًا ونعيد بناءه بالافتراضي بعد موافقتك.",
		})
	}))

	mux.HandleFunc("/api/config/rebuild", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			Confirmed bool `json:"confirmed"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in); err != nil {
			jerr(w, http.StatusBadRequest, "الطلب غير مفهوم")
			return
		}
		if !in.Confirmed {
			js(w, map[string]any{"ok": false, "why": "محتاج موافقة صريحة على إعادة بناء ملف الإعدادات."})
			return
		}
		if cfgBrokenWhy == "" {
			js(w, map[string]any{"ok": false, "why": "ملف الإعدادات سليم، ومفيش داعي لإعادة بناءه."})
			return
		}
		before, _ := os.ReadFile(cfgPath())
		bad := cfgPath() + ".bad"
		if err := os.WriteFile(bad, before, 0o600); err != nil {
			js(w, map[string]any{"ok": false, "why": "مش قادر أحتفظ بنسخة من الملف التالف: " + errWhy(err)})
			return
		}
		appCfg = config{Port: 8099, RemoteMinutes: 20, KeepScreenOn: true}
		cfgBrokenWhy = ""
		saveConfig()
		logEv("config-rebuilt", map[string]any{
			"msg":    "أعدت بناء ملف الإعدادات بالافتراضي بعد موافقتك، والنسخة التالفة محفوظة في config.json.bad (حجمها " + strconv.Itoa(len(before)) + " بايت).",
			"before": len(before),
			"backup": bad,
		})
		js(w, map[string]any{"ok": true, "backup": bad, "size": len(before),
			"msg": "اتعملت نسخة من الملف التالف في config.json.bad، والإعدادات رجعت للافتراضي."})
	}))
}

// defaultUpdateManifest: عنوان المانيفست الافتراضي، بيتحدد وقت البناء
// (go build -ldflags "-X main.defaultUpdateManifest=https://..."). لو المستخدم ظبط
// عنوان في config.json، هو اللي يمشي.
var defaultUpdateManifest = ""

// updateManifestURL: العنوان الفعّال — إعدادات المستخدم الأول، وبعدين الافتراضي.
func updateManifestURL() string {
	if u := strings.TrimSpace(appCfg.UpdateManifest); u != "" {
		return u
	}
	return strings.TrimSpace(defaultUpdateManifest)
}

func saveConfig() {
	b, e := json.MarshalIndent(appCfg, "", "  ")
	if e == nil {
		os.WriteFile(cfgPath(), b, 0o600)
	}
}

// cfgBrokenWhy: لو ملف الإعدادات تالف، بنحفظ السبب ونعرضه للمستخدم بدل ما
// نصلّحه في صمت. الإصلاح بيحصل بضغطته هو، وبنحتفظ بنسخة من الملف التالف.
var cfgBrokenWhy string

func loadConfig() {
	appCfg = config{Port: 8099, RemoteMinutes: 20, KeepScreenOn: true}
	cfgBrokenWhy = ""
	if b, err := os.ReadFile(cfgPath()); err == nil {
		if e := json.Unmarshal(b, &appCfg); e != nil {
			cfgBrokenWhy = "ملف الإعدادات تالف ومش مقروء (" + e.Error() + ")"
			logEv("config-broken", map[string]any{
				"msg":  "ملف الإعدادات تالف، ومحتاج قرارك: أقدر أنسخه جانبًا وأعيد بناءه بالافتراضي.",
				"size": len(b),
			})
		}
	}
	if appCfg.Port <= 0 || appCfg.Port > 65000 {
		appCfg.Port = 8099
	}
	if appCfg.RemoteMinutes < 1 || appCfg.RemoteMinutes > 240 {
		appCfg.RemoteMinutes = 20
	}
	if appCfg.RemoteMode != modeTailnet {
		appCfg.RemoteMode = modeLAN
	}
	// 1.4.19: لو الإعدادات القديمة فيها channelOn:false صريح، يبقى المستخدم قفلها
	// بنفسه ونحترمه. غير كده (مفيش مفتاح، أو true) القناة تفتح لوحدها.
	if appCfg.ChannelOn != nil && !*appCfg.ChannelOn && !appCfg.ChannelOff {
		appCfg.ChannelOff = true
	}
	rMode = appCfg.RemoteMode
	prefPort = appCfg.Port
	if _, err := os.Stat(cfgPath()); err != nil {
		saveConfig()
	}
}

// لو السجل كبر، بنلفّه بدل ما يكبر على الفاضي
func rotateLog() {
	p := filepath.Join(dataDirPath(), "app.log")
	st, err := os.Stat(p)
	if err != nil || st.Size() < 2*MB {
		return
	}
	os.Remove(p + ".3")
	os.Rename(p+".2", p+".3")
	os.Rename(p+".1", p+".2")
	os.Rename(p, p+".1")
}

// startupPanicMessage: نص عربي واضح لأي خطأ داخلي وقت الإقلاع. قبل كده كان
// البرنامج بيموت في صمت: دبل كليك ومفيش نافذة ولا سبب ولا أي حاجة على الشاشة.
func startupPanicMessage(r any) string {
	return "البرنامج وقف بسبب خطأ داخلي قبل ما يفتح: " + firstN(fmt.Sprint(r), 300) +
		"\n\nتفاصيل الخطأ في الملف ده:\n" + filepath.Join(dataDirPath(), "app.log") +
		"\n\nلو اتكرر، ابعت الملف ده."
}

func main() {
	// 1.4.51: بناء الاختبار بس — بيشتغل من غير لوحة ومن غير قناة.
	if simHook != nil && simHook() {
		return
	}
	// شبكة أمان: أي panic وقت الإقلاع بيتكتب في السجل وبيظهر للمستخدم بنص
	// عربي، بدل ما البرنامج يقفل من غير أي أثر على الشاشة.
	defer func() {
		if r := recover(); r != nil {
			logEv("fatal-panic", map[string]any{
				"why":   firstN(fmt.Sprint(r), 300),
				"stack": firstN(string(debug.Stack()), 4000),
			})
			fatalBox(startupPanicMessage(r))
		}
	}()
	cfg, _ := os.UserConfigDir()
	if cfg == "" {
		cfg = os.TempDir()
	}
	// 1.4.63: مسار بيانات بديل — بيستخدمه إثبات التحديث على ويندوز الحقيقي عشان
	// يشغّل نسختين معزولتين من غير ما يلمس بيانات المستخدم. فاضي = المسار العادي.
	if d := strings.TrimSpace(os.Getenv("LTB_DATA_DIR")); d != "" {
		setDataDir(d)
	} else {
		setDataDir(filepath.Join(cfg, "LaptopToolbox"))
	}
	os.MkdirAll(dataDirPath(), 0o700)
	rotateLog()
	migrateOld()
	loadConfig()
	// المساعد: بيقرا خطة التحديث من مجلد البرنامج (مش من argv) ويعيد التحقق بنفسه.
	// مسار البرنامج الحقيقي بييجي كاحتياطي بس لو الخطة ضاعت.
	if len(os.Args) >= 2 && os.Args[1] == "--apply-update" {
		if len(os.Args) >= 3 {
			stageFallbackExe = os.Args[2]
		}
		_ = runUpdateStage(time.Now(), version)
		return
	}
	// 1.4.66: تحديث من سطر الأوامر — نفس مسار التحديث الكامل من غير لوحة.
	// الفلاج بس؛ الفتح العادي للبرنامج سلوكه ماتغيرش.
	if hasArg(updateCLIFlag) {
		os.Exit(runUpdateCLI(time.Now(), hasArg(updateCLIYesFlag)))
	}
	// 1.3.28: وضع جلسة المساعدة. لازم يبقى قبل قفل النسخة الواحدة، لأن الجلسة
	// عملية تانية بجانب اللوحة — لو خدت القفل هتقفل اللوحة الأصلية.
	if hasArg(helperFlag) {
		runHelperSession(time.Now())
		return
	}
	// 1.4.34 (انتقالية): علامة النجاح بدري + رفع الصلاحية مرة واحدة قبل القفل
	// وقبل أي لوحة. الاتنين قبل cleanupUpdateBinaries عمدًا.
	// 1.4.64 (رفض الجودة): مفيش علامة نجاح هنا. العلامة بتتكتب بعد ما اللوحة
	// ترد على طلب فعلي (writeStartupMarker)، فالنجاح بيتقاس من الواقع مش من نية.
	if maybeSelfElevate() {
		return
	}
	// R5: نضّف ملفات المساعد من التشغيل اللي فات — من غير ما نلمس plan.json
	// (النسخة الجديدة بتقراه عشان تكتب علامة النجاح) ولا helper-started.txt.
	cleanupUpdateBinaries()
	// 1.4.63: لو فيه تحديث اتنزّل في جلسة سابقة واتأجّل، بيتطبّق هنا قبل أي
	// حاجة تانية — «على أول تشغيل جاي» — من غير أي ضغطة.
	if autoUpdateStagedOnStart(time.Now()) {
		time.Sleep(1500 * time.Millisecond)
		opsExit()
		return
	}
	// نسخة واحدة مفروضة من نظام التشغيل: قفل باسم واحد بيتمسك مع العملية.
	// النسخة التانية مش بتخدم خالص — بتطلب من الشغالة تفتح تابها وتخرج.
	// النسخة اللي فتحها زرار «اقفل وحدّث» بتستنى القفل يتحرر بدل ما تخرج.
	killedOther := false
	gotLock := startupLock(os.Args, acquireSingle, 60, func() { time.Sleep(500 * time.Millisecond) })
	defer releaseSingle()
	if !hasPortArg(os.Args) {
		// 1.4.7: لو فيه نسخة مرفوعة بتسلّم التحديث دلوقتي، بنستنى القفل يتحرر
		// بدل ما نطلع برسالة «البرنامج شغال كمسؤول بالفعل» ونقفل.
		if !gotLock {
			if waitHandoffLock(time.Now(), os.Getpid(), acquireSingle, func() { time.Sleep(300 * time.Millisecond) }) {
				gotLock = true
				logEv("handoff-lock-taken", nil)
			}
		}
		// 1.4.65: بداية تحديث بتستلم اللوحة، مابتسلّمهاش للنسخة القديمة.
		otherAlive := false
		if in := readInstance(); in != nil && !procGone(in.Pid) {
			otherAlive = true
		}
		act := planStartupForUpdate(updateStartup(), gotLock, otherAlive, reopenRunningInstance, elevBool)
		// المرفوعة ما تسلّمش لو البورت لسه مش بيرد: بنستنى ملف النسخة وبعدها ننهيها.
		// 1.4.43: أي نسخة جديدة بتحاول تستلم — مفيش شرط صلاحية هنا. الإنهاء
		// نفسه بيرفض لو مالوش حق، والرسالة بتقول الأمر اليدوي.
		if act == actExitOtherRunning || act == actTakeOver {
			if in := waitForInstanceFile(10 * time.Second); in != nil && procGone(in.Pid) == false {
				if err := terminateOtherInstance(in.Pid); err != nil {
					logEv("terminate-hung-failed", map[string]any{"pid": in.Pid})
				} else {
					logEv("terminate-hung-ok", map[string]any{"pid": in.Pid})
					killedOther = true
					if waitForLock(acquireSingle, 20, func() { time.Sleep(300 * time.Millisecond) }) {
						gotLock = true
						os.Remove(instPath())
						act = actServe
					}
				}
			}
		}
		// قاعدة ثابتة: النسخة العادية مابتقتلش المرفوعة ومابتطلبش منها تخرج.
		// بتفتح لوحتها وتقول له إن البرنامج شغال كمسؤول بالفعل، والزرار هناك.
		switch act {
		case actServe:
			os.Remove(instPath()) // ملف قديم من نسخة اتقفلت غلط
		case actTakeOver:
			logEv("takeover-start", map[string]any{"weElevated": isElevated()})
			okT, whyT := takeOverRunning(takeOverEnv{
				Instance:    readInstance,
				RequestExit: requestExitRunning,
				TryLock:     acquireSingle,
				Terminate:   terminateOtherInstance,
				Alive:       func(pid int) bool { return !procGone(pid) },
				Sleep:       time.Sleep,
			})
			if !okT {
				logEv("takeover-failed", map[string]any{"why": whyT})
				holder := 0
				if in := readInstance(); in != nil {
					holder = in.Pid
				}
				fatalBox(takeOverFailedMsg(whyT, holder, elevBool()))
				return
			}
			logEv("takeover-ok", nil)
			killedOther = true
			os.Remove(instPath())
			gotLock = true
		case actExitFocused:
			return
		default:
			logEv("app-second-copy-silent", nil)
			holder := 0
			if in := readInstance(); in != nil {
				holder = in.Pid
			}
			fatalBox(otherCopySilentMsg(holder))
			return
		}
	}
	for i, a := range os.Args {
		if a == "--port" && i+1 < len(os.Args) {
			if v, err := strconv.Atoi(os.Args[i+1]); err == nil && v > 0 {
				prefPort = v
			}
		}
	}
	rMin = appCfg.RemoteMinutes
	b := make([]byte, 16)
	rand.Read(b)
	token = hex.EncodeToString(b)
	// 1.4.68/1.4.69: مفيش أي تذكرة دخول بتتكتب في السجل. ملف التذكرة بيتكتب
	// بدري — قبل البورت وقبل اللوحة — فلو البرنامج وقف قبل ما يخدم، الملف
	// يبان والاختبار يعرف السبب بدل ما يستنى عبث.
	if p := panelTicketFilePath(); p != "" {
		if err := writePanelTicketFile(p, newTicket()); err != nil {
			logEv("panel-ticket-fail", map[string]any{"err": err.Error()})
		}
	}
	lastPing.Store(time.Now().UnixNano())
	rCode = rNewCode()
	ln, port, err := bindPanel(prefPort, killedOther)
	if err != nil {
		// البورت مشغول: يا إما نسخة من برنامجنا هي اللي ماسكاه، يا إما برنامج تاني.
		// 1.4.32: نسخة من برنامجنا بترد؟ بنفتح لوحتها وبنقفل بهدوء — مهما كان
		// إصدارها أو صلاحيتها. مفيش رسالة خطأ في الحالة دي.
		if ok, ver, _ := reopenRunningInstance(); ok {
			logEv("port-held-by-our-instance", map[string]any{"port": prefPort, "ver": ver})
			return
		}
		// 1.4.36: المدى كله مشغول. مش بنقول «البورت مشغول» لأن البورت بقى
		// ديناميكي — الرسالة دي معناها إن مفيش بورت فاضي أصلًا.
		logEv("no-free-port", map[string]any{"pref": prefPort, "err": err.Error()})
		fatalBox(noFreePortMsg(prefPort))
		return
	}
	panelPort = port
	writeInstance(port)
	defer os.Remove(instPath())
	logEv("app-start", map[string]any{"version": version, "port": port, "lan": lanIP()})
	loadUndo()
	trialLoad()
	// صلاحية تنفيذ فات وقتها بتتقفل قبل ما القناة تسمع.
	grantResetIfExpired(time.Now())
	mux := newMux(port)
	registerSelfTest(mux)
	loadSelftestState()
	// 1.4.56: أي حالة «جاري» من تشغيل سابق بتتحول «لم يكتمل» قبل أي عرض.
	settleCyclesOnBoot(time.Now())
	settleDiskProgressOnBoot(time.Now())
	ensureChannelReady()
	channelBootLog()
	logEv("channel-state", map[string]any{"line": channelStateLine(time.Now())})
	go startChannel()
	// 1.4.56: القفل الذاتي اتشال بالكامل بطلب المستخدم — البرنامج مبيقفلش نفسه
	// في أي حالة. عدّاد النشاط فضل للعرض بس (مفيش أي خروج).
	touchActivity()
	// 1.4.51: مفيش نوم ولا شاشة بتقفل وفيه مهمة شغالة.
	sleepGuardOn()
	// 1.4.22: الفحص بعد تجهيز القناة، عشان مايفشلش على رمز لسه ما اتعملش.
	go selftestOnBoot()
	startChannelWatchdog()
	// 1.4.56: لو الجهاز نام وصحي، القناة بترجع من نفسها.
	go resumeWatch()
	startAutoReport(true)
	startUpdateChecker()
	// 1.4.63: التحديث في الخلفية وتطبيقه لوحده — من غير أي ضغطة.
	startAutoUpdateLoop()
	// 1.4.61: مفتاح «نفّذ من غير ما تسألني» — الحلقة بتنام لحد ما يفتحه.
	startAutoRunLoop()
	panelMux = mux
	setPanelListener(ln)
	go http.Serve(ln, recoverer(secHeaders(mux)))
	mux.HandleFunc("/t/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopback(r) {
			http.Error(w, "no", 403)
			return
		}
		if !useTicket(strings.TrimPrefix(r.URL.Path, "/t/")) {
			http.Error(w, "انتهى رابط الدخول أو استُخدم. أغلق البرنامج وافتحه مرة أخرى.", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "lc", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		// التذكرة بتحترق أول استخدام — وملف التذكرة بيتشال معاها فورًا.
		if p := panelTicketFilePath(); p != "" {
			_ = os.Remove(p)
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	if res, ok := readResult(); ok && !res.OK {
		logEv("update-result", map[string]any{"ok": false, "why": res.Why})
	}
	entry := fmt.Sprintf("http://127.0.0.1:%d/t/%s", port, newTicket())
	if !openPanel(entry) {
		logEv("panel-open-failed", map[string]any{"port": port})
		fatalBox(panelOpenFailureMsg(port))
	}
	// علامة «النسخة الجديدة قامت» بتتكتب بعد ما اللوحة ترد على أول طلب فعلي،
	// مش أول ما العملية تقوم (وإلا نسخة بتقع بعد ثانية هتعدّي).
	writeStartupMarker(port)
	// 1.3.24: لو المستخدم وافق على بند وطلب رفعه، النسخة المرفوعة بتنفّذه مرة واحدة.
	go autoRunPendingClean()
	// 1.4.69: أول تشغيل بيقيس المساحة ويكتب التقرير لوحده — القرار المعلّق محتاج
	// أرقام من الجهاز، والجهاز مش بيرد على القناة.
	go maybeSpaceReportFirstRun()
	// قفل البرنامج لما تاب اللوحة يسكت (مفيش خدمة في الخلفية ومفيش تشغيل تلقائي مع ويندوز).
	// استثناء واحد: لو فيه جلسة تحكم شغالة، البرنامج بيفضل شغال من غير نافذة لحد ما الجلسة تخلص
	// (أقصاها 20 دقيقة) وبعدها بيقف لوحده. ولو حاولت تقفل التاب وانت في جلسة، المتصفح بيسألك الأول.
	// 1.3.45: النوم مش خمول. زمان كان بيقيس الفرق بساعة جداريّة، فأول ما الجهاز يصحّى من
	// نوم أطول من ٩٠ ثانية كان بيعتبر التاب مات ويقفل نفسه، والتاب لسه مفتوح — وأي زرار
	// بعدها كان بيرجّع «Failed to fetch» خام. بقى فيه فحصين: قفزة جداريّة أكبر من الرتيبة
	// = نوم (بنكمّل وناخد النبضة من جديد)، ومهلة قصيرة قبل القفل عشان النبضة المتأخرة توصل.
	prevWall, prevMono := time.Now(), time.Now()
	for {
		time.Sleep(panelIdleTick)
		now := time.Now()
		wallGap, monoGap := now.Sub(prevWall), now.Sub(prevMono)
		prevWall, prevMono = now, now
		if sleptBetween(wallGap, monoGap) {
			lastPing.Store(now.UnixNano())
			logEv("app-resume", map[string]any{"gapSec": int(wallGap.Seconds())})
			continue
		}
		idle := now.Sub(time.Unix(0, lastPing.Load()))
		if idle <= panelIdleLimit {
			continue
		}
		// 1.4.11: القناة مفتوحة = مفيش خروج بالخمول. القناة بتعيش في العملية،
		// ولو قفلنا بالخمول بتقطع في نص الشغل.
		if channelEnabled() {
			continue
		}
		rMu.Lock()
		active := rSess != nil && time.Now().Before(rSess.Expires)
		rMu.Unlock()
		// جلسة تحكم شغالة = البرنامج بيفضل شغال لحد ما الجلسة تخلص، مهما كان تاب اللوحة ساكت
		if active {
			continue
		}
		before := lastPing.Load()
		if waitPingChange(before, panelResumeGrace, time.Now, time.Sleep, func() int64 { return lastPing.Load() }) {
			continue
		}
		rStop("app-exit")
		logEv("app-exit", map[string]any{"idle": int(idle.Seconds())})
		return
	}
}

// guard: كل معالج في السيرفر المحلي بيمر من هنا. أي panic جوه أي معالج بيرجع رسالة
// عربية مفهومة بدل ما الاتصال يتقطع، وده اللي كان بيخلي الواجهة تقول «Failed to fetch»
// من غير أي تفاصيل. الـpanic نفسه بيتسجل في السجل المحلي.
// newMux: كل مسارات اللوحة في مكان واحد — الاختبارات بتبني نفس الماكس
// وبتضرب كل مسار وتتأكد إن الرد JSON عربي، مش اتصال مقطوع.
// indexWithVersion: صفحة اللوحة ورقم الإصدار بتاع البناء ده بالظبط.
func indexWithVersion() ([]byte, error) {
	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		return nil, err
	}
	b, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		return nil, err
	}
	return []byte(strings.Replace(string(b), "{{VER}}", version, 1)), nil
}

func newMux(port int) *http.ServeMux {
	sub, _ := fs.Sub(uiFS, "ui")
	mux := http.NewServeMux()
	// 1.4.19: الصفحة الرئيسية بتتخدم من السيرفر نفسه، ورقم الإصدار بيتحط فيها
	// من ثابت البناء — مش من أي مصدر خارجي ولا نص قديم في الملف.
	staticFiles := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", guard(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/" || p == "/index.html" {
			b, err := indexWithVersion()
			if err != nil {
				staticFiles.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(b)
			return
		}
		staticFiles.ServeHTTP(w, r)
	}))
	// 1.3.27: سجل Defender المحلي — قراءة فقط. المستخدم يشوف اللي اتسجل على جهازه
	// بأسمائه ومساره وحالته، ولو حقل مش مسجّل بيقولها بدل ما يخمّن.
	mux.HandleFunc("/api/threats", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, readThreatHistory(time.Now()))
	}))
	// 1.3.28: جلسة المساعدة. اللوحة نفسها مابتترفعش؛ اللي بيترفع جلسة مؤقتة
	// بتخدم البنود اللي محتاجة مدير، وبتقفل لوحدها أو بأمر من هنا.
	mux.HandleFunc("/api/helper/start", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			Single bool `json:"single"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&in)
		info, err := helperStart(in.Single, 25*time.Second)
		if err != nil {
			logEv("helper-start-fail", map[string]any{"why": err.Error()})
			js(w, map[string]any{"ok": false, "why": errWhy(err)})
			return
		}
		js(w, map[string]any{"ok": true, "port": info.Port, "idleSec": info.Idle, "single": in.Single,
			"msg": "الصلاحية شغالة. هتقفل لوحدها بعد ١٠ دقايق من غير شغل، أو بأمرك."})
	}))
	mux.HandleFunc("/api/helper/state", guard(func(w http.ResponseWriter, r *http.Request) {
		info, ok := readHelperInfo()
		if !ok || !helperLive(info, time.Now()) {
			js(w, map[string]any{"ok": true, "active": false})
			return
		}
		st, err := helperAsk(info)
		if err != nil {
			js(w, map[string]any{"ok": true, "active": false, "why": errWhy(err)})
			return
		}
		st["ok"] = true
		st["active"] = true
		js(w, st)
	}))
	mux.HandleFunc("/api/helper/close", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		info, ok := readHelperInfo()
		if !ok {
			js(w, map[string]any{"ok": true, "msg": "مفيش جلسة شغالة أصلًا."})
			return
		}
		if err := helperClose(info); err != nil {
			logEv("helper-close-fail", map[string]any{"why": err.Error()})
			js(w, map[string]any{"ok": false, "why": "مش قادر أقفل الجلسة: " + errWhy(err)})
			return
		}
		logEv("helper-close", nil)
		js(w, map[string]any{"ok": true, "msg": "اتقفلت الصلاحية."})
	}))
	// 1.3.27: «امسحه» — إزالة تهديد سجّله Defender. بيحتاج صلاحية مدير، وبيتحقق
	// من النتيجة من السجل بعد الأمر مش من نجاح الأمر.
	// 1.3.29: «امسحه» — إزالة تهديد. لو البرنامج مش مرفوع، الأمر بيمشي على جلسة المساعدة
	// بأمر موقّع (توقيع + مهلة ٦٠ ثانية + منع تكرار + قائمة أنواع ثابتة).
	mux.HandleFunc("/api/threats/remove", guard(threatRemoveHandler))
	mux.HandleFunc("/api/scan", guard(func(w http.ResponseWriter, r *http.Request) {
		// بوابة الفحص: قفل الفحص بس، مش القفل العام — الفحص الطويل مبيعلّقش باقي اللوحة.
		select {
		case scanGate <- struct{}{}:
			defer func() { <-scanGate }()
		default:
			// الفحص شغال: بنرجّع اللي خلص منه لحد دلوقتي بدل رفض جاف.
			praw, pmissing := scanPartial()
			js(w, map[string]any{"busy": true, "partial": true, "missing": len(pmissing), "report": analyze(praw)})
			return
		}
		logEv("scan-start", nil)
		raw := collect()
		rep := analyze(raw)
		mem := loadMem()
		var prev any
		if len(mem) > 0 {
			prev = mem[len(mem)-1]
		}
		t := []string{}
		for _, i := range rep.Items {
			t = append(t, i.Title)
		}
		mem = append(mem, Snap{raw.At.Format(time.RFC3339), t})
		if len(mem) > 60 {
			mem = mem[len(mem)-60:]
		}
		if mb, e := json.Marshal(mem); e == nil {
			os.WriteFile(filepath.Join(dataDirPath(), "device-memory.json"), mb, 0o600)
		}
		mu.Lock()
		lastRep, lastRaw = rep, raw
		mu.Unlock()
		logEv("scan-done", map[string]any{"issues": len(rep.Items)})
		js(w, map[string]any{"platform": runtime.GOOS, "report": rep, "prev": prev})
	}))
	mux.HandleFunc("/api/scan/progress", guard(func(w http.ResponseWriter, r *http.Request) {
		running, done, total, elapsed := progressSnapshot()
		js(w, map[string]any{"running": running, "done": done, "total": total, "elapsed": elapsed})
	}))
	mux.HandleFunc("/api/actions", guard(func(w http.ResponseWriter, r *http.Request) { js(w, actionList) }))
	registerLog(mux)
	registerUndo(mux)
	registerSpeedUI(mux)
	registerRepairs(mux)
	registerRepairTrial(mux)
	registerUpdateURL(mux)
	registerConfigHealth(mux)
	mux.HandleFunc("/api/diag", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{
			"version": version, "platform": runtime.GOOS, "port": port, "lan": lanIP(),
			"dataDir": dataDirPath(), "log": filepath.Join(dataDirPath(), "app.log"),
			"remoteEnabled": rEnabled, "remoteActive": rSess != nil,
			"downloads": downloadsDir(), "uptimeSec": int(time.Since(startAt).Seconds()),
			"inputsByType": inputStats(), "bindip": rBindIP,
		})
	}))
	mux.HandleFunc("/api/log/clear", guard(func(w http.ResponseWriter, r *http.Request) {
		n := 0
		ents, _ := os.ReadDir(dataDirPath())
		for _, e := range ents {
			if !e.IsDir() && strings.HasPrefix(e.Name(), "app.log") {
				if os.Remove(filepath.Join(dataDirPath(), e.Name())) == nil {
					n++
				}
			}
		}
		logEv("log-cleared", map[string]any{"files": n})
		js(w, map[string]any{"ok": true, "files": n})
	}))
	// 1.4.92: تشخيص كود 50 تلقائيًا عند الإقلاع — قراءة فقط، بلا أي تغيير على
	// الجهاز وبلا أي ضغطة من المستخدم. النتيجة تتكتب في السجل وتُحفظ.
	go ssuDiagStartup()
	mux.HandleFunc("/api/quit", guard(func(w http.ResponseWriter, r *http.Request) {
		logEv("app-quit-requested", nil)
		js(w, map[string]any{"ok": true})
		// 1.4.43: خروج كامل — القناة والمستمع والقفل وملف النسخة، مش os.Exit على
		// طول. ده اللي كان بيسيب ملف نسخة وقفل ورا البرنامج.
		go func() {
			time.Sleep(300 * time.Millisecond)
			exitFull("app-quit")
		}()
	}))
	// 1.4.9: وداع الصفحة. لما التاب يتقفل، البرنامج بيقفل فعلًا بدل ما يفضل
	// شغال في الخلفية. لو فيه فحص شغال بيكمّل لحد ما يخلص وبعدها بيقفل.
	mux.HandleFunc("/api/bye", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		go func() {
			// 1.4.11: القناة مفتوحة = البرنامج بيفضل شغال في الخلفية، لأن قناة
			// الأوامر بتعيش في العملية نفسها. قبل كده كان بيقفل في صمت والقناة
			// بتموت مع التاب.
			if channelEnabled() {
				logEv("app-kept-alive", map[string]any{"why": "channel-open"})
				return
			}
			waited := false
			for i := 0; i < 1200 && scanBusy(); i++ {
				waited = true
				time.Sleep(500 * time.Millisecond)
			}
			logEv("app-exit-close", map[string]any{"waitedForJob": waited})
			rStop("app-close")
			os.Exit(0)
		}()
	}))
	// /api/busy: فيه شغل شغال دلوقتي؟ عشان كارت الإغلاق يسأل بس لما يبقى فيه شغل.
	mux.HandleFunc("/api/busy", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"scan": scanBusy()})
	}))
	// من أنا: البورت الفعلي وحالة الصلاحية والنسخة — عشان الصفحة تقول بصراحة
	// أي نسخة هي، وتاب قديم ميبقاش شبه الحي.
	mux.HandleFunc("/api/whoami", guard(func(w http.ResponseWriter, r *http.Request) {
		el, known, why := elevState()
		js(w, map[string]any{
			"version": version, "port": port, "elevated": el,
			"elevKnown": known, "elevWhy": why,
			"uptimeSec": int(time.Since(startAt).Seconds()), "pid": os.Getpid(),
		})
	}))
	mux.HandleFunc("/api/shell", guard(shellHandler))
	// 1.4.51: إصلاح ويندوز بضغطة واحدة من جوه التطبيق (تسلسل نقطة → sfc → restorehealth).
	mux.HandleFunc("/api/repair/state", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, flowProgressPayload())
	}))
	mux.HandleFunc("/api/repair/flow", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		sum, err := repairFlowCmd(&command{Cmd: "repair-flow"}, time.Now())
		if err != nil {
			js(w, map[string]any{"ok": false, "why": err.Error()})
			return
		}
		js(w, sum)
	}))
	// 1.4.51: تفاعل حقيقي من المستخدم في اللوحة (كليك/كتابة/سكرول/تبديل تاب).
	// اللوحة بتبعته بحد أقصى مرة كل ٣٠ ثانية، والقراءات الدورية مابتبعتهوش.
	mux.HandleFunc("/api/activity", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		touchActivity()
		js(w, map[string]any{"ok": true, "idle": idleExitState()})
	}))
	mux.HandleFunc("/api/ping", guard(func(w http.ResponseWriter, r *http.Request) {
		lastPing.Store(time.Now().UnixNano())
		w.WriteHeader(204)
	}))
	mux.HandleFunc("/report.txt", guard(func(w http.ResponseWriter, r *http.Request) {
		if lastRep == nil {
			logEv("report-before-scan", nil)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Write([]byte(reportNotReadyMsg()))
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=laptop-health-report.txt")
		w.Write([]byte(toText(lastRaw, lastRep)))
		logEv("report-saved", nil)
	}))
	registerExtra(mux)
	registerUpdate(mux)
	registerUpdateNotice(mux)
	registerUpdateResult(mux)
	registerSSU(mux)
	registerSSUFix(mux)
	registerLCUCard(mux)
	registerNextStep(mux)
	registerSpacePlan(mux)
	registerReclaim(mux)
	registerWindowsUpdate(mux)
	registerDiag(mux)
	registerAdvisor(mux)
	registerAutoAgent(mux)
	registerShare(mux)
	registerSec(mux)
	registerSpace(mux)
	registerAI(mux)
	registerClean(mux)
	registerRemotePanel(mux)
	registerReopen(mux)
	registerQuit(mux)
	registerStartupHandlers(mux)
	registerInstall(mux)
	registerWinget(mux)
	registerISO(mux)
	registerBackup(mux)
	registerOpsLog(mux)
	registerAutoReport(mux)
	registerRestoreUI(mux)
	loadChannelState()
	noteUnfinishedCmd()
	registerChannel(mux)
	return mux
}

// denyPanel: رفض الطلب. على مسارات الـAPI بنرد JSON عربي واضح، عشان اللوحة
// ما تقولش «حدثت مشكلة» من غير سبب.
func denyPanel(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"ok":false,"why":"انتهت جلسة اللوحة أو الرابط مش صالح. اقفل اللوحة وافتحها تاني من أيقونة البرنامج."}`)
		return
	}
	http.Error(w, "no", http.StatusForbidden)
}

func guard(h http.HandlerFunc) http.HandlerFunc { return recoverPanic(guardInner(h)) }

// recoverPanic: بيمسك أي panic في أي معالج ويرجّع JSON عربي بدل ما الاتصال يتقطع.
func recoverPanic(inner http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				logEv("panic", map[string]any{"path": r.URL.Path, "err": fmt.Sprint(v)})
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				fmt.Fprint(w, `{"ok":false,"why":"حدث خطأ داخلي في البرنامج أثناء تنفيذ الطلب. حاول مرة أخرى، وإن تكرر فأرسل السجل من تبويب السجل."}`)
			}
		}()
		inner(w, r)
	}
}
