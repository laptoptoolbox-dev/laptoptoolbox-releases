package main

// 1.4.24: سطر واحد بكل اللي محتاجينه لاتخاذ قرار تسطيب/ترقية ويندوز،
// مقروء من الجهاز نفسه. أي حقل مش مقروء بيقول «مش مقروء» وسببه — مش صفر.
//
// 1.4.25:
//  1. الأحجام بتتكتب جيجا/ميجا. كانت بتطلع بالصيغة العلمية (4.126466048e+09)
//     لأن fmt.Sprint على float64 بيطبع الرقم كده.
//  2. اسم القرص مابيتطبعش أصلًا (بصمة جهاز) — النوع SSD/HDD ونظام التقسيم بس.
//  3. نص خطأ ويندوز بيتنضّف (UTF-8 صالح بس) وبيتحوّل لعربي بكوده،
//     فمفيش حروف مشفّرة ولا إنجليزي خام في السطر.

import (
	"errors"
	"fmt"
	"strings"
)

// advClean: نص جاي من ويندوز — UTF-8 صالح بس، من غير حروف تحكم ولا مسافات مكررة.
// حرف الاستبدال (U+FFFD) بيتشال كمان: معناه إن بايتات القراءة كانت مش UTF-8،
// ومفيش داعي المستخدم يشوف مكانها علامات استفهام.
func advClean(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\ufffd':
			return -1
		case r < 0x20 || r == 0x7f:
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func advStr(d map[string]any, k string) string {
	if d == nil {
		return ""
	}
	v, ok := d[k]
	if !ok || v == nil {
		return ""
	}
	s := advClean(fmt.Sprint(v))
	if s == "<nil>" || s == "null" {
		return ""
	}
	return s
}

// advNum: رقم مقروء فعلًا. صفر أو سالب أو مش رقم = مش مقروء — مفيش قيمة بتتخترع.
func advNum(d map[string]any, k string) (int64, bool) {
	if d == nil {
		return 0, false
	}
	switch v := d[k].(type) {
	case float64:
		if v > 0 {
			return int64(v), true
		}
	case int64:
		if v > 0 {
			return v, true
		}
	case int:
		if v > 0 {
			return int64(v), true
		}
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return 0, false
		}
		var n int64
		for _, r := range s {
			if r < '0' || r > '9' {
				return 0, false
			}
			n = n*10 + int64(r-'0')
		}
		if n > 0 {
			return n, true
		}
	}
	return 0, false
}

// advBool: نعم/لأ لحالة مقروءة، وفاضي لو مش مقروءة.
func advBool(d map[string]any, k string) string {
	if d == nil {
		return ""
	}
	switch x := d[k].(type) {
	case bool:
		if x {
			return "نعم"
		}
		return "لأ"
	case float64:
		if x != 0 {
			return "نعم"
		}
		return "لأ"
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "1":
			return "نعم"
		case "false", "0":
			return "لأ"
		}
	}
	return ""
}

// advBytes: حجم بصيغة مقروءة. الجيجا هنا ١٠٢٤ ميجا — نفس اللي ويندوز بيعرضه.
func advBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return ftoa(float64(n)/float64(int64(1)<<30), 1) + " جيجا"
	case n >= 1<<20:
		return ftoa(float64(n)/float64(int64(1)<<20), 0) + " ميجا"
	default:
		return ftoa(float64(n)/1024, 0) + " كيلو"
	}
}

// advDiskType: نوع القرص زي ما ويندوز بيقوله. أي حاجة غير SSD/HDD = مش مقروء.
func advDiskType(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "SSD":
		return "SSD"
	case "HDD":
		return "HDD"
	}
	return ""
}

func installAdviceLine(d map[string]any, why string) string {
	if why != "" {
		return "قراءة جهاز التسطيب فشلت: " + firstN(errWhy(errors.New(why)), 160)
	}
	var b []string
	if v := advStr(d, "Caption"); v != "" {
		if bld := advStr(d, "Build"); bld != "" {
			v += " (بناء " + bld + ")"
		}
		b = append(b, v)
	}
	if v := advStr(d, "Cpu"); v != "" {
		if c := advStr(d, "CpuCores"); c != "" && c != "0" {
			v += " (" + c + " أنوية)"
		}
		b = append(b, "المعالج: "+v)
	}
	if n, ok := advNum(d, "RAM"); ok {
		b = append(b, "الرام: "+advBytes(n))
	} else {
		b = append(b, "الرام: مش مقروء")
	}
	free, freeOK := advNum(d, "Free")
	total, totalOK := advNum(d, "Total")
	switch {
	case freeOK && totalOK:
		b = append(b, "C: فاضي "+advBytes(free)+" من "+advBytes(total))
	case freeOK:
		b = append(b, "C: فاضي "+advBytes(free))
	default:
		b = append(b, "C: مش مقروء")
	}
	if v := advStr(d, "Firmware"); v != "" {
		b = append(b, "الإقلاع: "+v)
	}
	switch advStr(d, "SecureBoot") {
	case "1":
		b = append(b, "Secure Boot: مفعّل")
	case "0":
		b = append(b, "Secure Boot: مغلق")
	default:
		b = append(b, "Secure Boot: مش مقروء")
	}
	if v := advStr(d, "Tpm"); v != "" {
		s := "TPM: " + v
		if e := advBool(d, "TpmEnabled"); e != "" {
			s += "، مفعّل=" + e
		}
		if a := advBool(d, "TpmActivated"); a != "" {
			s += "، مُفعَّل بالكامل=" + a
		}
		b = append(b, s)
	} else if e := advStr(d, "TpmErr"); e != "" {
		b = append(b, "TPM: مش مقروء — "+firstN(errWhy(errors.New(e)), 90))
	} else {
		b = append(b, "TPM: مش مقروء")
	}
	if disks, ok := d["Disks"].([]any); ok && len(disks) > 0 {
		var ds []string
		for i, it := range disks {
			if i >= 3 {
				break
			}
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			// 1.4.25: اسم القرص مابيتطبعش — نوعه ونظام تقسيمه بس.
			t := advDiskType(advStr(m, "MediaType"))
			if t == "" {
				t = "النوع مش مقروء"
			}
			if p := advStr(m, "PartitionStyle"); p != "" {
				t += " · " + p
			}
			ds = append(ds, t)
		}
		if len(ds) > 0 {
			b = append(b, "الأقراص: "+strings.Join(ds, " · "))
		}
	}
	if len(b) == 0 {
		return "قراءة جهاز التسطيب رجعت فاضية"
	}
	return strings.Join(b, " · ")
}
