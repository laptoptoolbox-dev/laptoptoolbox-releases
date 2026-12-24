package main

// 1.4.41: تشخيص رفض تحديث ويندوز — قراءة فقط، مفيش أي تثبيت ولا تنزيل.
//
// اللي بيجمعه: قايمة الحزم المثبتة من dism /online /get-packages، وآخر
// Servicing Stack مثبت وتاريخه، وكود ونص آخر محاولة تثبيت من سجل البرنامج
// نفسه، وآخر سطور الخطأ من سجل CBS بتاع ويندوز.
//
// كل حاجة بتتقرا بتتحول لعربي، وأي رقم مش مقروء بيقول «مش مقروء» وسببه —
// مفيش صفر ولا قيمة مخترعة.

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

type wuPackage struct {
	Name        string
	State       string
	ReleaseType string
	InstallTime string
}

// parseDismPackages: بلوكات dism /get-packages. كل حزمة بتبدأ بـ«Package Identity :»
// وبعدها الحالة ونوع الإصدار ووقت التثبيت.
func parseDismPackages(out string) []wuPackage {
	var res []wuPackage
	var cur *wuPackage
	flush := func() {
		if cur != nil && strings.TrimSpace(cur.Name) != "" {
			res = append(res, *cur)
		}
		cur = nil
	}
	for _, ln := range strings.Split(out, "\n") {
		s := strings.TrimSpace(ln)
		if s == "" {
			continue
		}
		k, v, ok := strings.Cut(s, " : ")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch {
		case strings.EqualFold(k, "Package Identity"):
			flush()
			cur = &wuPackage{Name: v}
		case cur == nil:
			continue
		case strings.EqualFold(k, "State"):
			cur.State = v
		case strings.EqualFold(k, "Release Type"):
			cur.ReleaseType = v
		case strings.EqualFold(k, "Install Time"):
			cur.InstallTime = v
		}
	}
	flush()
	return res
}

// ssuRev: رقم إصدار الـServicing Stack من اسم الحزمة
// (Package_for_ServicingStack_6693~… → 6693). صفر لو مش مقروء.
func ssuRev(name string) int {
	i := strings.Index(name, "ServicingStack_")
	if i < 0 {
		return 0
	}
	rest := name[i+len("ServicingStack_"):]
	j := 0
	for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
		j++
	}
	if j == 0 {
		return 0
	}
	n, err := strconv.Atoi(rest[:j])
	if err != nil {
		return 0
	}
	return n
}

// pickSSUPackage: أعلى Servicing Stack مثبت في القايمة.
func pickSSUPackage(pkgs []wuPackage) (wuPackage, bool) {
	best := wuPackage{}
	bestRev := -1
	for _, p := range pkgs {
		if !strings.Contains(p.Name, "ServicingStack_") {
			continue
		}
		if rev := ssuRev(p.Name); rev > bestRev {
			best, bestRev = p, rev
		}
	}
	return best, bestRev >= 0
}

// cbsInteresting: آخر سطور فيها خطأ من سجل CBS، منقّاة ومقصّرة.
func cbsInteresting(text string, max int) []string {
	var out []string
	for _, ln := range strings.Split(text, "\n") {
		s := strings.TrimSpace(ln)
		if s == "" {
			continue
		}
		low := strings.ToLower(s)
		if !strings.Contains(low, "0x800f") && !strings.Contains(low, "error") && !strings.Contains(low, "failed") {
			continue
		}
		out = append(out, firstN(scrubOut(s), 160))
	}
	if len(out) > max {
		out = out[len(out)-max:]
	}
	return out
}

// logInt: رقم من قيمة في سطر السجل (رقم JSON أو نص أرقام). مش رقم = false.
func logInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case string:
		x, err := strconv.Atoi(strings.TrimSpace(n))
		if err != nil {
			return 0, false
		}
		return x, true
	}
	return 0, false
}

