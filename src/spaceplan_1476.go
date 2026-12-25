package main

// 1.4.76: خطة التفضية — بند واحد مرتّب بالأرقام المقاسة.
//
// سبكي طلب: «فضّي المساحة بالتطبيق». الشاشة دي بتجمع كل بند ممكن يفضّي مساحة
// على C، وتقيسه فعلًا، وتقول: الفاضي دلوقتي كام، وكل بند بيفضّي كام، والفاضي
// المتوقع بعده، والمجموع، وهل كفاية لتسطيب ويندوز (٢٥ جيجا) ولا لأ.
//
// قواعد ثابتة:
//   - اللي مش مقاس مكتوب «مش مقاس» ومش بيتحسب في المجموع — مفيش صفر كداب.
//   - البنود اللي مالهاش رجوع (سلة المحذوفات، Windows.old، MSOCache) بتتحط في
//     الآخر، ومكتوب عليها إنها نهائية.
//   - الخطة بتقرا بس. التنفيذ بيتم بضغطة المستخدم على البند نفسه، من مسار
//     التنظيف الموجود (/api/clean/run) اللي بيطلب موافقة صريحة.
//   - صفر كتابة على D وصفر نقل. لو C مش كفاية، الخطة بتقول الناقص وكام
//     وبترجع القرار للمستخدم — مفيش نقل تلقائي.

import (
	"net/http"
	"os"
	"runtime"
	"sort"
	"time"
)

// planTarget: هدف التسطيب. ٢٥ جيجا هو الحد الأعلى اللي البرنامج بيطلبه،
// و٢٠ هو الحد اللي لو نزلنا تحته يبقى التسطيب على خطر.
const (
	planTargetBytes = int64(25) << 30
	planMinBytes    = int64(20) << 30
)

