package main

// 1.4.24: سطر واحد بكل اللي محتاجينه لاتخاذ قرار تسطيب/ترقية ويندوز،
// مقروء من الجهاز نفسه. أي حقل مش مقروء بيقول «مش مقروء» وسببه — مش صفر.

import (
	"fmt"
	"strings"
)

func advStr(d map[string]any, k string) string {
	if d == nil {
		return ""
	}
	v, ok := d[k]
	if !ok || v == nil {
		return ""
	}
	s := strings.TrimSpace(fmt.Sprint(v))
	if s == "<nil>" || s == "null" {
		return ""
	}
	return s
}

func installAdviceLine(d map[string]any, why string) string {
	if why != "" {
		return "قراءة جهاز التسطيب فشلت: " + firstN(why, 160)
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
	if v := advStr(d, "RAM"); v != "" {
		b = append(b, "الرام: "+v+" بايت")
	}
	if v := advStr(d, "Free"); v != "" {
		if t := advStr(d, "Total"); t != "" {
			b = append(b, "C: فاضي "+v+" من "+t+" بايت")
		} else {
			b = append(b, "C: فاضي "+v+" بايت")
		}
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
		if e := advStr(d, "TpmEnabled"); e != "" {
			s += "، مفعّل=" + e
		}
		if a := advStr(d, "TpmActivated"); a != "" {
			s += "، مُفعَّل بالكامل=" + a
		}
		b = append(b, s)
	} else if e := advStr(d, "TpmErr"); e != "" {
		b = append(b, "TPM: مش مقروء — "+firstN(e, 80))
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
			n := advStr(m, "FriendlyName")
			bus := advStr(m, "BusType")
			part := advStr(m, "PartitionStyle")
			s := n
			if bus != "" {
				s += " [" + bus + "]"
			}
			if part != "" {
				s += " " + part
			}
			if strings.TrimSpace(s) != "" {
				ds = append(ds, s)
			}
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
