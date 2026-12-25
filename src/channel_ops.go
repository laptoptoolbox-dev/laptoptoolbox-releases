package main

// ===== 1.3.9: أوامر عمل على القناة =====
//
// القاعدة الحاكمة: أمر التنفيذ (speed-apply / clean-apply) مبيتنفّذش إلا لو
//  ١) موقّع بمفتاح القناة (التحقق في verifyCommand قبل ما يوصل هنا)، و
//  ٢) كل معرّف فيه صادر من قائمة عملها البرنامج نفسه على الجهاز ده، ولسه صالح، و
//  ٣) البند نفسه قابل للتنفيذ من القناة (مش بيمسح حاجة نهائي ومش محتاج صلاحية مدير).
// أي معرّف غريب أو منتهي أو مستعمل قبل كده = رفض للأمر كله، ومفيش أي تغيير.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var updateExitDelay = 2500 * time.Millisecond

const (
	issuedTTL   = 30 * time.Minute
	maxIssued   = 240
	maxApplyIDs = 20
	maxDetail   = 4096
)

// مآخذ الاختبار: نفس المسار الحقيقي، والنظام هو اللي بيتبدّل.
var (
	opsPS2Why   = runPS2Why
	opsCleanRun = func(it cleanItem) (int64, int, error) { return runItem(it) }
	// 1.4.60: مسار القناة بياخد التفصيل كمان (أسباب التخطي)، مش الأرقام بس.
	opsCleanRunDetail = func(it cleanItem) (int64, int, []string, error) { return runItemDetail(it) }
	opsFree           = freeBytes
	opsElevated       = isElevated
	opsDirSize        = dirSize
	opsSelfUpdate     = selfUpdate
	opsExit           = func() { os.Exit(0) }
)

type issuedTarget struct {
	Kind  string // "clean" أو "startup"
	Key   string // معرّف بند التنظيف، أو «hive\tname» لبند بدء التشغيل
	Label string
	At    time.Time
}

var (
	issuedMu sync.Mutex
	issued   = map[string]issuedTarget{}
)

// issueID: معرّف قصير ثابت مشتق من النوع والمفتاح — نفس البند = نفس المعرّف.
func issueID(kind, key string) string {
	h := sha256.Sum256([]byte("ltb-issue-v1\n" + kind + "\n" + key))
	return hex.EncodeToString(h[:])[:10]
}

// issueReset: كل قائمة جديدة بتبدأ صفحة نضيفة — القوائم القديمة بتبقى لاغية.
func issueReset() {
	issuedMu.Lock()
	issued = map[string]issuedTarget{}
	issuedMu.Unlock()
}

func issuePut(kind, key, label string, now time.Time) string {
	id := issueID(kind, key)
	issuedMu.Lock()
	if len(issued) >= maxIssued {
		// نفضّى الأقدم عشان القائمة تفضل محدودة.
		var oldest string
		var oldestAt time.Time
		for k, v := range issued {
			if oldest == "" || v.At.Before(oldestAt) {
				oldest, oldestAt = k, v.At
			}
		}
		delete(issued, oldest)
	}
	issued[id] = issuedTarget{Kind: kind, Key: key, Label: label, At: now}
	issuedMu.Unlock()
	return id
}

// issueGet: المعرّف لازم يكون صادر ولسه في مدة الصلاحية.
func issueGet(id string, now time.Time) (issuedTarget, bool) {
	issuedMu.Lock()
	defer issuedMu.Unlock()
	t, ok := issued[id]
	if !ok {
		return issuedTarget{}, false
	}
	if now.Sub(t.At) > issuedTTL {
		delete(issued, id)
		return issuedTarget{}, false
	}
	return t, true
}

// issueTake: بعد التنفيذ المعرّف بيتشال — نفس الأمر مبيتنفّذش مرتين.
func issueTake(id string, now time.Time) (issuedTarget, bool) {
	issuedMu.Lock()
	defer issuedMu.Unlock()
	t, ok := issued[id]
	if !ok {
		return issuedTarget{}, false
	}
	delete(issued, id)
	if now.Sub(t.At) > issuedTTL {
		return issuedTarget{}, false
	}
	return t, true
}

func issuedCount() int {
	issuedMu.Lock()
	defer issuedMu.Unlock()
	return len(issued)
}

// ===== تفاصيل الفحص: أرقام وفئات بس =====

// detailReason: سبب قصير من جدول ثابت. النص الحر بتاع البند بيفضل على الجهاز.
var detailReason = map[string]string{
	"ram":        "الذاكرة ممتلئة",
	"disk":       "مساحة القرص ضيقة",
	"battery":    "البطارية ضعيفة",
	"uptime":     "الجهاز لم يُعد تشغيله من أيام",
	"startup":    "برامج بدء تشغيل كثيرة",
	"temp":       "ملفات مؤقتة كبيرة",
	"events":     "أخطاء متكررة في سجل النظام",
	"unmeasured": "قياس فشل",
}

