package main

// 1.4.81: تفضية المساحة بخطوات كبيرة — الإسبات، MSOCache، وملف الترحيل.
//
// سبكي وافق على التلاتة بالاسم. كل واحدة:
//   - بتتقاس قبل (الحجم الحقيقي، ومش مقاس = «مش مقاس» مش صفر).
//   - بتتقاس بعد (الفاضي على قرص النظام، والفرق).
//   - بتتنفّذ من مسار موافقة واحد (/api/reclaim/run بموافقة صريحة + صلاحية مدير).
//   - مابتلمسش D غير في ملف الترحيل، وده مذكور في نص الكارت نفسه.
//
// حدود متعمّدة: مفيش أي برنامج بيتشال من هنا. ده قرار سبكي واحد واحد.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// reclaimAction: خطوة تفضية واحدة.
type reclaimAction struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Why         string `json:"why"`
	NeedsReboot bool   `json:"needsReboot"`
	WritesD     bool   `json:"writesD"`
	Warn        string `json:"warn"`
	Bytes       int64  `json:"bytes"`
	Measured    bool   `json:"measured"`
	Done        bool   `json:"done"` // الخطوة معمولة أصلًا على الجهاز
	MeasureWhy  string `json:"measureWhy,omitempty"`
}

// reclaimActionsList: التلاتة اللي سبكي وافق عليهم — مفيش غيرهم.
func reclaimActionsList() []reclaimAction {
	letter := sysDriveLetter()
	return []reclaimAction{
		{ID: "hibernate-off", Name: "إطفاء الإسبات (hiberfil.sys)",
			Why:         "بيفضّي ملف الإسبات على " + letter + "، والمساحة بتتحرر على طول.",
			NeedsReboot: false, WritesD: false,
			Warn: "بيوقف «الإسبات» و«البدء السريع» مع بعض، فالفتح بعد إطفاء الجهاز هيبقى أبطأ شوية. الرجوع: powercfg /h on."},
		{ID: "msocache", Name: "مسح MSOCache (كاش مثبّت أوفيس)",
			Why:         "مجلد إصلاح أوفيس على " + letter + "، ومساحته بتتحرر على طول.",
			NeedsReboot: false, WritesD: false,
			Warn: "الحذف نهائي: أي إصلاح أو تحديث لأوفيس بعد كده ممكن يطلب مصدر التثبيت (فلاشة أو ISO)."},
		{ID: "pagefile-d", Name: "نقل ملف الترحيل إلى D",
			Why:         "ملف الترحيل بياخد مساحة كبيرة على " + letter + "، ونقله لـD بيفضّيها.",
			NeedsReboot: true, WritesD: true,
			Warn: "ده الوحيد اللي بيكتب على D. التغيير مابياخدش مفعول غير بعد ريستارت، والمساحة بتتحرر بعد الريستارت مش قبله. ولو D مش متاح عند الإقلاع، ويندوز بيشتكي."},
	}
}

// reclaimPlan: الأوامر والمسارات الفعلية لبند واحد. التنفيذ بياخد من هنا،
// والاختبار بيحرس نفس القيمة دي — مش علامة ولا نص.
type reclaimPlan struct {
	Commands []string
	Paths    []string
}

// reclaimPlanFor: كل حاجة البند بيكتبها أو بيمسحها، بالحرف.
func reclaimPlanFor(id string) reclaimPlan {
	letter := sysDriveLetter()
	switch id {
	case "hibernate-off":
		return reclaimPlan{
			Commands: []string{"powercfg /h off"},
			Paths:    []string{letter + `:\hiberfil.sys`},
		}
	case "msocache":
		return reclaimPlan{
			Paths: []string{letter + `:\MSOCache`},
		}
	case "pagefile-d":
		return reclaimPlan{
			Commands: []string{pagefileMoveScript()},
			Paths:    []string{letter + `:\pagefile.sys`, `D:\pagefile.sys`},
		}
	}
	return reclaimPlan{}
}

