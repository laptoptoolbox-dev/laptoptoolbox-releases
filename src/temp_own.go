package main

// 1.4.61 (بموافقة سبكي الصريحة، عن طريق main): تنظيف المجلدات المقفولة جوه
// مجلد المؤقتات بس. سبكي قال «تمام خده» على الإجراء ده تحديدًا.
//
// الحدود اللي مفيش استثناء فيها:
//   ١) جوه مجلد المؤقتات بس (%TEMP%) — أي مسار برّاه بيترفض قبل أي لمس.
//   ٢) لو فيه تحديث ويندوز أو تنزيل نسخة شغال، مفيش أي تنفيذ.
//   ٣) أي مجلد اتعدّل في آخر ساعة بيتخطى — ممكن يكون مثبّت شغال دلوقتي.
//   ٤) ناخد الملكية، بعدين نحذف، وكل مجلد وملف بيتسجل باسمه وحجمه ونتيجته.
//   ٥) فشل الحذف = يتساب زي ما هو، ويتسجل سببه، ونكمل. مفيش حذف بالإجبار
//      ومفيش أي خطوة بتطلب إعادة تشغيل.

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

const (
	// ownMinAge: أقل عمر للمجلد قبل ما نلمسه.
	ownMinAge = time.Hour
	// ownMaxDepth: أقصى عمق بننزل فيه. أعمق من كده مش بنلمس.
	ownMaxDepth = 6
)

// tempOwnRoot: جذر المؤقتات الفعلي على الجهاز، بعد نفس فحوص الأمان.
func tempOwnRoot() (string, error) {
	root := filepath.Clean(os.Getenv("TEMP"))
	if root == "" || root == "." {
		return "", errors.New("مش قادر أعرف مجلد المؤقتات على الجهاز")
	}
	if !tempPathSafe(root) {
		return "", errors.New("مسار المؤقتات على الجهاز مش مسار آمن للتنظيف")
	}
	return root, nil
}

// ownBusyWhy: الأسباب اللي بتوقف التنفيذ كله — مش تخطي بند، وقفة كاملة.
func ownBusyWhy() string {
	if lcuRunning() {
		return "فيه تحديث ويندوز تجميعي شغال دلوقتي — استنى يخلص"
	}
	if st := isoSnapshot(); st.Active {
		return "فيه تنزيل نسخة ويندوز شغال دلوقتي — استنى يخلص"
	}
	if cleanRunningNow() {
		return "فيه تنفيذ تنظيف شغال دلوقتي — استنى يخلص"
	}
	return ""
}

type ownStat struct {
	Dirs    int
	Freed   int64
	Deleted int
	Failed  int
	// 1.4.61 (ملاحظة الجودة): عدد المجلدات اللي حجمها مش مقاس. الرقم ده هو
	// اللي بيتقال بدل ما نكتب «تحرّر 0» بثقة وهو مش مقاس.
	Unmeasured int
}

