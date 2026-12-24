package main

// 1.4.69: تقرير المساحة التلقائي في أول تشغيل.
//
// ليه: القرار المعلّق (نكمل تنضيف لحد ٢٠ جيجا ولا نغيّر مسار التسطيب) محتاج
// أرقام من الجهاز نفسه. الجهاز ماردّش على القناة من ١٨ ديسمبر، فأول ما يفتح
// البرنامج لازم يقرأ ويكتب الأرقام لوحده، من غير أي ضغطة.
//
// التقرير بيقيس: الفاضي والإجمالي على C وD، والبنود الكبيرة القابلة للنقل
// (كاش أوفيس، ملف الإسبات، مجلد الألعاب، المؤقتات، سلة المحذوفات)، ومجموع
// اللي هيتوفّر لو اتنقلوا. أي بند مش مقاس بيتكتب «مش مقاس» مش صفر.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// spaceDrive: قرص بمساحته.
type spaceDrive struct {
	Letter   string `json:"letter"`
	Free     int64  `json:"free"`
	Total    int64  `json:"total"`
	Measured bool   `json:"measured"`
}

// spaceItem1469: بند واحد في التقرير.
type spaceItem1469 struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Path     string `json:"path,omitempty"`
	Bytes    int64  `json:"bytes"`
	Measured bool   `json:"measured"`
	Moveable bool   `json:"moveable"`
	Note     string `json:"note,omitempty"`
}

// spaceReport1469: التقرير كامل.
type spaceReport1469 struct {
	At       string          `json:"at"`
	Version  string          `json:"version"`
	OS       string          `json:"os"`
	Drives   []spaceDrive    `json:"drives"`
	Items    []spaceItem1469 `json:"items"`
	Moveable int64           `json:"moveable_total"`
	Needed   int64           `json:"install_needed"`
	// 1.4.70 (ملاحظة الـQA): الرقم المجمّع مايتكتبش صفر وهو مش مقاس. لو قراءة
	// C فشلت، needed/short بيتكتبوا صفر + علم صريح إنهم مش مقاسين.
	NeededMeasured bool  `json:"install_needed_measured"`
	Short          int64 `json:"install_short"`
	ShortMeasured  bool  `json:"install_short_measured"`
	// 1.4.73: القرار نفسه — الخطوة الجاية اللي البرنامج بيوصي بيها.
	NextStep nextStep `json:"next_step"`
	Note     string   `json:"note"`
}

// installNeededBytes: اللي الترقية في مكانها محتاجاه على C (الحد الأعلى ٢٥ جيجا).
const installNeededBytes = int64(25) << 30

func spaceReportPath() string { return filepath.Join(dataDirPath(), "space-report.json") }
func spaceReportMark() string { return filepath.Join(dataDirPath(), "space-report.done") }