// pagefileMoveScript: نفس الخطوات الرسمية على ويندوز ١٠/١١.
//
// 1.4.89 (ملاحظة الـQA على 1.4.88): «فيه إعداد D» مش دليل إن النقل حصل.
// السكربت القديم كان بيتأكد من D بس، وكان بيبلع فشل إزالة إعداد قرص النظام
// بـ-ErrorAction SilentlyContinue — فطلع «تم» والملف لسه متظبط على C.
// دلوقتي: الإزالة بتحصل والخطأ بيتقال، والتحقق من المصدرين (CIM + الريجستري
// اللي ويندوز بيقرا منه فعلًا)، والرد بيرجّع العدّادات عشان الحكم يتحسب في Go.
// أي فشل بيطلّع "ERR:" + نص الاستثناء، عشان السبب يوصل للمستخدم مش فاضي.
func pagefileMoveScript() string {
	// 1.4.90: (١) D الأول ويتأكد، بعد كده (٢) يتشال إعداد C — فالجهاز مابيقعدش
	// من غير ملف ترحيل في أي لحظة. (٣) ويندوز ساعات بيمسح الإعداد كله لما
	// إعداد قرص النظام يتشال، فبنعيد D بعد الإزالة ونتحقق من المصدرين.
	// (٤) لو التحقق مش نضيف: رجوع كامل للأصل بالحرف.
	return `$ErrorActionPreference='Stop'
$reg = 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management'
$sys = "$env:SystemDrive\pagefile.sys"
$dPath = 'D:\pagefile.sys'
function Get-PfReg { @(Get-ItemProperty -Path $reg -Name PagingFiles -ErrorAction SilentlyContinue).PagingFiles | Where-Object { $_ } }
function Get-PfCim { @(Get-CimInstance Win32_PageFileSetting) }
function Add-D { if (@(Get-PfCim | Where-Object { $_.Name -like 'D:*' }).Count -eq 0) { New-CimInstance -ClassName Win32_PageFileSetting -Property @{Name=$dPath; InitialSize=[uint32]0; MaximumSize=[uint32]0} | Out-Null } }
try {
  $orig = @(Get-PfReg)
  $origAuto = (Get-CimInstance Win32_ComputerSystem).AutomaticManagedPagefile
  if ($origAuto) { (Get-CimInstance Win32_ComputerSystem) | Set-CimInstance -Property @{AutomaticManagedPagefile=$false} }
  Add-D
  $dNow = @(Get-PfCim | Where-Object { $_.Name -like 'D:*' })
  if ($dNow.Count -eq 0) { 'ERR:إعداد D مااتظبطش — مامسحتش إعداد قرص النظام' }
  else {
    $c0 = @(Get-PfCim | Where-Object { $_.Name -eq $sys })
    if ($c0.Count -gt 0) {
      try { $c0 | Remove-CimInstance -ErrorAction Stop } catch { 'ERR:إزالة إعداد قرص النظام فشلت: ' + $_.Exception.Message }
    }
    # ٢ب) ويندوز بيرجّع إعداد قرص النظام من الريجستري، فبنكتب القيمة النهائية
    # (D بس) في PagingFiles — المصدر اللي ويندوز بيقرا منه فعلًا.
    $pfNow = Get-PfReg
    $keep = @($pfNow | Where-Object { $_ -notlike "$env:SystemDrive\*" })
    if (@($keep | Where-Object { $_ -like 'D:*' }).Count -eq 0) { $keep += ($dPath + ' 0 0') }
    New-ItemProperty -Path $reg -Name PagingFiles -PropertyType MultiString -Value ([string[]]$keep) -Force | Out-Null
    $c1 = @(Get-PfCim | Where-Object { $_.Name -like "$env:SystemDrive:*" })
    if ($c1.Count -gt 0) { try { $c1 | Remove-CimInstance -ErrorAction Stop } catch {} }
    Add-D
    $c2 = @(Get-PfCim | Where-Object { $_.Name -like "$env:SystemDrive:*" })
    $d2 = @(Get-PfCim | Where-Object { $_.Name -like 'D:*' })
    $pf = Get-PfReg
    $pfC = @($pf | Where-Object { $_ -like "$env:SystemDrive\*" })
    $pfD = @($pf | Where-Object { $_ -like 'D:*' })
    'PF ond=' + $d2.Count + ' onc=' + $c2.Count + ' regd=' + $pfD.Count + ' regc=' + $pfC.Count
    if ($d2.Count -eq 0 -or $pfD.Count -eq 0 -or $c2.Count -gt 0 -or $pfC.Count -gt 0) {
      try {
        Get-PfCim | Where-Object { $_.Name -like 'D:*' } | Remove-CimInstance -ErrorAction Stop
        if ($orig.Count -gt 0) {
          New-ItemProperty -Path $reg -Name PagingFiles -PropertyType MultiString -Value ([string[]]$orig) -Force | Out-Null
        }
        if (@(Get-PfCim | Where-Object { $_.Name -eq $sys }).Count -eq 0) {
          New-CimInstance -ClassName Win32_PageFileSetting -Property @{Name=$sys; InitialSize=[uint32]0; MaximumSize=[uint32]0} | Out-Null
        }
        if ($origAuto) { (Get-CimInstance Win32_ComputerSystem) | Set-CimInstance -Property @{AutomaticManagedPagefile=$true} }
        'ROLLBACK onc=' + @(Get-PfCim | Where-Object { $_.Name -like "$env:SystemDrive:*" }).Count
      } catch {
        'ROLLBACK_FAIL:' + $_.Exception.Message
      }
    }
  }
} catch {
  'ERR:' + $_.Exception.Message
}`
}

