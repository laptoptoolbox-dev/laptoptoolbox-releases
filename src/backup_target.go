package main

import (
	"os"
	"path/filepath"
	"strings"
)

// 1.3.49: مكان النسخة الاحتياطية بقى قرار المستخدم وحده.
//
// قبل كده البرنامج كان بيختار لوحده أكبر قرص غير قرص النظام ويكتب فيه. على
// جهاز صاحب البرنامج ده كان معناه إن مجرد الضغط على «احسب» بيختار D: ويبدأ
// يكتب عليه، وده قرص قال صراحةً إنه مايتلمسش. فاتشال الاختيار التلقائي خالص:
// مفيش مكان بيتحدد غير باختيار صريح من المستخدم، وD: مستثنى دائمًا حتى لو
// الطلب جه بمساره.
//
// 1.4.26 (14 ديسمبر 2026): صاحب البرنامج رجع واختار D: بنفسه، بعد ما اتعرض
// عليه صريح إن D: و C: على نفس الهارد فالنسخة بتحمي من خطر الترقية مش من عطل
// في الهارد. القايمة بقت فاضية بناءً على اختياره ده. الآلية نفسها باقية:
// أي قرص يتحط هنا بيتمنع مهما كان الطلب.

// backupForbiddenVolumes: أقراص ممنوع الكتابة عليها مهما كان الطلب.
var backupForbiddenVolumes = []string{}

// volumeOfPath: حرف القرص لأي مسار، بغض النظر عن نظام التشغيل اللي بنقرا عليه
// (الاختبارات بتشتغل على لينكس والمسار ممكن يكون ويندوزي).
func volumeOfPath(p string) string {
	p = strings.TrimSpace(p)
	if len(p) >= 2 && p[1] == ':' {
		c := p[0]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			return strings.ToUpper(p[:2])
		}
	}
	return ""
}

// backupVolumeForbidden: بيرجع سبب الرفض لو القرص مستثنى، أو فاضي.
func backupVolumeForbidden(dst string) string {
	v := volumeOfPath(dst)
	for _, f := range backupForbiddenVolumes {
		if v == f {
			return "القرص " + strings.TrimSuffix(f, ":") + ": مستثنى: مفيش نسخة احتياطية بتتكتب عليه. اختار مكانًا على قرص تاني."
		}
	}
	return ""
}

// backupDstProblem: بيراجع المكان اللي اختاره المستخدم، ويرجع سبب الرفض أو فاضي.
// مفيش أي اختيار تلقائي هنا: المكان الفاضي مرفوض، ومش بنستنتج مكانًا بدلًا منه.
func backupDstProblem(dst string, srcs []string) string {
	dst = strings.TrimSpace(dst)
	if dst == "" {
		return "اختار مكان النسخة الاحتياطية بنفسك أولًا: البرنامج مش بيختار مكان لوحده."
	}
	if why := backupVolumeForbidden(dst); why != "" {
		return why
	}
	if !filepath.IsAbs(dst) {
		return "مكان النسخة لازم يكون مسارًا كاملًا، زي C:\\Backups."
	}
	if st, err := os.Stat(dst); err != nil || !st.IsDir() {
		return "المكان اللي اختارته مش موجود أو مش مجلد."
	}
	for _, s := range srcs {
		if insidePath(dst, s) {
			return "مكان النسخة جوه " + filepath.Base(s) + " نفسه. اختار مكانًا برّه المجلدات اللي بتتنسخ."
		}
	}
	return ""
}

// backupFolderName: اسم المجلد اللي النسخة بتتكتب فيه، جوه المكان اللي اختاره المستخدم.
func backupFolderName() string { return "LaptopToolbox-backup" }