// spacePlanItem: بند في الخطة.
type spacePlanItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`     // clean | system
	Excluded   bool   `json:"excluded"` // مايتقاسش قبل التنفيذ بطبيعته (زي Delivery Optimization)
	Bytes      int64  `json:"bytes"`
	Measured   bool   `json:"measured"`
	Partial    bool   `json:"partial"`
	Reversible bool   `json:"reversible"`
	Admin      bool   `json:"admin"`
	Note       string `json:"note,omitempty"`
	Why        string `json:"why,omitempty"` // سبب إن الرقم مش مقاس
	After      int64  `json:"after"`         // الفاضي المتوقع بعد البند
	AfterOK    bool   `json:"afterMeasured"`
}

// spacePlan: الخطة كاملة.
type spacePlan struct {
	At            string          `json:"at"`
	FreeC         int64           `json:"freeC"`
	FreeCOK       bool            `json:"freeCMeasured"`
	FreeD         int64           `json:"freeD"`
	FreeDOK       bool            `json:"freeDMeasured"`
	Items         []spacePlanItem `json:"items"`
	TotalFreed    int64           `json:"totalFreed"`
	TotalOK       bool            `json:"totalMeasured"`
	Projected     int64           `json:"projectedFree"`
	ProjectedOK   bool            `json:"projectedMeasured"`
	Enough        bool            `json:"enough"`
	EnoughKnown   bool            `json:"enoughKnown"`
	Short         int64           `json:"short"`
	ShortOK       bool            `json:"shortMeasured"`
	NeedsDecision bool            `json:"needsDecision"` // محتاج قرار المستخدم (نقل لـD أو غيره)
	Verdict       string          `json:"verdict"`
}

// نقاط الحقن للاختبار: القياس الحقيقي بيتنفّذ على ويندوز بس، والاختبار
// بيحط أرقام معروفة ويتحقق من الترتيب والمجاميع والحكم.
var (
	planFreeFn  = func(letter string) (int64, int64, bool) { return freeBytes(letter + `:\`) }
	planMeasure = measureCleanItem1476
)

// measureCleanItem1476: بيقيس بند تنظيف واحد. بيرجّع (الحجم، مقاس، جزئي، سبب).
func measureCleanItem1476(it cleanItem) (int64, bool, bool, string) {
	if runtime.GOOS != "windows" {
		return 0, false, false, "القياس ده على ويندوز بس"
	}
	switch it.Special {
	case "recycle":
		var total int64
		known := false
		var lastErr string
		for _, r := range recycleRootsC() {
			d := recycleDriveScan(r)
			total += d.Bytes
			if d.Err == "" {
				known = true
			} else if lastErr == "" {
				lastErr = d.Err
			}
		}
		if !known {
			return 0, false, false, "مقدرتش أقرا سلة المحذوفات: " + lastErr
		}
		return total, true, false, ""
	case "delivopt":
		// مفيش قراءة بدون أمر ويندوز الرسمي، والقياس الحقيقي بيحصل وقت التنفيذ.
		return 0, false, false, "بيتقاس وقت التنفيذ بأمر ويندوز الرسمي، مش قبلها"
	}
	return measureRoot1476(it.Root)
}

// measureRoot1476: قياس مجلد/مسار واحد. المسار اللي مش موجود = صفر مقاس
// (اتأكدنا إنه مش موجود، يبقى مفيش حاجة تتفضّى)، وأي خطأ تاني = مش مقاس بسببه.
func measureRoot1476(root string) (int64, bool, bool, string) {
	if root == "" {
		return 0, false, false, "مفيش مسار معروف للبند ده"
	}
	if _, err := os.Stat(root); err != nil {
		if os.IsNotExist(err) {
			return 0, true, false, ""
		}
		return 0, false, false, "مقدرتش أقرا المسار: " + errWhy(err)
	}
	n, partial, found := dirSize(root, 20*time.Second)
	if !found {
		return 0, false, false, "مقدرتش أقرا المجلد"
	}
	return n, true, partial, ""
}

// buildSpacePlan1476: بيقيس ويبني الخطة المرتّبة.
func buildSpacePlan1476() spacePlan {
	p := spacePlan{At: time.Now().Format(time.RFC3339)}
	// حرف قرص النظام من نفس المصدر اللي بيسمّي البند — الاسم والحكم والقياس
	// على نفس القرص دايمًا.
	letter := sysDriveLetter()
	if free, _, ok := planFreeFn(letter); ok && free > 0 {
		p.FreeC, p.FreeCOK = free, true
	}
	if other := "D"; other != letter {
		if free, _, ok := planFreeFn(other); ok && free > 0 {
			p.FreeD, p.FreeDOK = free, true
		}
	}

	items := make([]spacePlanItem, 0, len(cleanItems()))
	for _, it := range cleanItems() {
		b, measured, partial, why := planMeasure(it)
		items = append(items, spacePlanItem{
			ID: it.ID, Name: it.Name, Kind: "clean",
			Bytes: b, Measured: measured, Partial: partial,
			Reversible: !it.Strong, Admin: it.Admin,
			Excluded: it.Special == "delivopt",
			Note:     it.Note, Why: why,
		})
	}

	// الترتيب: اللي ليه رجوع الأول (وبالأكبر)، وبعده اللي مالهوش رجوع (بالأكبر)،
	// واللي مش مقاس آخر كل مجموعة.
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Reversible != b.Reversible {
			return a.Reversible
		}
		if a.Measured != b.Measured {
			return a.Measured
		}
		return a.Bytes > b.Bytes
	})

	run := p.FreeC
	allMeasured := true
	for i := range items {
		if items[i].Measured {
			p.TotalFreed += items[i].Bytes
			if p.FreeCOK {
				run += items[i].Bytes
				items[i].After, items[i].AfterOK = run, true
			}
		} else {
			if !items[i].Excluded {
				allMeasured = false
			}
			if p.FreeCOK {
				items[i].After, items[i].AfterOK = run, true
			}
		}
	}
	p.Items = items
	p.TotalOK = allMeasured && len(items) > 0

	if p.FreeCOK {
		p.Projected, p.ProjectedOK = p.FreeC+p.TotalFreed, true
		p.EnoughKnown = p.TotalOK
	}

	// الحكم: الرقم المبني على البنود المقاسة هو «على الأقل» — فلو وصل الهدف،
	// يبقى كفاية بلا جدال. لو أقل من الهدف وفيه بنود مش مقاسة، مفيش حكم.
	switch {
	case !p.FreeCOK:
		p.Verdict = "مش مقاس: مفيش قراءة للفاضي على " + letter + "، فمفيش حكم على المساحة."
	case p.Projected >= planTargetBytes:
		p.Enough = true
		p.Verdict = "كفاية: المتوقع بعد البنود " + fmtB(float64(p.Projected)) +
			" فاضي على " + letter + " على الأقل، وده يكفي تسطيب ٢٥ جيجا."
		if !p.TotalOK {
			p.Verdict += " (فيه بنود لسه مش مقاسة، فالرقم على الأقل.)"
		}
	case !p.TotalOK:
		p.Verdict = "مش مقاس بالكامل: المقاس المتوقع " + fmtB(float64(p.Projected)) +
			" فاضي على " + letter + "، وفيه بنود لسه مش مقاسة — الرقم على الأقل، ومش هحكم قبل ما تتقاس."
	case p.Projected >= planMinBytes:
		p.Short, p.ShortOK = planTargetBytes-p.Projected, true
		p.Verdict = "كفاية بالحد الأدنى: المتوقع " + fmtB(float64(p.Projected)) +
			" فاضي على " + letter + "، يكفي ٢٠ جيجا بس مش ٢٥. الناقص عن ٢٥: " + fmtB(float64(p.Short)) + "."
	default:
		p.Short, p.ShortOK = planTargetBytes-p.Projected, true
		p.Verdict = "مش كفاية: المتوقع " + fmtB(float64(p.Projected)) + " فاضي على " + letter +
			"، والناقص عن ٢٥ جيجا " + fmtB(float64(p.Short)) + "."
	}
	// قرار المستخدم مطلوب بس لما نكون قاسنا كل حاجة ولسه مش كفاية.
	p.NeedsDecision = p.TotalOK && p.FreeCOK && p.Projected < planTargetBytes
	return p
}

// registerSpacePlan: GET /api/space/plan — قراءة بس.
func registerSpacePlan(mux *http.ServeMux) {
	mux.HandleFunc("/api/space/plan", guard(func(w http.ResponseWriter, r *http.Request) {
		p := buildSpacePlan1476()
		logEv("space-plan", map[string]any{"free_c": p.FreeC, "total_freed": p.TotalFreed,
			"projected": p.Projected, "enough": p.Enough, "total_measured": p.TotalOK})
		js(w, p)
	}))
}