// tempOwnClean: التنفيذ الكامل. بيرجع الملخص، وكل صف بيتحفظ في قايمة الملفات
// اللي القناة بتقراها (clean-skips).
func tempOwnClean(now time.Time) (map[string]any, error) {
	root, err := tempOwnRoot()
	if err != nil {
		return nil, err
	}
	if why := ownBusyWhy(); why != "" {
		return nil, errors.New(why)
	}
	if err := resClaim("clean-own", "clean-op"); err != nil {
		return nil, err
	}
	defer resRelease("clean-own", "clean-op")

	_, drive := sysVars()
	before, _, _ := freeBytes(drive + `\`)
	resetCleanRows()
	st := ownStat{}
	ownWalk(root, root, now, 0, &st)
	after, _, _ := freeBytes(drive + `\`)
	saveCleanRows("own", "المجلدات المقفولة في المؤقتات")

	out := map[string]any{
		"n":              st.Dirs,
		"deleted":        st.Deleted,
		"failed":         st.Failed,
		"free_before_mb": int(before / MB),
		"free_after_mb":  int(after / MB),
	}
	// مفيش رقم إجمالي إلا لو فيه قياس فعلي. اللي مش مقاس بيتقال عليه مش مقاس.
	if st.Dirs-st.Unmeasured > 0 {
		out["freed_mb"] = int(st.Freed / MB)
	}
	if st.Unmeasured > 0 {
		out["unmeasured"] = st.Unmeasured
	}
	logEv("clean-own", map[string]any{"dirs": st.Dirs, "deleted": st.Deleted, "failed": st.Failed, "freed_mb": int(st.Freed / MB)})
	return out, nil
}

// ownWalk: بيمشي على الشجرة. أي مجلد مش قادر يتقرا = مقفول، فبندخل عليه
// بالقواعد. أي مجلد عادي بننزل جواه.
func ownWalk(root, dir string, now time.Time, depth int, st *ownStat) {
	if depth > ownMaxDepth {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		ownLockedDir(root, dir, now, st)
		return
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if !inside(root, p) {
			continue
		}
		if !e.IsDir() {
			continue
		}
		ownWalk(root, p, now, depth+1, st)
	}
}

// ownLockedDir: مجلد مقفول: العمر، الحجم، الملكية، الحذف، والتسجيل.
func ownLockedDir(root, dir string, now time.Time, st *ownStat) {
	st.Dirs++
	info, err := os.Stat(dir)
	if err != nil {
		st.Failed++
		addCleanRow(dir, 0, false, rowFailed, "مقدرتش أقرا بيانات المجلد: "+firstN(errWhy(err), 80))
		return
	}
	// ٣) أي حاجة اتعدّلت في آخر ساعة مش بنلمسها.
	if age := now.Sub(info.ModTime()); age < ownMinAge {
		st.Failed++
		addCleanRow(dir, 0, false, rowSkipped, "اتعدّل في آخر ساعة — ممكن يكون مثبّت شغال دلوقتي")
		return
	}
	size, sizeOK, _ := dirSize(dir, cleanCapBig)
	if !sizeOK {
		st.Unmeasured++
	}
	// ١) مفيش أي لمس برّه مجلد المؤقتات.
	if !inside(root, dir) {
		st.Failed++
		addCleanRow(dir, size, sizeOK, rowSkipped, "برّه مجلد المؤقتات — مش بنلمسه")
		return
	}
	// ٤) الملكية الأول، بعدين الحذف.
	//
	// 1.4.61 (إثبات ويندوز): takeown بـ/R لوحده بيفشل لو المجلد نفسه مش مقروء،
	// فبناخد ملكية المجلد نفسه الأول، وبعدين نصفّر الـACL ونمنح المدير، وبعدها
	// ننزل بالملكية على اللي جوه. أي خطوة منهم ممكن تفشل لوحدها (avec /C) —
	// والمهم نتيجة الحذف في الآخر.
	if err := hidden("takeown.exe", "/F", dir, "/A"); err != nil {
		st.Failed++
		addCleanRow(dir, size, sizeOK, rowFailed, "أخذ ملكية المجلد فشل: "+firstN(errWhy(err), 80))
		return
	}
	hidden("icacls.exe", dir, "/reset")
	hidden("icacls.exe", dir, "/grant", "*S-1-5-32-544:(OI)(CI)F", "/T", "/C", "/Q")
	hidden("takeown.exe", "/F", dir, "/R", "/A", "/D", "Y")
	hidden("cmd.exe", "/C", "rd", "/s", "/q", dir)
	// 1.4.61: المجلد اللي اتمسح مش موجود، وdirSize بيرجّع «مش مقروء» — وده
	// كان بيتحسب فشل. الحكم الصح: مش موجود = اتمسح.
	if _, statErr := os.Stat(dir); os.IsNotExist(statErr) {
		st.Deleted++
		if sizeOK {
			st.Freed += size
		}
		addCleanRow(dir, size, sizeOK, rowDeleted, "")
		return
	}
	left, leftOK, _ := dirSize(dir, cleanCapBig)
	if leftOK && left == 0 {
		// اتمسح خلاص.
		st.Deleted++
		if sizeOK {
			st.Freed += size
		}
		// (الفرع ده بقى نادر بعد حكم os.IsNotExist، ولسه بيحسب المساحة.)
		addCleanRow(dir, size, sizeOK, rowDeleted, "")
		return
	}
	// ٥) فشل: يتساب، يتسجل سببه، ونكمل.
	st.Failed++
	freed := int64(0)
	if sizeOK && leftOK && size > left {
		freed = size - left
		st.Freed += freed
	}
	addCleanRow(dir, size, sizeOK, rowFailed, "الحذف ما كملش — سايب زي ما هو ("+itoa(int(freed/MB))+" ميجا اتحرّرت)")
}
