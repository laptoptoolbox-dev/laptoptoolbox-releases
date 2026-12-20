package main

// 1.4.60 (طلب سبكي، عن طريق main): القناة كانت بتنفّذ التنظيف وتسكت عن اللي
// اتخطى، فالسؤال «الـ1.68 جيجا اللي فضلت في TEMP دي إيه؟» مكانش بيتجاوب
// إلا لو حد فتح البرنامج وضغط. دلوقتي كل ملف بيتعامل معاه بيتسجل باسمه وحجمه
// وسببه، والقناة بتقرا القايمة دي بصفحات — من غير أي ضغطة على الجهاز.
//
// قواعد الصدق هنا:
//   • مفيش مسار كامل بيطلع من الجهاز: اسم الملف بس، وبعد التنقية.
//   • الحجم اللي ما اتقاسش بيتقال عليه «مش مقاس»، ومش بيتحوّل لصفر.
//   • القايمة بتتحفظ بعد كل دفعة، فبتفضل موجودة بعد ما البرنامج يقفل.

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strconv"
	"strings"
)

// cleanSkipsPageSize: قد إيه ملف في الصفحة. القناة بتحمّل رسالة صغيرة،
// فالتقسيم جزء من التصميم مش زحمة.
const cleanSkipsPageSize = 10

func readCleanRowsFile() (cleanRowsFile, bool) {
	b, err := os.ReadFile(cleanRowsPath())
	if err != nil {
		return cleanRowsFile{}, false
	}
	var f cleanRowsFile
	if json.Unmarshal(b, &f) != nil {
		return cleanRowsFile{}, false
	}
	return f, true
}

// cleanSkipsPayload: الملفات اللي ما اتمسحتش (فشلت أو اتخطت)، الأكبر الأول.
// arg = رقم الصفحة.
func cleanSkipsPayload(arg string) (map[string]any, error) {
	f, ok := readCleanRowsFile()
	if !ok {
		return nil, errors.New("مفيش تنفيذ تنظيف متسجل على الجهاز، فمفيش قايمة ملفات")
	}
	page := 1
	if v, err := strconv.Atoi(strings.TrimSpace(arg)); err == nil && v > 0 {
		page = v
	}
	skips := make([]cleanRow, 0, len(f.Rows))
	var totalSize int64
	measured, unmeasured := 0, 0
	reasons := map[string]int{}
	for _, r := range f.Rows {
		if r.Status == rowDeleted {
			continue
		}
		skips = append(skips, r)
		if r.SizeOK {
			totalSize += r.Size
			measured++
		} else {
			unmeasured++
		}
		reasons[skipWhy(r)]++
	}
	sort.Slice(skips, func(i, j int) bool {
		if skips[i].Size != skips[j].Size {
			return skips[i].Size > skips[j].Size
		}
		return skips[i].Name < skips[j].Name
	})
	pages := (len(skips) + cleanSkipsPageSize - 1) / cleanSkipsPageSize
	if pages == 0 {
		pages = 1
	}
	if page > pages {
		page = pages
	}
	start := (page - 1) * cleanSkipsPageSize
	end := start + cleanSkipsPageSize
	if end > len(skips) {
		end = len(skips)
	}
	items := make([]map[string]any, 0, cleanSkipsPageSize)
	for _, r := range skips[start:end] {
		// السبب بيتنقّى هنا كمان، مش على الأمل إن كل منتج مستقبلي هينقّيه.
		it := map[string]any{
			"name":  scrubOut(firstN(r.Name, 90)),
			"why":   scrubOut(skipWhy(r)),
			"state": r.Status,
		}
		// 1.4.60 (رفض الجودة): الحجم اللي ما اتقاسش مايتحوّلش لصفر — مفيش
		// حقل mb أصلًا، وفي مكانه size_unknown صريح.
		if r.SizeOK {
			it["mb"] = int(r.Size / MB)
			it["bytes"] = r.Size
		} else {
			it["size_unknown"] = true
		}
		items = append(items, it)
	}
	left := len(skips) - end
	if left < 0 {
		left = 0
	}
	out := map[string]any{
		"ok":    true,
		"items": items,
		"n":     len(skips),
		"page":  page,
		"pages": pages,
		"left":  left,
		"why":   scrubOut(topReasons(reasons, 5)),
		"at":    f.At,
		"item":  scrubOut(firstN(f.ItemName, 60)),
	}
	// الإجمالي بيتكتب بس لو فيه أحجام مقاسة، وبيقول صريح فيه كام ملف مش مقاس.
	if measured > 0 {
		out["total_mb"] = int(totalSize / MB)
	}
	if unmeasured > 0 {
		out["unmeasured"] = unmeasured
	}
	return out, nil
}

// skipWhy: سبب واحد مفهوم لكل صف، ومفيش صف من غير سبب.
func skipWhy(r cleanRow) string {
	if s := strings.TrimSpace(r.Reason); s != "" {
		return firstN(s, 120)
	}
	if r.Status == rowSkipped {
		return "اتخطى من غير سبب مسجّل"
	}
	return "فشل من غير سبب مسجّل"
}