// pagefileSettingsProbe (1.4.91): قراءة إعدادات ملف الترحيل من المصدرين —
// قراءة بس، عشان سطر التحقق يبقى متاح عن بُعد مش في سجل الجهاز لوحده.
func pagefileSettingsProbe() (string, error) {
	script := `$reg = 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management'
$c = @(Get-CimInstance Win32_PageFileSetting | Where-Object { $_.Name -like "$env:SystemDrive:*" })
$d = @(Get-CimInstance Win32_PageFileSetting | Where-Object { $_.Name -like 'D:*' })
$pf = @(Get-ItemProperty -Path $reg -Name PagingFiles -ErrorAction SilentlyContinue).PagingFiles | Where-Object { $_ }
$pfC = @($pf | Where-Object { $_ -like "$env:SystemDrive\*" })
$pfD = @($pf | Where-Object { $_ -like 'D:*' })
'ond=' + $d.Count + ' onc=' + $c.Count + ' regd=' + $pfD.Count + ' regc=' + $pfC.Count`
	out, code := reclaimPSRaw(script, 60*time.Second)
	v := pagefileVerifyLine(out)
	if v == "" {
		return "", errString("مفيش رد من ويندوز (" + itoa(code) + ")")
	}
	return v, nil
}

// pagefileVerifyLine: سطر التحقق اللي السكربت بيرجّعه، للعرض في الخطوات.
func pagefileVerifyLine(out string) string {
	for _, ln := range strings.Split(out, "\n") {
		ln = strings.TrimSpace(ln)
		// السطر ممكن ييجي خام "PF ond=…" أو جوّه خطوة "تحقق ويندوز: ond=…".
		if i := strings.Index(ln, "ond="); i >= 0 {
			return ln[i:]
		}
	}
	return ""
}

// pagefileVerdict: الحكم على رد السكربت. النقل مايتحسبش ناجح إلا لو إعداد قرص
// النظام اتشال من الاتنين (CIM والريجستري) وإعداد D موجود في الاتنين.
// ده اللي بيمنع «تم» وملف الترحيل لسه متظبط على C.
func pagefileVerdict(out string) error {
	if i := strings.Index(out, "ERR:"); i >= 0 {
		why := strings.TrimSpace(out[i+4:])
		if j := strings.IndexByte(why, '\n'); j >= 0 {
			why = strings.TrimSpace(why[:j])
		}
		if why == "" {
			why = "ويندوز مارجّعش سبب"
		}
		return errString(why)
	}
	line := pagefileVerifyLine(out)
	if line == "" {
		return errString("مفيش تحقق من إعدادات ملف الترحيل في رد ويندوز")
	}
	vals := map[string]int{}
	for _, f := range strings.Fields(line) {
		kv := strings.SplitN(f, "=", 2)
		if len(kv) != 2 {
			continue
		}
		n, err := strconv.Atoi(kv[1])
		if err != nil {
			continue
		}
		vals[kv[0]] = n
	}
	for _, k := range []string{"ond", "onc", "regd", "regc"} {
		if _, ok := vals[k]; !ok {
			return errString("تحقق ملف الترحيل ناقص: " + k)
		}
	}
	// 1.4.90 (رن ويندوز حقيقي): إعداد قرص النظام في الريجستري هو اللي بيحدد
	// مكان الملف بعد الريستارت. الـCIM بيفضل فيه إعداد C طول ما الملف شغال
	// (مستحيل يتشال من غير ريستارت) — فالحكم على الإعداد، مش على الملف الشغال.
	if vals["regc"] > 0 {
		return errString("إعداد ملف الترحيل على قرص النظام لسه موجود بعد الإزالة")
	}
	if vals["ond"] == 0 || vals["regd"] == 0 {
		return errString("إعداد ملف الترحيل على D مش موجود بعد الأمر")
	}
	return nil
}

