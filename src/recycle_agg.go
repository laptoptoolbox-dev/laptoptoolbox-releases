package main

// 1.3.19: سلة المحذوفات على كل الأقراص الثابتة، مش قرص النظام بس.
// كان العيب إن البند بيسأل ويندوز عن C:\ وبس، فالملفات اللي مكانها الأصلي
// على D:\ تتحسب صفر، والتفريغ يرجّع «السلة فاضية» وهو مش فاضي.

import (
	"fmt"
	"strings"
)

type recycleQueryFunc func(root string) (bytes int64, items int64, err error)

// listFixedDriveRoots: نقطة استبدال للاختبار — في ويندوز بترجّع جذور الأقراص الثابتة.
var listFixedDriveRoots = fixedDriveRoots

// recycleRoots: جذور الأقراص اللي بنسأل عنها. لو العدّ ما رجعش حاجة، بنرجع لقرص النظام.
func recycleRoots() []string {
	if roots := listFixedDriveRoots(); len(roots) > 0 {
		return roots
	}
	if _, d := sysVars(); len(d) >= 2 && d[1] == ':' {
		return []string{strings.ToUpper(d[:1]) + `:\`}
	}
	return nil
}

// sysDriveLetter: حرف قرص النظام من غير النقطتين. مصدر واحد للاسم والحكم
// والقياس، عشان الاسم مايقولش «C» وهو بيقيس قرص تاني.
func sysDriveLetter() string {
	_, d := sysVars()
	if len(d) >= 2 && d[1] == ':' {
		return strings.ToUpper(d[:1])
	}
	return "C"
}

// recycleRootsC: سلة قرص النظام بس. البند اللي بيظهر للمستخدم اسمه «سلة
// المحذوفات على C»، والقياس والتنفيذ الاتنين بيقفوا على C — أي قرص تاني
// مايتلمسش ومايتحسبش في مساحة C.
func recycleRootsC() []string {
	letter := sysDriveLetter() + ":"
	out := []string{}
	for _, r := range recycleRoots() {
		if strings.HasPrefix(strings.ToUpper(r), letter+`\`) || strings.EqualFold(strings.TrimSuffix(r, `\`), letter) {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		out = append(out, letter+`\`)
	}
	return out
}

// recycleEmptyResult: تصنيف نتيجة SHEmptyRecycleBinW.
// S_FALSE (1) معناه السلة فاضية أصلًا — ده نجاح، مش فشل.
func recycleEmptyResult(r uintptr) error {
	switch r {
	case 0, 1:
		return nil
	}
	// 1.3.24: الكود الأصلي بيتحفظ كنوع خطأ، عشان يظهر للمستخدم بتفسيره.
	return winCodeErr{Code: uint32(r), Op: "ويندوز رفض تفريغ سلة المحذوفات"}
}

// recycleDrivesLine: تفصيل لكل قرص في سطر واحد، عشان اللوحة تقول الأرقام
// بنفس طريقة التنفيذ.
func recycleDrivesLine(drives []recycleDriveScanResult) string {
	parts := []string{}
	for _, d := range drives {
		// 1.3.27: اللي بيطلع من الجهاز هو حرف القرص بس (C:)، مش مسار فولدر.
		root := driveLetter(d.Root)
		if root == "" {
			root = "قرص"
		}
		if d.Err != "" {
			parts = append(parts, root+" غير مقروء: "+d.Err)
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %d ملف %s", root, d.Files, fmtMb(d.Bytes)))
	}
	return strings.Join(parts, " · ")
}

// driveLetter: "C:\\$Recycle.Bin\\" → "C:". أي مسار مش مطلق بيرجّع "".
// ده الحد الوحيد المسموح بيه في أي حمولة بتطلع من الجهاز: حرف القرص.
func driveLetter(p string) string {
	v := strings.TrimSpace(p)
	if len(v) < 2 || v[1] != ':' {
		return ""
	}
	c := v[0]
	if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
		return strings.ToUpper(string(c)) + ":"
	}
	return ""
}

func fmtMb(b int64) string {
	if b >= 1073741824 {
		return fmt.Sprintf("%.2f جيجابايت", float64(b)/1073741824)
	}
	return fmt.Sprintf("%d ميجابايت", b/1048576)
}
