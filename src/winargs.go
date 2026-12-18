package main

import "strings"

// joinWindowsArgs: تجميع الأرجومنتات لسطر أوامر ويندوز. كل أرجومنت فيه مسافة
// أو علامة تنصيص بيتحط بين علامتي تنصيص، وعلامات التنصيص اللي جواه بتتضاعف،
// والشرطة المائلة اللي قبل تنصيص بتتضاعف زي قاعدة ويندوز. من غير كده أي مسار
// فيه مسافة بيتقسم لأرجومنتين والنسخة المرفوعة تقوم بغلط.
func joinWindowsArgs(args []string) string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if a == "" {
			out = append(out, `""`)
			continue
		}
		if !strings.ContainsAny(a, " \t\"") {
			out = append(out, a)
			continue
		}
		var b strings.Builder
		b.WriteByte('"')
		bs := 0
		for _, r := range a {
			switch r {
			case '\\':
				bs++
				b.WriteRune(r)
			case '"':
				b.WriteString(strings.Repeat("\\", bs+1))
				b.WriteRune(r)
				bs = 0
			default:
				bs = 0
				b.WriteRune(r)
			}
		}
		b.WriteString(strings.Repeat("\\", bs))
		b.WriteByte('"')
		out = append(out, b.String())
	}
	return strings.Join(out, " ")
}
