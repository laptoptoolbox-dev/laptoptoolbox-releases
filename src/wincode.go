package main

// 1.3.24: كود ويندوز الأصلي ما يتخفاش. أي خطأ معاه كود بيتعرض للمستخدم مع
// تفسير عربي، والكود الثابت R-01 بيفضل للحالة اللي مفيش فيها كود خالص.

import (
	"errors"
	"fmt"
	"syscall"
)

// winCodeErr: خطأ بكود ويندوز أصلي (HRESULT أو كود من نظام الملفات).
type winCodeErr struct {
	Code uint32
	Op   string
}

func (e winCodeErr) Error() string { return fmt.Sprintf("%s (كود 0x%x)", e.Op, e.Code) }

// errWinCode: بيستخرج كود ويندوز من الخطأ لو موجود.
func errWinCode(err error) (uint32, bool) {
	if err == nil {
		return 0, false
	}
	var wc winCodeErr
	if errors.As(err, &wc) && wc.Code != 0 {
		return wc.Code, true
	}
	var en syscall.Errno
	if errors.As(err, &en) && uint32(en) != 0 {
		return uint32(en), true
	}
	return 0, false
}

// winCodeArabic: تفسير عربي قصير لأكواد ويندوز اللي بتظهر في الحذف.
func winCodeArabic(code uint32) string {
	switch code {
	case 5, 0x80070005:
		return "مفيش صلاحية على الملف — محتاج صلاحية مدير"
	case 0x8000ffff:
		return "ويندوز رفض العملية (E_UNEXPECTED): ملفات محمية أو سلة تالفة، ومحتاجة صلاحية مدير"
	case 32:
		return "الملف مستخدم من برنامج تاني"
	case 2, 3:
		return "الملف مش موجود خلاص"
	}
	return "خطأ ويندوز غير معروف"
}

// winCodeLine: «(كود ويندوز 0x8000ffff — التفسير)».
func winCodeLine(code uint32) string {
	return fmt.Sprintf("(كود ويندوز 0x%x — %s)", code, winCodeArabic(code))
}

// permAfterTakeownErr: الحذف رفض رغم إننا أخدنا الملكية ووسّعنا الصلاحية.
// السبب لازم يقول ده بالحرف بدل «مفيش صلاحية» اللي مضللة بعد الرفع.
type permAfterTakeownErr struct{ err error }

func (e permAfterTakeownErr) Error() string { return e.err.Error() }
func (e permAfterTakeownErr) Unwrap() error { return e.err }