// looksLikeErrorText (1.4.53): النص ده فيه أثر خطأ حقيقي؟ لستة الحزم مش خطأ.
func looksLikeErrorText(s string) bool {
	t := strings.ToLower(s)
	for _, w := range []string{"error", "hrresult", "0x8", "not supported", "failed", "denied", "فشل"} {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}

// lastLCUFailure: كود ونص آخر محاولة تثبيت من سجل البرنامج (app.log).
// بيرجع كود dism، وآخر نص منه، ووقت الحدث.
func lastLCUFailure(logText string) (code int, text, at string, ok bool) {
	for _, ln := range strings.Split(logText, "\n") {
		s := strings.TrimSpace(ln)
		if s == "" || !strings.Contains(s, `"lcu-dism"`) {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(s), &m) != nil {
			continue
		}
		// 1.4.42: سطر من غير كود رقمي مش دليل على فشل — بنكمّل لسطر أقدم،
		// ولو مفيش ولا سطر فيه كود، النتيجة «مش مقروء». مفيش صفر مخترع.
		n, hasCode := logInt(m["install"])
		if !hasCode {
			continue
		}
		code = n
		// 1.4.51: ناتج التثبيت لوحده هو اللي فيه سطر الخطأ. لو مش موجود
		// (سطور قديمة) بنرجع للناتج المجمّع زي الأول.
		// 1.4.53: النص المعروض لازم يكون نص خطأ فعلًا. الليلة اللي فاتت
		// «out» المجمّع كان لستة الحزم، فالعرض ضيّع السبب.
		if v, has := m["install_out"].(string); has && looksLikeErrorText(v) {
			text = lastN(scrubOut(v), 1200)
		} else if v, has := m["out"].(string); has && looksLikeErrorText(v) {
			text = firstN(scrubOut(v), 1200)
		}
		if v, has := m["t"].(string); has {
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				at = t.Local().Format("2006-01-02 15:04")
			}
		}
		ok = true
	}
	return code, text, at, ok
}

// wuDiag: كل اللي اتقرا، جاهز للعرض.
type wuDiag struct {
	Packages int
	SSU      wuPackage
	SSUOK    bool
	FailCode int
	FailText string
	FailAt   string
	FailOK   bool
	CBSTail  []string
	Notes    []string
	Why      string
}

// buildWUDiagText: التقرير العربي اللي بيظهر جوه البرنامج.
func buildWUDiagText(d wuDiag) string {
	L := []string{"تشخيص رفض تحديث ويندوز — قراءة فقط"}
	if d.FailOK {
		line := "آخر محاولة تثبيت: فشلت بكود dism " + strconv.Itoa(d.FailCode)
		if d.FailAt != "" {
			line += " (" + d.FailAt + ")"
		}
		L = append(L, line)
		if d.FailText != "" {
			L = append(L, "نص dism: "+d.FailText)
		} else {
			L = append(L, "نص dism: مش مقروء — البرنامج ماسجّلش نص خطأ للتثبيت، والسبب تحت في سطور CBS.")
		}
	} else {
		L = append(L, "آخر محاولة تثبيت: مش مقروء — مفيش سجل محاولة في ملف البرنامج")
	}
	if d.SSUOK {
		line := "آخر Servicing Stack مثبت: " + d.SSU.Name
		if d.SSU.InstallTime != "" {
			line += " — اتثبّت " + d.SSU.InstallTime
		}
		L = append(L, line)
	} else {
		L = append(L, "آخر Servicing Stack مثبت: مش مقروء — مفيش حزمة ServicingStack في رد dism")
	}
	if d.Packages > 0 {
		L = append(L, "عدد الحزم المثبتة: "+strconv.Itoa(d.Packages))
	}
	if len(d.CBSTail) > 0 {
		L = append(L, "آخر أخطاء في سجل ويندوز (CBS):")
		for _, s := range d.CBSTail {
			L = append(L, "- "+s)
		}
	}
	for _, n := range d.Notes {
		L = append(L, n)
	}
	if d.Why != "" {
		L = append(L, "ملاحظة: "+d.Why)
	}
	return strings.Join(L, "\n")
}

// wudiagPayload: نتيجة أمر القراءة للقناة والواجهة.
func wudiagPayload() map[string]any {
	d := collectWUDiag()
	txt := buildWUDiagText(d)
	out := map[string]any{
		"ok":       d.Why == "",
		"packages": d.Packages,
		"text":     txt,
		"line":     firstLine(txt),
	}
	if d.SSUOK {
		out["ssu"] = d.SSU.Name
		out["ssuWhen"] = d.SSU.InstallTime
		out["ssuRev"] = ssuRev(d.SSU.Name)
	}
	if d.FailOK {
		out["failCode"] = d.FailCode
		out["failText"] = d.FailText
		out["failAt"] = d.FailAt
	}
	if len(d.CBSTail) > 0 {
		// 1.4.46: آخر خطأ من سجل CBS بيتبعت في الملخص كمان، لأن سطر القناة
		// كان بيوصل من غير سبب الرفض الحقيقي.
		out["cbs"] = d.CBSTail
	}
	if d.Why != "" {
		out["why"] = d.Why
	}
	return out
}

// firstLine: أول سطر من نص طويل.
func firstLine(s string) string {
	if i := strings.Index(s, "\n"); i >= 0 {
		return s[:i]
	}
	return s
}