// driveOf: بيقيس قرص لو موجود.
func driveOf(letter string) spaceDrive {
	d := spaceDrive{Letter: letter}
	free, total, ok := freeBytes(letter + `:\`)
	if ok && total > 0 {
		d.Free, d.Total, d.Measured = free, total, true
	}
	return d
}

// measureDirItem: بند مجلد — لو مش موجود أو مقدرناش نقراه، «مش مقاس».
func measureDirItem(id, name, path string, limit time.Duration, moveable bool, note string) spaceItem1469 {
	it := spaceItem1469{ID: id, Name: name, Path: path, Moveable: moveable, Note: note}
	if runtime.GOOS != "windows" {
		return it
	}
	if _, err := os.Stat(path); err != nil {
		return it
	}
	// dirSize بيرجّع (الحجم، جزئي، موجود) — الموجود هو التالت مش التاني.
	n, _, found := dirSize(path, limit)
	if found {
		it.Bytes, it.Measured = n, true
	}
	return it
}

// measureFileItem: بند ملف واحد (زي hiberfil.sys).
func measureFileItem(id, name, path string, moveable bool, note string) spaceItem1469 {
	it := spaceItem1469{ID: id, Name: name, Path: path, Moveable: moveable, Note: note}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return it
	}
	it.Bytes, it.Measured = st.Size(), true
	return it
}

// buildSpaceReport1469: بيقيس كل حاجة ويكتب التقرير.
func buildSpaceReport1469() spaceReport1469 {
	r := spaceReport1469{
		At:      time.Now().Format(time.RFC3339),
		Version: version,
		OS:      runtime.GOOS,
		Note:    "أي بند مش مقاس مكتوب عليه «مش مقاس» — مفيش صفر كداب. النقل لـD بيتم بموافقة المستخدم بس.",
	}
	r.Drives = []spaceDrive{driveOf("C"), driveOf("D")}

	temp := os.Getenv("TEMP")
	if temp == "" {
		temp = `C:\Windows\Temp`
	}
	r.Items = []spaceItem1469{
		measureDirItem("msocache", "كاش مثبّت أوفيس (MSOCache)", `C:\MSOCache`, 25*time.Second, true,
			"إصلاح أوفيس بعد كده ممكن يطلب مصدر التثبيت."),
		measureFileItem("hiberfil", "ملف الإسبات (hiberfil.sys)", `C:\hiberfil.sys`, false,
			"مش بيتنقل — بيتقفل من إعدادات الإسبات."),
		measureDirItem("games", "مجلد الألعاب", `C:\Games`, 15*time.Second, true, ""),
		measureDirItem("temp", "مؤقتات النظام", temp, 15*time.Second, false,
			"بيتنضّف مش بيتنقل، وجزء منه ملفات مقفولة."),
		measureDirItem("wintemp", "مؤقتات ويندوز", `C:\Windows\Temp`, 15*time.Second, false, ""),
		measureDirItem("recycle", "سلة المحذوفات", `C:\$Recycle.Bin`, 15*time.Second, false,
			"بتتفضّى مش بتتنقل."),
	}
	for _, it := range r.Items {
		if it.Moveable && it.Measured {
			r.Moveable += it.Bytes
		}
	}
	finalizeSpaceReport1469(&r)
	r.NextStep = nextStepFromReport(r)
	return r
}

// finalizeSpaceReport1469: بيحسب المجموعات، وبيسيب اللي مش مقاس «مش مقاس».
func finalizeSpaceReport1469(r *spaceReport1469) {
	if len(r.Drives) == 0 || !r.Drives[0].Measured {
		r.Needed, r.NeededMeasured = 0, false
		r.Short, r.ShortMeasured = 0, false
		return
	}
	r.Needed, r.NeededMeasured = installNeededBytes, true
	if r.Drives[0].Free+r.Moveable < r.Needed {
		r.Short, r.ShortMeasured = r.Needed-(r.Drives[0].Free+r.Moveable), true
		return
	}
	r.Short, r.ShortMeasured = 0, true
}

// writeSpaceReport1469: بيكتب التقرير على القرص وبيسجّله في السجل.
func writeSpaceReport1469() (spaceReport1469, error) {
	r := buildSpaceReport1469()
	b, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return r, err
	}
	if err := os.MkdirAll(dataDirPath(), 0o700); err != nil {
		return r, err
	}
	if err := os.WriteFile(spaceReportPath(), b, 0o600); err != nil {
		return r, err
	}
	ev := map[string]any{"moveable": r.Moveable}
	if r.NeededMeasured {
		ev["needed"] = r.Needed
	} else {
		ev["needed"] = "مش مقاس"
	}
	if r.ShortMeasured {
		ev["short"] = r.Short
	} else {
		ev["short"] = "مش مقاس"
	}
	if len(r.Drives) > 0 && r.Drives[0].Measured {
		ev["c_free"] = r.Drives[0].Free
		ev["c_total"] = r.Drives[0].Total
	}
	if len(r.Drives) > 1 && r.Drives[1].Measured {
		ev["d_free"] = r.Drives[1].Free
		ev["d_total"] = r.Drives[1].Total
	}
	ev["next_step"] = r.NextStep.ID
	logEv("space-report", ev)
	return r, nil
}

// maybeSpaceReportFirstRun: أول تشغيل بس — بيقرا ويكتب من غير ما يستنى حد.
func maybeSpaceReportFirstRun() {
	if _, err := os.Stat(spaceReportMark()); err == nil {
		return
	}
	if _, err := writeSpaceReport1469(); err != nil {
		logEv("space-report-fail", map[string]any{"err": err.Error()})
		return
	}
	_ = os.WriteFile(spaceReportMark(), []byte(time.Now().Format(time.RFC3339)), 0o600)
}