func detailReasonOf(cat string) string {
	if s, ok := detailReason[cat]; ok {
		return s
	}
	return "ملاحظة أخرى"
}

var sevWeight = map[string]int{"high": 0, "mid": 1, "low": 2, "info": 3}

// detailPayload: اللي بيطلع على القناة بعد الفحص — أرقام مقيسة وفئات ثابتة.
// مفيش عنوان بند، ولا سبب حر، ولا اسم برنامج، ولا مسار.
func detailPayload(r *Raw, rep *Report) map[string]any {
	out := map[string]any{"v": version}
	m := map[string]any{}

	if r != nil {
		if r.Mem.OK && len(r.Mem.Data) > 0 {
			tot, free := num(r.Mem.Data[0], "Total"), num(r.Mem.Data[0], "Free")
			if tot > 0 {
				m["mem_used_pct"] = int((tot-free)/tot*100 + 0.5)
				m["mem_total_mb"] = int(tot / MB)
			}
		}
		if r.Disks.OK {
			bestPct, bestFree, n := -1.0, int64(-1), 0
			for _, d := range r.Disks.Data {
				sz, fr := num(d, "Size"), num(d, "FreeSpace")
				if sz == 0 {
					continue
				}
				n++
				p := fr / sz * 100
				if bestPct < 0 || p < bestPct {
					bestPct, bestFree = p, int64(fr)
				}
			}
			if n > 0 {
				m["disk_n"] = n
				m["disk_free_pct"] = int(bestPct + 0.5)
				m["disk_free_mb"] = int(bestFree / MB)
			}
		}
		if r.UptimeSec > 0 {
			m["uptime_h"] = int(r.UptimeSec / 3600)
		}
		if r.Startup.OK {
			m["startup_n"] = len(r.Startup.Data)
		}
		m["temp_mb"] = int(r.Temp.Bytes / MB)
		m["temp_files"] = r.Temp.Files
		if r.Temp.Partial {
			m["temp_partial"] = true
		}
		if r.Events.OK {
			tot := 0
			for _, e := range r.Events.Data {
				tot += int(num(e, "Count"))
			}
			m["events_total"] = tot
		}
		if r.Procs.OK {
			m["procs_n"] = len(r.Procs.Data)
			top := 0
			for i, p := range r.Procs.Data {
				if i >= 3 {
					break
				}
				top += int(num(p, "MB"))
			}
			m["procs_top3_mb"] = top
		}
		// القياسات اللي فشلت: أسماء من جدول ثابت بس.
		missed := []string{}
		for _, p := range scanProbes(r) {
			if p.Pr.OK {
				continue
			}
			missed = append(missed, p.Name)
		}
		if len(missed) > 8 {
			missed = missed[:8]
		}
		m["missing"] = missed
	}
	out["metrics"] = m

	items := []map[string]any{}
	if rep != nil {
		type key struct{ cat, sev string }
		agg := map[key]int{}
		order := []key{}
		for _, it := range rep.Items {
			k := key{it.Cat, it.Sev}
			if _, ok := agg[k]; !ok {
				order = append(order, k)
			}
			agg[k]++
		}
		sort.SliceStable(order, func(i, j int) bool {
			wi, wj := sevWeight[order[i].sev], sevWeight[order[j].sev]
			if wi != wj {
				return wi < wj
			}
			return order[i].cat < order[j].cat
		})
		for _, k := range order {
			items = append(items, map[string]any{
				"cat": k.cat, "sev": k.sev, "reason": detailReasonOf(k.cat), "n": agg[k],
			})
		}
		out["issues"] = len(rep.Items)
		out["missing_n"] = len(rep.Missing)
	}
	out["items"] = items

	// سقف صارم: لو زاد، بنقص البنود مش الأرقام.
	for _, capN := range []int{len(items), 10, 5, 0} {
		out["items"] = items[:minInt(capN, len(items))]
		b, err := json.Marshal(out)
		if err == nil && len(b) <= maxDetail {
			if capN < len(items) {
				out["trim"] = true
			}
			return out
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ===== برامج بدء التشغيل =====

type startupRow struct {
	Name  string `json:"Name"`
	State string `json:"State"`
	Hive  string `json:"Hive"`
}

func init() {
	ps2["startuplist"] = `$ErrorActionPreference='SilentlyContinue'; $out=@(); foreach($h in @(@('HKCU','HKCU:\Software\Microsoft\Windows\CurrentVersion\Run','HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run'),@('HKLM','HKLM:\Software\Microsoft\Windows\CurrentVersion\Run','HKLM:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run'))){ $k=$h[1]; $ap=$h[2]; if(Test-Path $k){ $names=@((Get-Item $k).GetValueNames()); foreach($n in $names){ if([string]::IsNullOrWhiteSpace($n)){continue}; $st='on'; if(Test-Path $ap){ $v=(Get-ItemProperty -Path $ap -Name $n).$n; if($v -is [byte[]] -and $v.Length -ge 1 -and $v[0] -eq 3){$st='off'} }; $out+=[pscustomobject]@{Name=$n;State=$st;Hive=$h[0]} } } }; $sap='HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder'; foreach($d in @("$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Startup","$env:ProgramData\Microsoft\Windows\Start Menu\Programs\Startup")){ if(Test-Path $d){ foreach($f in @(Get-ChildItem -LiteralPath $d -Filter *.lnk)){ $st='on'; if(Test-Path $sap){ $v=(Get-ItemProperty -Path $sap -Name $f.Name).$f.Name; if($v -is [byte[]] -and $v.Length -ge 1 -and $v[0] -eq 3){$st='off'} }; $out+=[pscustomobject]@{Name=$f.BaseName;State=$st;Hive='STARTUP'} } } }; $out | ConvertTo-Json -Compress`

	ps2["startupset"] = `$ErrorActionPreference='Stop'; $p=$env:LC_PATH; if(-not $p){exit 2}; $i=$p.IndexOf("` + "`t" + `"); if($i -lt 1){exit 3}; $mode=$p.Substring(0,$i); $name=$p.Substring($i+1); if($name.Length -lt 1 -or $name.Length -gt 120){exit 4}; if($mode -ne 'off' -and $mode -ne 'on'){exit 5}; $run='HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'; if(-not (Test-Path $run)){exit 6}; $names=@((Get-Item $run).GetValueNames()); if($names -notcontains $name){exit 7}; $ap='HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run'; if(-not (Test-Path $ap)){New-Item -Path $ap -Force | Out-Null}; if($mode -eq 'off'){ $b=[byte[]](3,0,0,0,0,0,0,0,0,0,0,0); Set-ItemProperty -Path $ap -Name $name -Value $b -Type Binary -Force } else { Remove-ItemProperty -Path $ap -Name $name -ErrorAction SilentlyContinue }; 'ok'`
}

func validStartupName(s string) bool {
	if s == "" || len(s) > 120 {
		return false
	}
	return !strings.ContainsAny(s, "\t\n\r")
}

// startupList: قراءة بس — أسماء برامج بدء التشغيل وحالتها.
// 1.3.16: المهلة القصيرة (30 ثانية) كانت بتخلي الأمر يفشل مرة وينجح مرة على نفس
// الجهاز. المهلة بقت أطول، وفيه محاولة تانية، والسبب بيتسجل في السجل.
var (
	startupListTimeout  = 60 * time.Second
	startupListAttempts = 2
)

func startupList() ([]startupRow, error) {
	var out, why string
	var ok bool
	for i := 0; i < startupListAttempts; i++ {
		out, ok, why = opsPS2Why("startuplist", "", startupListTimeout)
		if ok {
			break
		}
		logEv("startup-list-retry", map[string]any{"attempt": i + 1})
	}
	if !ok {
		return nil, errors.New("مش قادر أقرا برامج بدء التشغيل: " + why)
	}
	s := strings.TrimSpace(out)
	if s == "" || s == "null" {
		return nil, nil
	}
	rows := []startupRow{}
	if strings.HasPrefix(s, "{") {
		var one startupRow
		if err := json.Unmarshal([]byte(s), &one); err != nil {
			return nil, errors.New("رد قراءة برامج بدء التشغيل غير مفهوم")
		}
		rows = append(rows, one)
	} else {
		if err := json.Unmarshal([]byte(s), &rows); err != nil {
			return nil, errors.New("رد قراءة برامج بدء التشغيل غير مفهوم")
		}
	}
	clean := rows[:0]
	for _, r := range rows {
		if !validStartupName(r.Name) {
			continue
		}
		if r.State != "off" {
			r.State = "on"
		}
		if r.Hive != "HKCU" && r.Hive != "HKLM" && r.Hive != "STARTUP" {
			continue
		}
		clean = append(clean, r)
	}
	sort.SliceStable(clean, func(i, j int) bool {
		if clean[i].Hive != clean[j].Hive {
			return clean[i].Hive < clean[j].Hive
		}
		return strings.ToLower(clean[i].Name) < strings.ToLower(clean[j].Name)
	})
	return clean, nil
}

// startupSet: إيقاف/تشغيل بند بدء تشغيل في مفتاح المستخدم بس.
// الاسم بيمشي في متغيّر بيئة، مش جوه نص السكريبت.
func startupSet(hive, name, mode string) error {
	if hive != "HKCU" {
		return errors.New("تعديل برامج بدء التشغيل من القناة لمفاتيح المستخدم فقط")
	}
	if !validStartupName(name) {
		return errors.New("اسم بند بدء التشغيل غير صالح")
	}
	if mode != "off" && mode != "on" {
		return errors.New("حالة غير معروفة")
	}
	_, ok, why := opsPS2Why("startupset", mode+"\t"+name, 45*time.Second)
	if !ok {
		if why == "" {
			why = "رفض النظام التعديل"
		}
		return errors.New("فشل تعديل بند بدء التشغيل: " + why)
	}
	return nil
}

// ===== قوائم =====

func speedListPayload(now time.Time) (map[string]any, error) {
	rows, err := startupList()
	if err != nil {
		return nil, err
	}
	issueReset()
	items := []map[string]any{}
	applies := 0
	for i, r := range rows {
		if i >= 40 {
			break
		}
		id := issuePut("startup", r.Hive+"\t"+r.Name, r.Name, now)
		action := "off"
		if r.State == "off" {
			action = "on"
		}
		can := r.Hive == "HKCU"
		if can {
			applies++
		}
		// بنود مجلد بدء التشغيل بتظهر للعلم بس: ويندوز هو اللي بيديرها، ومش بنعدّلها
		// من هنا. كانت ناقصة، فالأرقام بين اللوحة والفحص كانت تختلف.
		folder := r.Hive == "STARTUP"
		// مفيش اسم برنامج على القناة: معرّف + ترتيب + خصائص ثابتة بس.
		items = append(items, map[string]any{
			"id":         id,
			"idx":        i + 1,
			"kind":       "startup",
			"name":       r.Name,
			"hive":       r.Hive,
			"state":      r.State,
			"action":     action,
			"applies":    can,
			"changes":    "حالة تشغيل البرنامج مع بدء ويندوز",
			"reversible": !folder,
			"admin":      r.Hive == "HKLM",
			"editable":   !folder,
			"why_not":    folderWhy(folder),
		})
	}
	return map[string]any{
		"n":       len(items),
		"applies": applies,
		"items":   items,
		"ttl_min": int(issuedTTL / time.Minute),
		"note":    "قراءة فقط. التنفيذ بأمر منفصل بالمعرّفات، وكل بند قابل للتراجع.",
	}, nil
}

// folderWhy: سبب إن بند مجلد بدء التشغيل مالوش تعديل من هنا.
func folderWhy(folder bool) string {
	if folder {
		return "بيتعدّل من ويندوز نفسه (مدير المهام ← بدء التشغيل)، مش من هنا"
	}
	return ""
}

// channelBlockedClean: بنود مابتخرجش على القناة أبدًا، حتى لو اتشال عنها Strong
// يومًا في المستقبل. هي اللي بتستخدم takeown وicacls وrd /s /q.
var channelBlockedClean = map[string]bool{"windowsold": true, "bt": true, "msocache": true}

// cleanCanApply: هل البند ده ينفع يتنفّذ فعلًا؟ السبب بيرجع مع الرفض.
// 1.3.32: قبل كده كان بيقول «قابل للتنفيذ» لبند مساره مش المسار القياسي،
// والتنفيذ بيطلع ماسحش حاجة. دلوقتي الشرط شامل: لازم البرنامج يقدر يقيسه ويحذفه.
func cleanCanApply(it cleanItem, elev bool) (bool, string) {
	if channelBlockedClean[it.ID] {
		return false, "مش بيتنفّذ من القناة نهائيًا: بيتطلب من داخل البرنامج بضغطة"
	}
	if it.Strong {
		return false, "غير قابل للتراجع: يحتاج موافقة داخل البرنامج"
	}
	if it.Admin && !elev {
		return false, "يحتاج صلاحية مدير، والبرنامج مش شغال كمسؤول"
	}
	if it.Root != "" && !rootAllowed(it.Root) {
		return false, "مسار البند على الجهاز مش المسار القياسي، فالبرنامج مش بيقيسه ومش بيحذفه"
	}
	return true, ""
}

// pendingItemSize: قياس حجم بند واحد للعرض في كارت الموافقة. مآخذ للاختبار.
var pendingItemSize = func(ci cleanItem) (int64, bool) {
	switch {
	case ci.Special == "recycle":
		b := int64(0)
		known := false
		for _, r := range recycleRootsC() {
			d := recycleDriveScan(r)
			b += d.Bytes
			if d.Err == "" {
				known = true
			}
		}
		return b, known
	case ci.Special == "delivopt":
		return delivoptSize()
	}
	if rootAllowed(ci.Root) {
		b, partial, known := opsDirSize(ci.Root, 8*time.Second)
		if partial {
			known = true // الرقم على الأقل، والملاحظة في البند بتقول كده
		}
		return b, known
	}
	return 0, false
}

// pendingSizes: أحجام بنود الأمر المعلّق، عشان كارت الموافقة الواحد يعرض
// «البند وحجمه» والمجموع. قراءة بس — مفيش أي تغيير على الجهاز.
func pendingSizes(c *command, now time.Time) ([]map[string]any, int64, bool) {
	items := pendingItems(c)
	total := int64(0)
	allKnown := true
	for _, it := range items {
		if str(it, "kind") != "clean" {
			continue
		}
		t, ok := issueGet(str(it, "id"), now)
		if !ok {
			continue
		}
		ci, ok := findItem(t.Key)
		if !ok {
			continue
		}
		b, known := pendingItemSize(ci)
		it["bytes"] = b
		it["known"] = known
		if known {
			total += b
		} else {
			allKnown = false
		}
	}
	return items, total, allKnown
}

// batchCmd: أوامر بتتنفّذ على مجموعة بنود، فكارت الموافقة بيعرضهم في جدول واحد.
func cleanListPayload(now time.Time) map[string]any {
	issueReset()
	_, drive := sysVars()
	free, total, freeOK := opsFree(drive + `\`)
	items := []map[string]any{}
	applies := 0
	elev := opsElevated()
	for _, it := range cleanItems() {
		id := issuePut("clean", it.ID, it.Name, now)
		var b int64
		known, partial := false, false
		whyUnknown := ""
		root := it.Root
		detail := ""
		switch {
		case it.Special == "recycle":
			// 1.4.77: سلة قرص النظام (C) بس، وبنفس طريقة التنفيذ بالظبط.
			root = ""
			scans := []recycleDriveScanResult{}
			files := 0
			for _, r := range recycleRootsC() {
				d := recycleDriveScan(r)
				scans = append(scans, d)
				b += d.Bytes
				files += d.Files
				if d.Err == "" {
					known = true
				}
			}
			detail = recycleDrivesLine(scans) + " · إجمالي " + strconv.Itoa(files) + " ملف"
			if !known {
				whyUnknown = "مقدرتش أقرا سلة المحذوفات على أي قرص"
			}
		case it.Special == "delivopt":
			// 1.3.21: بنقيس المجلد نفسه، زي اللوحة بالظبط.
			b, known = delivoptSize()
			if !known {
				whyUnknown = "مقدرتش أقرا مجلد كاش Delivery Optimization (محتاج صلاحية مدير غالبًا)"
			}
		default:
			if rootAllowed(it.Root) {
				b, partial, known = dirSize(it.Root, 25*time.Second)
			} else if _, e := os.Stat(it.Root); e == nil {
				whyUnknown = "مسار البند على الجهاز مختلف عن المسار القياسي، فمش بيقيسه ومش بيحذفه"
			}
		}
		if partial && whyUnknown == "" {
			whyUnknown = "القياس اتوقف قبل ما يخلص: الرقم على الأقل"
		}
		if !known && whyUnknown == "" {
			if _, e := os.Stat(root); e != nil {
				whyUnknown = "المجلد مش موجود على الجهاز، فمفيش حجم يتقاس"
			} else {
				whyUnknown = "تعذّر قياس الحجم على الجهاز"
			}
		}
		can, why := cleanCanApply(it, elev)
		if can {
			applies++
		}
		items = append(items, map[string]any{
			"id":          id,
			"name":        it.Name,
			"note":        it.Note,
			"bytes":       b,
			"known":       known,
			"partial":     partial,
			"why_unknown": whyUnknown,
			"admin":       it.Admin,
			"strong":      it.Strong,
			// 1.4.61 (تصحيح لهجة): حذف ملفات التنظيف نهائي — مش «قابل للتراجع».
			"reversible": false,
			"permanent":  true,
			"detail":     detail,
			"applies":    can,
			"why_not":    why,
		})
	}
	return map[string]any{
		"n":        len(items),
		"applies":  applies,
		"items":    items,
		"free_mb":  int(free / MB),
		"total_mb": int(total / MB),
		"free_ok":  freeOK,
		"ttl_min":  int(issuedTTL / time.Minute),
		"note":     "معاينة فقط. التنفيذ بأمر منفصل بالمعرّفات، وبيتنفّذ البنود القابلة للتنفيذ بس.",
	}
}

// ===== تنفيذ =====

var (
	reApplyID = regexp.MustCompile(`^[a-f0-9]{10}$`)
)

func parseApplyIDs(arg string, re *regexp.Regexp) ([]string, error) {
	parts := strings.Split(strings.TrimSpace(arg), ",")
	out := []string{}
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !re.MatchString(p) {
			return nil, errors.New("معرّف غير صالح في الأمر: " + firstN(p, 20))
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("الأمر من غير أي معرّف")
	}
	if len(out) > maxApplyIDs {
		return nil, errors.New("عدد المعرّفات أكبر من المسموح")
	}
	return out, nil
}

// topFoldersPayload (1.3.57): أكبر المجلدات على قرص النظام، أحجام بس.
// السبب: السؤال «فين راحت الـ٥٨ جيجا» ما كانش ليه أي جواب من القناة، ولا من
// اللوحة، لأن تبويب المساحة بيقيس عشر مجلدات معروفة بس. ده بيمشي على
// المستوى الأول من القرص كله + ملفات النظام الكبيرة، ومفيش أي مسار جوه أي
// مجلد بيطلع بره الجهاز: أسماء المجلدات اللي المستخدم شايفها بنفسه.
func topFoldersPayload() map[string]any {
	root := os.Getenv("SystemDrive")
	if root == "" {
		root = "C:"
	}
	root += `\`
	type row struct {
		name    string
		bytes   int64
		partial bool
	}
	rows := []row{}
	readWhy := ""
	deadline := time.Now().Add(80 * time.Second)
	if ents, err := os.ReadDir(root); err == nil {
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			left := time.Until(deadline)
			if left <= 0 {
				break
			}
			lim := 12 * time.Second
			if left < lim {
				lim = left
			}
			n, partial, ok := dirSize(filepath.Join(root, e.Name()), lim)
			if ok {
				rows = append(rows, row{e.Name(), n, partial})
			}
		}
	} else {
		readWhy = "مقدرتش أقرا مجلدات قرص النظام: " + errWhy(err)
	}
	for _, f := range []string{"hiberfil.sys", "pagefile.sys", "swapfile.sys"} {
		if st, err := os.Stat(filepath.Join(root, f)); err == nil {
			rows = append(rows, row{f, st.Size(), false})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].bytes > rows[j].bytes })
	out := []map[string]any{}
	for i, r := range rows {
		if i >= 20 {
			break
		}
		out = append(out, map[string]any{"name": r.name, "bytes": r.bytes, "partial": r.partial})
	}
	free, total, ok := freeBytes(root)
	res := map[string]any{"items": out, "n": len(rows), "free": free, "total": total, "free_ok": ok}
	if readWhy != "" {
		res["why"] = readWhy
	}
	return res
}

// cleanApply: تنفيذ بنود تنظيف صادرة من قائمة، بلا بنود نهائية وبلا بنود محتاجة مدير.
func cleanApply(arg string, now time.Time) (map[string]any, error) {
	ids, err := parseApplyIDs(arg, reApplyID)
	if err != nil {
		return nil, err
	}
	// التحقق كله قبل أي تغيير: معرّف غريب = رفض للأمر كله.
	targets := []issuedTarget{}
	for _, id := range ids {
		t, ok := issueGet(id, now)
		if !ok {
			return nil, errors.New("معرّف غير صادر من قائمة على هذا الجهاز أو انتهت صلاحيته")
		}
		if t.Kind != "clean" {
			return nil, errors.New("هذا المعرّف مش بند تنظيف")
		}
		it, ok := findItem(t.Key)
		if !ok {
			return nil, errors.New("البند مش موجود في الجدول الثابت")
		}
		if channelBlockedClean[it.ID] {
			return nil, errors.New("بند («" + it.Name + "») مش بيتنفّذ من القناة نهائيًا: بيتطلب من داخل البرنامج بضغطة")
		}
		if it.Strong {
			return nil, errors.New("بند غير قابل للتراجع («" + it.Name + "»): يحتاج موافقة داخل البرنامج، ومش بيتنفّذ من القناة")
		}
		if it.Admin && !opsElevated() {
			return nil, errors.New("بند يحتاج صلاحية مدير، والبرنامج مش شغال كمسؤول")
		}
		targets = append(targets, t)
	}
	// 1.4.58: قفل واحد على المورد — نفس اللي التنظيف بياخده.
	if err := resClaim("clean-apply", "clean-op"); err != nil {
		return nil, err
	}
	defer resRelease("clean-apply", "clean-op")

	_, drive := sysVars()
	before, _, _ := opsFree(drive + `\`)
	// 1.4.60: قايمة الملفات بتبدأ من أول الدفعة، فآخر قايمة بتخص الدفعة دي بالظبط.
	resetCleanRows()
	results := []map[string]any{}
	batch := []cleanLastItem{}
	changed := 0
	skipped := 0
	var allFails []string
	var freed int64
	for _, t := range targets {
		if _, ok := issueTake(issueID(t.Kind, t.Key), now); !ok {
			return nil, errors.New("المعرّف استُعمل بالفعل")
		}
		it, _ := findItem(t.Key)
		// 1.4.60: نفس مسار البرنامج بالتفصيل — أسباب التخطي بتتجمّع وتتحفظ،
		// بدل ما دفعة القناة تفضل تقول «اتخطى» من غير سبب.
		f, left, fails, err := opsCleanRunDetail(it)
		r := map[string]any{"id": issueID(t.Kind, t.Key), "name": it.Name, "freed_mb": int(f / MB)}
		if left > 0 {
			skipped += left
			r["skipped"] = left
		}
		if len(fails) > 0 {
			r["why_skipped"] = topReasons(reasonsFrom(fails), 3)
			allFails = append(allFails, fails...)
		}
		if err != nil {
			r["ok"] = false
			r["why"] = firstN(errWhy(err), 120)
		} else {
			r["ok"] = true
			r["left"] = left
			changed++
			freed += f
		}
		logEv("chan-clean-apply", map[string]any{"id": r["id"], "ok": r["ok"], "freed_mb": r["freed_mb"]})
		batch = append(batch, cleanLastItem{Item: it.ID, Name: it.Name, Freed: f, OK: err == nil, Deleted: 0})
		results = append(results, r)
	}
	after, _, _ := opsFree(drive + `\`)
	// 1.4.60: القايمة بتتحفظ على القرص، فـclean-skips بيقراها بعد كده.
	rowsPath, rowsTotal, rowsLogged, rowsTrunc := saveCleanRows("batch", "دفعة تنظيف")
	_ = rowsPath
	// السجل بيتكتب هنا كمان، مش في اللوحة بس: دفعة القناة بتتسجل بالبند والرقم.
	saveCleanLast(cleanLast{
		OK:      changed == len(results),
		Item:    "batch",
		Freed:   freed,
		Deleted: 0,
		Failed:  len(results) - changed,
		Fails:   len(allFails),
		Reasons: reasonsFrom(allFails),
		Batch:   batch,
	})
	out := map[string]any{
		"items":          results,
		"n":              len(results),
		"changed":        changed,
		"freed_mb":       int(freed / MB),
		"free_before_mb": int(before / MB),
		"free_after_mb":  int(after / MB),
	}
	if skipped > 0 {
		out["skipped"] = skipped
		out["why_skipped"] = topReasons(reasonsFrom(allFails), 5)
	}
	out["rows"] = rowsTotal
	out["rows_logged"] = rowsLogged
	out["rows_truncated"] = rowsTrunc
	return out, nil
}

// speedApply: إيقاف/تشغيل بنود بدء تشغيل صادرة من قائمة. قابل للتراجع بالكامل.
func speedApply(arg string, now time.Time) (map[string]any, error) {
	ids, err := parseApplyIDs(arg, reApplyID)
	if err != nil {
		return nil, err
	}
	targets := []issuedTarget{}
	for _, id := range ids {
		t, ok := issueGet(id, now)
		if !ok {
			return nil, errors.New("معرّف غير صادر من قائمة على هذا الجهاز أو انتهت صلاحيته")
		}
		if t.Kind != "startup" {
			return nil, errors.New("هذا المعرّف مش بند بدء تشغيل")
		}
		if !strings.HasPrefix(t.Key, "HKCU\t") {
			return nil, errors.New("بند في مفتاح النظام يحتاج صلاحية مدير، ومش بيتعدّل من القناة")
		}
		targets = append(targets, t)
	}

	before, _ := startupList()
	stateOf := func(name string) string {
		for _, r := range before {
			if r.Hive == "HKCU" && r.Name == name {
				return r.State
			}
		}
		return ""
	}

	results := []map[string]any{}
	names := map[string]string{} // داخلي بس: الاسم بيفضل على الجهاز
	changed := 0
	for _, t := range targets {
		id := issueID(t.Kind, t.Key)
		if _, ok := issueTake(id, now); !ok {
			return nil, errors.New("المعرّف استُعمل بالفعل")
		}
		name := strings.TrimPrefix(t.Key, "HKCU\t")
		names[id] = name
		b := stateOf(name)
		mode := "off"
		if b == "off" {
			mode = "on"
		}
		after := "off"
		if mode == "on" {
			after = "on"
		}
		r := map[string]any{"id": id, "name": name, "before": b, "after": after}
		if err := startupSet("HKCU", name, mode); err != nil {
			r["ok"] = false
			r["why"] = firstN(errWhy(err), 120)
		} else {
			r["ok"] = true
			changed++
			// كارت تراجع: بنسجّل الحالة اللي كانت قبل التعديل، والمستخدم يرجّعها بضغطة.
			r["undo_id"] = undoAddSpeed(name, "HKCU", b)
		}
		logEv("chan-speed-apply", map[string]any{"id": id, "ok": r["ok"], "mode": mode})
		results = append(results, r)
	}

	// التحقق: بنقرا الحالة تاني من النظام، مش من ردنا.
	verified := 0
	afterRows, verr := startupList()
	if verr == nil {
		for _, r := range results {
			if r["ok"] != true {
				continue
			}
			id, _ := r["id"].(string)
			want, _ := r["after"].(string)
			for _, row := range afterRows {
				if row.Hive == "HKCU" && row.Name == names[id] && row.State == want {
					verified++
					break
				}
			}
		}
	}
	out := map[string]any{
		"items":    results,
		"n":        len(results),
		"changed":  changed,
		"verified": verified,
	}
	if verr != nil {
		out["verify_error"] = "مش قادر أتحقق بعد التعديل"
	}
	return out, nil
}

// channelUpdate: تحديث ذاتي بأمر موقّع. بيتحقق وينزّل ويجهّز المساعد،
// وبعد ما النتيجة تتنشر البرنامج بيقفل نفسه عشان المساعد يكمّل الاستبدال.
func channelUpdate() (map[string]any, error) {
	v, err := opsSelfUpdate(time.Now())
	if err != nil {
		return nil, err
	}
	// بناخد الدالتين دلوقتي، عشان أي بديل في الاختبار ما يتغيّرش تحت الجوروتين.
	exit, delay := opsExit, updateExitDelay
	go func() {
		time.Sleep(delay)
		exit()
	}()
	return map[string]any{"updated": true, "to": v}, nil
}

// detailLine / listLine / applyLine: سطر قصير للإنسان.
func detailLine(sum map[string]any) string {
	m, _ := sum["metrics"].(map[string]any)
	get := func(k, unit string) string {
		if m == nil {
			return ""
		}
		switch v := m[k].(type) {
		case int:
			return strconv.Itoa(v) + unit
		}
		return ""
	}
	parts := []string{}
	if s := get("issues", ""); s != "" {
		parts = append(parts, "ملاحظات "+s)
	}
	if s := get("mem_used_pct", "%"); s != "" {
		parts = append(parts, "ذاكرة "+s)
	}
	if s := get("disk_free_pct", "%"); s != "" {
		parts = append(parts, "فاضي من القرص "+s)
	}
	if s := get("uptime_h", " ساعة"); s != "" {
		parts = append(parts, "تشغيل "+s)
	}
	if s := get("startup_n", ""); s != "" {
		parts = append(parts, "بدء التشغيل "+s)
	}
	if len(parts) == 0 {
		return "تفاصيل الفحص جاهزة"
	}
	return "تفاصيل: " + strings.Join(parts, "، ")
}

// topReasons: أهم أسباب التخطي في سطر واحد — بالعدد، من غير أي مسار ولا اسم ملف.
// 1.4.60: دفعة القناة كانت بتحفظ Reasons فاضية، فالتقرير يقول «اتخطى» من غير سبب.
func topReasons(m map[string]int, n int) string {
	if len(m) == 0 || n <= 0 {
		return ""
	}
	type kv struct {
		k string
		v int
	}
	list := make([]kv, 0, len(m))
	for k, v := range m {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].v != list[j].v {
			return list[i].v > list[j].v
		}
		return list[i].k < list[j].k
	})
	if len(list) > n {
		list = list[:n]
	}
	parts := make([]string, 0, len(list))
	for _, e := range list {
		parts = append(parts, e.k+" ×"+strconv.Itoa(e.v))
	}
	return strings.Join(parts, " · ")
}

func applyLine(cmd string, sum map[string]any) string {
	n := func(k string) int {
		if sum == nil {
			return 0
		}
		switch v := sum[k].(type) {
		case int:
			return v
		case float64:
			return int(v)
		}
		return 0
	}
	switch cmd {
	case "clean-apply":
		line := "نُفِّذ تنظيف " + strconv.Itoa(n("changed")) + " من " + strconv.Itoa(n("n")) + " بند، تحرّر " +
			strconv.Itoa(n("freed_mb")) + " ميجابايت، والفاضي " + strconv.Itoa(n("free_before_mb")) + " ← " +
			strconv.Itoa(n("free_after_mb")) + " ميجابايت"
		// 1.4.60: العدد من غير سبب كان نص الحكاية.
		if sk := n("skipped"); sk > 0 {
			line += "، واتخطى " + strconv.Itoa(sk)
			if why, _ := sum["why_skipped"].(string); why != "" {
				line += " (" + why + ")"
			}
		}
		return line
	case "speed-apply":
		return "تعديل بدء التشغيل: " + strconv.Itoa(n("changed")) + " من " + strconv.Itoa(n("n")) +
			"، وتأكدت الحالة الجديدة في " + strconv.Itoa(n("verified"))
	}
	return "نُفِّذ الأمر"
}