// reclaimFind: بند بالمعرّف.
func reclaimFind(id string) (reclaimAction, bool) {
	for _, a := range reclaimActionsList() {
		if a.ID == id {
			return a, true
		}
	}
	return reclaimAction{}, false
}

// reclaimOnWindows: نقطة استبدال للاختبار — القياس الحقيقي على ويندوز بس.
var reclaimOnWindows = func() bool { return runtime.GOOS == "windows" }

// reclaimPSRaw وreclaimElevated: نقاط استبدال للاختبار، عشان مسار التنفيذ
// يتحرّب بالرد الحقيقي من غير ويندوز (1.4.89).
var reclaimPSRaw = runPSRaw
var reclaimElevated = isElevated

// hibernateSize: حجم ملف الإسبات الحقيقي. نقطة استبدال للاختبار (1.4.89) عشان
// المسار السعيد (قبل > صفر → اتشال → بعد = صفر) يتحرّب من غير ويندوز.
var hibernateSize = func() (int64, string, bool) {
	letter := sysDriveLetter()
	st, err := os.Stat(letter + `:\hiberfil.sys`)
	if err != nil {
		if os.IsNotExist(err) {
			// مش موجود = الإسبات مقفول أصلًا، وده صفر مقاس.
			return 0, "", true
		}
		return 0, "مقدرتش أقرا ملف الإسبات: " + errWhy(err), false
	}
	return st.Size(), "", true
}

// reclaimMeasure: قياس البند دلوقتي — قراءة بس.
func reclaimMeasure(id string) (int64, bool, string) {
	if !reclaimOnWindows() {
		return 0, false, "القياس ده على ويندوز بس"
	}
	letter := sysDriveLetter()
	switch id {
	case "hibernate-off":
		n, why, ok := hibernateSize()
		return n, ok, why
	case "msocache":
		p := letter + `:\MSOCache`
		if _, err := os.Stat(p); err != nil {
			if os.IsNotExist(err) {
				return 0, true, ""
			}
			return 0, false, "مقدرتش أقرا المجلد: " + errWhy(err)
		}
		n, _, found := dirSize(p, 25*time.Second)
		if !found {
			return 0, false, "مقدرتش أقيس المجلد"
		}
		return n, true, ""
	case "pagefile-d":
		n, _, found := pagefileSize()
		if !found {
			return 0, false, "مقدرتش أقرا حجم ملف الترحيل"
		}
		return n, true, ""
	}
	return 0, false, "بند غير معروف"
}

// pagefileSize: حجم ملف الترحيل الحقيقي. المصدر الأول ويندوز نفسه
// (Win32_PageFileUsage.AllocatedBaseSize بالميجابايت)، لأن الملف مقفول
// ومش مضمون إن os.Stat يقراه. لو ويندوز مارجّعش، بنجرّب مسار الملف، ولو
// الاتنين فشلوا بنرجّع سبب — مش صفر.
var pagefileSize = func() (int64, string, bool) {
	return pagefileSizeNow()
}

func pagefileSizeNow() (int64, string, bool) {
	if runtime.GOOS != "windows" {
		return 0, "القياس ده على ويندوز بس", false
	}
	// الفلتر على قرص النظام بالاسم: بعد النقل الملف بيبقى على D، وممنوع
	// ناخد رقمه ونقول عليه مساحة على C.
	letter := sysDriveLetter()
	script := `$ErrorActionPreference='Stop'
$u = @(Get-CimInstance Win32_PageFileUsage | Where-Object { $_.Name -like '` + letter + `:*' })
if ($u.Count -eq 0) { 'NONE' } else { $u[0].AllocatedBaseSize }`
	out, code := runPSRaw(script, 60*time.Second)
	out = strings.TrimSpace(out)
	switch {
	case out == "NONE":
		// مفيش ملف ترحيل على قرص النظام: ده مش فشل قراءة — ده معناه إنه
		// اتنقل أو مقفول. صفر مقاس، والبند بيتعلّم «منفّذ».
		return 0, "", true
	case out == "":
		// مفيش رد من ويندوز: بنجرّب الملف نفسه قبل ما نقول مش مقاس.
		if n, ok := pagefileFileSize(); ok {
			return n, "", true
		}
		return 0, "مفيش رد من ويندوز (" + itoa(code) + ")", false
	}
	mb, err := strconv.ParseInt(strings.TrimSpace(strings.SplitN(out, "\n", 2)[0]), 10, 64)
	if err != nil || mb <= 0 {
		if n, ok := pagefileFileSize(); ok {
			return n, "", true
		}
		return 0, "رد ويندوز على حجم ملف الترحيل مش مفهوم", false
	}
	return mb * 1024 * 1024, "", true
}

