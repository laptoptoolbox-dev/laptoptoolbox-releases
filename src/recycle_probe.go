package main

// 1.3.22: تشخيص سلة المحذوفات — قراءة بس.
// السؤال اللي بندور عليه: ليه البرنامج بيعدّ ٧٦٠ ملف على C:\$Recycle.Bin
// ومفيش حاجة بتتمسح؟ الفحص ده بيفتح كل ملف بصلاحية حذف من غير ما يحذف،
// وبيرجّع كود الخطأ لكل ملف (صلاحية / مستخدم من برنامج تاني / مش موجود)،
// وبيرجّع كمان SID المستخدم اللي البرنامج شغال تحته عشان نقارنه بفولدر الـSID.
// مفيش أي مسار ولا اسم ملف بيطلع بره الجهاز.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// recycleProbeSID: نتيجة فحص فولدر SID واحد.
type recycleProbeSID struct {
	Folder    int            `json:"folder"` // ترقيم بس، مفيش SID في الرد
	Files     int            `json:"files"`
	Deletable int            `json:"deletable"`
	Codes     map[string]int `json:"codes"` // كود الخطأ → عدد الملفات
	Sample    string         `json:"sample,omitempty"`
}

// recycleProbeDrive: نتيجة فحص قرص.
type recycleProbeDrive struct {
	Root string            `json:"root"`
	SIDs []recycleProbeSID `json:"sids"`
	Err  string            `json:"err,omitempty"`
}

// recycleProbeReport: التقرير الكامل.
type recycleProbeReport struct {
	CurrentSID string              `json:"-"` // على الجهاز بس، مش بيطلع في الرد
	Match      bool                `json:"sid_folder_matches_current_user"`
	Drives     []recycleProbeDrive `json:"drives"`
	Summary    string              `json:"summary"`
}

// probeCanDelete: بيفتح الملف بصلاحية حذف من غير ما يحذف.
// نجاح = الملف قابل للمسح دلوقتي. فشل = بيرجّع السبب بالعربي.
func probeCanDelete(p string, openForDelete func(string) error) (bool, string) {
	if err := openForDelete(p); err != nil {
		return false, recycleErrArabic(err)
	}
	return true, ""
}

// recycleProbe: بيمشي على كل الأقراص وكل فولدر SID، وبيعدّ القابل للمسح
// وغير القابل مع سبب كل فشل. مابيغيّرش أي حاجة على القرص.
func recycleProbe(roots []string, currentSID string, openForDelete func(string) error) recycleProbeReport {
	rep := recycleProbeReport{CurrentSID: currentSID, Drives: []recycleProbeDrive{}}
	match := false
	for _, root := range roots {
		d := recycleProbeDrive{Root: root, SIDs: []recycleProbeSID{}}
		base := recycleBinDir(root)
		entries, err := os.ReadDir(base)
		if err != nil {
			if !os.IsNotExist(err) {
				d.Err = recycleErrArabic(err)
			}
			rep.Drives = append(rep.Drives, d)
			continue
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			s := recycleProbeSID{Folder: len(d.SIDs) + 1, Codes: map[string]int{}}
			if currentSID != "" && e.Name() == currentSID {
				match = true
			}
			_ = filepath.WalkDir(filepath.Join(base, e.Name()), func(p string, de os.DirEntry, werr error) error {
				if werr != nil || de.IsDir() {
					return nil
				}
				s.Files++
				ok, why := probeCanDelete(p, openForDelete)
				if ok {
					s.Deletable++
					return nil
				}
				s.Codes[why]++
				if s.Sample == "" {
					s.Sample = why
				}
				return nil
			})
			d.SIDs = append(d.SIDs, s)
		}
		rep.Drives = append(rep.Drives, d)
	}
	rep.Match = match
	rep.Summary = recycleProbeSummary(rep)
	return rep
}

// recycleProbeSummary: سطر واحد يقول الحقيقة بالأرقام.
func recycleProbeSummary(rep recycleProbeReport) string {
	total, ok, bad := 0, 0, 0
	firstWhy := ""
	for _, d := range rep.Drives {
		for _, s := range d.SIDs {
			total += s.Files
			ok += s.Deletable
			bad += s.Files - s.Deletable
			if firstWhy == "" && s.Sample != "" {
				firstWhy = s.Sample
			}
		}
	}
	out := fmt.Sprintf("سلة المحذوفات: %d ملف، قابل للمسح %d، مرفوض %d", total, ok, bad)
	if firstWhy != "" {
		out += " — أول سبب: " + firstWhy
	}
	if rep.CurrentSID != "" {
		if rep.Match {
			out += " — فيه فولدر للمستخدم الحالي"
		} else {
			out += " — مفيش فولدر للمستخدم الحالي (الملفات لمستخدم تاني)"
		}
	}
	return out
}

// probePayload: الحمولة اللي بتطلع من الجهاز بعد فحص السلة. 1.3.27: مسارات
// فولدرات السلة ماتطلعش — حرف القرص والأرقام وأسباب الفشل بس.
func probePayload(rep recycleProbeReport) map[string]any {
	drives := []map[string]any{}
	for _, d := range rep.Drives {
		drives = append(drives, map[string]any{"drive": driveLetter(d.Root), "sids": d.SIDs, "err": d.Err})
	}
	return map[string]any{"sid_match": rep.Match, "summary": rep.Summary, "drives": drives}
}