// pagefileFileSize: مسار الملف كاحتياطي.
func pagefileFileSize() (int64, bool) {
	letter := sysDriveLetter()
	st, err := os.Stat(filepath.Join(letter+`:\`, "pagefile.sys"))
	if err != nil || st.IsDir() {
		return 0, false
	}
	return st.Size(), true
}

// reclaimResult: نتيجة خطوة واحدة — قبل/بعد بأرقام.
type reclaimResult struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	OK          bool     `json:"ok"`
	Before      int64    `json:"before"`
	BeforeOK    bool     `json:"beforeMeasured"`
	After       int64    `json:"after"`
	AfterOK     bool     `json:"afterMeasured"`
	Freed       int64    `json:"freed"`
	FreeBefore  int64    `json:"freeBefore"`
	FreeAfter   int64    `json:"freeAfter"`
	FreedOK     bool     `json:"freedMeasured"`
	NeedsReboot bool     `json:"needsReboot"`
	Why         string   `json:"why,omitempty"`
	Steps       []string `json:"steps"`
}

// reclaimRunOne: بينفّذ بند واحد. القراءة قبل/بعد حقيقية من القرص.
func reclaimRunOne(id string) reclaimResult {
	a, ok := reclaimFind(id)
	res := reclaimResult{ID: id, NeedsReboot: a.NeedsReboot}
	if !ok {
		res.Why = "بند غير معروف"
		return res
	}
	res.Name = a.Name
	if !reclaimOnWindows() {
		res.Why = "التنفيذ ده على ويندوز بس"
		return res
	}
	if !reclaimElevated() {
		res.Why = errNotElevated
		return res
	}
	letter := sysDriveLetter()
	freeBefore, _, freeOK := freeBytes(letter + `:\`)
	res.FreeBefore, res.FreedOK = freeBefore, freeOK
	res.Before, res.BeforeOK, _ = reclaimMeasure(id)

	plan := reclaimPlanFor(id)
	var stepErr error
	switch id {
	case "hibernate-off":
		// 1.4.89: كود ويندوز نفسه جزء من الحكم. «الملف مش موجود» لوحده مش نجاح —
		// ممكن الأمر نفسه يكون فشل والملف ماكانش موجود أصلًا.
		out, code := reclaimPSRaw(`$ErrorActionPreference='Stop'; `+strings.Join(plan.Commands, "; ")+`; if ($LASTEXITCODE -ne 0) { 'PWRFAIL=' + $LASTEXITCODE } elseif (Test-Path "$env:SystemDrive\hiberfil.sys") { 'STILL_THERE' } else { 'GONE' }`, 2*time.Minute)
		res.Steps = append(res.Steps, "powercfg /h off (كود "+itoa(code)+")")
		switch {
		case code != 0 || strings.Contains(out, "PWRFAIL="):
			stepErr = errString("ويندوز رفض إطفاء الإسبات: " + lastN(strings.TrimSpace(out), 200))
		case strings.Contains(out, "STILL_THERE"):
			stepErr = errString("الملف لسه موجود بعد الأمر")
		case strings.Contains(out, "GONE"):
			// 1.4.89: مفيش قياس قبل = مفيش «تم». الملف اللي ماكانش موجود
			// مايتقالش عليه إنه اتشال، ومفيش مساحة تتحسب.
			if !res.BeforeOK {
				stepErr = errString("حجم ملف الإسبات قبل التنفيذ مش مقاس — مش هقول تم")
			} else if res.Before <= 0 {
				stepErr = errString("مفيش ملف إسبات على الجهاز — مفيش حاجة اتشالت")
			} else {
				res.Steps = append(res.Steps, "hiberfil.sys اتشال")
			}
		default:
			stepErr = errString("مفيش رد من ويندوز (كود " + itoa(code) + ")")
		}
	case "msocache":
		p := ""
		if len(plan.Paths) > 0 {
			p = plan.Paths[0]
		}
		if p == "" {
			stepErr = errString("مفيش مسار معروف للبند")
			break
		}
		if err := os.RemoveAll(p); err != nil {
			stepErr = err
		} else {
			res.Steps = append(res.Steps, "اتمسح المجلد "+p)
		}
	case "pagefile-d":
		out, code := reclaimPSRaw(strings.Join(plan.Commands, "\n"), 3*time.Minute)
		res.Steps = append(res.Steps, "إعداد ملف الترحيل على D (كود "+itoa(code)+")")
		if v := pagefileVerifyLine(out); v != "" {
			res.Steps = append(res.Steps, "تحقق ويندوز: "+v)
		}
		if err := pagefileVerdict(out); err != nil {
			stepErr = errString("ملف الترحيل مااتنقلش: " + err.Error())
		}
	default:
		stepErr = errString("بند غير معروف")
	}

	freeAfter, _, freeAfterOK := freeBytes(letter + `:\`)
	res.FreeAfter = freeAfter
	res.After, res.AfterOK, _ = reclaimMeasure(id)
	if stepErr != nil {
		res.Why = errWhy(stepErr)
	} else {
		res.OK = true
	}
	// الفرق: من الحجم (قبل-بعد) لو البند كان مقاس، وإلا من فاضي القرص.
	// ومفيش «اتفرّج» من غير قياس.
	switch {
	case res.BeforeOK && res.Before >= res.After:
		res.Freed = res.Before - res.After
		res.FreedOK = true
	case freeOK && freeAfterOK && freeAfter >= freeBefore:
		res.Freed = freeAfter - freeBefore
		res.FreedOK = true
	default:
		res.FreedOK = false
	}
	// 1.4.89: بند فشل مايدّعيش مساحة اتحررت.
	if stepErr != nil {
		res.Freed, res.FreedOK = 0, false
	}
	if !res.BeforeOK {
		res.Steps = append(res.Steps, "الحجم قبل التنفيذ مش مقاس — الرقم ده من فاضي القرص بس")
	}
	// 1.4.89: ملف الترحيل بيفضل على قرص النظام لحد الريستارت حتى بعد ما
	// الإعداد يتنقل، فممنوع نقول إن المساحة اتفرّجت دلوقتي.
	if id == "pagefile-d" && res.OK && res.After > 0 {
		res.Steps = append(res.Steps, "ملف الترحيل لسه على "+letter+" لحد الريستارت — المساحة بتتحرر بعد إعادة التشغيل، مش قبله")
	}
	logEv("reclaim", map[string]any{"id": id, "ok": res.OK, "before": res.Before,
		"after": res.After, "freed": res.Freed, "freeBefore": res.FreeBefore,
		"freeAfter": res.FreeAfter, "reboot": res.NeedsReboot, "why": lastN(res.Why, 200)})
	return res
}

// errString: خطأ بسيط بنص عربي.
type errString string

func (e errString) Error() string { return string(e) }

// registerReclaim: قراءة + تنفيذ بموافقة صريحة.
func registerReclaim(mux *http.ServeMux) {
	mux.HandleFunc("/api/reclaim/list", guard(func(w http.ResponseWriter, r *http.Request) {
		items := []reclaimAction{}
		for _, a := range reclaimActionsList() {
			b, m, why := reclaimMeasure(a.ID)
			a.Bytes, a.Measured, a.MeasureWhy = b, m, why
			// مقاس بصفر بايت = مفيش حاجة تتفضّى: الخطوة معمولة أصلًا.
			a.Done = m && b == 0
			items = append(items, a)
		}
		letter := sysDriveLetter()
		free, total, ok := freeBytes(letter + `:\`)
		js(w, map[string]any{"ok": true, "drive": letter, "free": free, "total": total,
			"freeMeasured": ok, "items": items, "elevated": isElevated()})
	}))
	mux.HandleFunc("/api/reclaim/run", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			ID        string
			Confirmed bool
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in)
		a, ok := reclaimFind(in.ID)
		if !ok || !in.Confirmed {
			jerr(w, http.StatusBadRequest, "مرفوض: تلزم موافقة صريحة، والبند لازم يكون واحدًا من البنود المعروفة.")
			return
		}
		res := reclaimRunOne(a.ID)
		js(w, res)
	}))
}
