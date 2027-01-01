package main

// 1.4.94: كارت «التحديث التجميعي» بقى حكمًا وخطوة واحدة، بدل عرض أرقام.
//
// لكل جهاز سطر واحد بالعربي:
//   - ناقصه تحديثات: «اللي ناقصك: KB… وبعده KB…»، وكل واحدة بلينك صفحتها
//     الرسمية على كتالوج مايكروسوفت وسطر يقول بتعمل إيه.
//   - محدّث: «جهازك محدّث، مفيش حاجة تعملها» — بلا أي اقتراح تحسين.
//   - قراءة ناقصة: يقول أي خانة مش مقروءة وإيه اللي محتاجه لقراءتها.
//
// وقاعدة ملزمة: لو مفيش فعل حقيقي يقدر البرنامج يعمله، زرار «أصلح تلقائيًا»
// مايظهرش. الكارت نفسه قراءة فقط: مفيش تنزيل ومفيش تثبيت ومفيش كتابة.

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// ssuMinForLCU: أقل نسخة SSU تقبلها حزمة KB5143583، من صفحة الحزمة نفسها.
	ssuMinForLCU = "19044.6088"
	// lcuTargetUBR: رقم UBR الذي يوصّله KB5143583 على 22H2.
	lcuTargetUBR = 7943
)

// lcuTarget: حزمة تجميعية وحجمها المقيس من كتالوج مايكروسوفت.
type lcuTarget struct {
	KB     string
	Bytes  int64
	Source string
	Title  string
	What   string
}

var (
	// المقاسات مقيسة من Content-Length على رابط الكتالوج الرسمي في 2026-12-30.
	lcuTargetPrereq = lcuTarget{
		KB: "5062554", Bytes: 758501019, Source: "catalog Content-Length 2026-12-30",
		Title: "تحديث تجميعي — ٨ يوليو ٢٠٢٥",
		What:  "جواه Servicing Stack رقم KB5063706 اللي بيرفع النسخة لـ19044.6088، وبعده البناء يبقى 19045.6093.",
	}
	lcuTargetLatest = lcuTarget{
		KB: "5143583", Bytes: 1033700528, Source: "catalog Content-Length 2026-12-30",
		Title: "تحديث تجميعي — ١٠ ديسمبر ٢٠٢٦",
		What:  "بيرفع البناء لـ19045.7943 وبيقفل ثغرة IIS اللي في CVE-2026-105519.",
	}
)

// lcuStep: خطوة واحدة في «اللي ناقصك».
type lcuStep struct {
	KB    string `json:"kb"`
	Title string `json:"title"`
	What  string `json:"what"`
	Bytes int64  `json:"bytes"`
	URL   string `json:"url"`
}

// lcuCatalogURL: صفحة الحزمة الرسمية على كتالوج مايكروسوفت.
func lcuCatalogURL(kb string) string {
	return "https://www.catalog.update.microsoft.com/Search.aspx?q=KB" + kb
}

// esuInfo: حالة ترخيص ESU كما قرأها WMI.
type esuInfo struct {
	Measured bool
	Licensed bool
	Status   int
	Program  string
	Err      string
}

// lcuCard: كل ما يعرضه الكارت.
type lcuCard struct {
	At            string   `json:"at"`
	State         string   `json:"state"` // updated | needs-updates | esu-off | incomplete
	Verdict       string   `json:"verdict"`
	Steps         []lcuStep `json:"steps,omitempty"`
	Build         int      `json:"build"`
	UBR           int      `json:"ubr"`
	BuildOK       bool     `json:"buildOk"`
	BuildLine     string   `json:"buildLine"`
	SSU           string   `json:"ssu"`
	SSUOK         bool     `json:"ssuOk"`
	SSUSufficient bool     `json:"ssuSufficient"`
	SSUKnown      bool     `json:"ssuKnown"`
	ESU           esuInfo  `json:"esu"`
	FreeC         int64    `json:"freeC"`
	FreeCOK       bool     `json:"freeCOk"`
	NeedBytes     int64    `json:"needBytes"`
	Enough        bool     `json:"enough"`
	EnoughKnown   bool     `json:"enoughKnown"`
	HasAction     bool     `json:"hasAction"`
	Lines         []string `json:"lines"`
}

// lcuCardSeams: كل قراءة قابلة للاستبدال، فتُختبر الحالات بلا ويندوز.
type lcuCardSeams struct {
	ReadBuild func() (int, int, bool)
	ReadSSU   func() (string, bool)
	ReadESU   func() esuInfo
	FreeC     func() (int64, bool)
	Now       func() time.Time
}

// lcuCardFor: بناء الكارت والحكم من القراءات.
func lcuCardFor(s lcuCardSeams) lcuCard {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	c := lcuCard{At: now().UTC().Format(time.RFC3339)}
	if b, ubr, ok := s.ReadBuild(); ok {
		c.Build, c.UBR, c.BuildOK = b, ubr, true
		c.BuildLine = itoa(b) + "." + itoa(ubr)
	}
	if v, ok := s.ReadSSU(); ok && strings.TrimSpace(v) != "" {
		c.SSU, c.SSUOK = v, true
	}
	if s.ReadESU != nil {
		c.ESU = s.ReadESU()
	}
	if s.FreeC != nil {
		if n, ok := s.FreeC(); ok {
			c.FreeC, c.FreeCOK = n, true
		}
	}

	reqBuild, reqRev, reqOK := parseSSUReq(ssuMinForLCU)
	if c.SSUOK && reqOK {
		if b, r, ok := parseSSU(c.SSU); ok {
			c.SSUKnown = true
			c.SSUSufficient = r >= reqRev
			if !sameServicingFamily(b, reqBuild) && b != reqBuild {
				c.SSUSufficient = b > reqBuild
			}
		}
	}

	switch {
	case !c.BuildOK || !c.SSUKnown:
		c.State = "incomplete"
		c.Verdict = lcuIncompleteVerdict(c)
	case c.SSUSufficient && c.BuildOK && c.UBR >= lcuTargetUBR:
		c.State = "updated"
		c.Verdict = "جهازك محدّث، مفيش حاجة تعملها."
	case !c.ESU.Measured || !c.ESU.Licensed:
		// النسخة ناقصة والتحديث مش هيوصل من Windows Update.
		c.State = "esu-off"
		c.Steps = lcuStepsFor(c)
		c.Verdict = "اللي ناقصك: " + lcuStepsPhrase(c.Steps) + " — بس مفيش ترخيص ESU مفعّل على الجهاز، فتحديثات ويندوز ١٠ مش هتوصلك من Windows Update."
	default:
		c.State = "needs-updates"
		c.Steps = lcuStepsFor(c)
		c.Verdict = "اللي ناقصك: " + lcuStepsPhrase(c.Steps)
	}

	// الفعل الحقيقي الوحيد المتاح حاليًا هو تثبيت SSU مستقل، وده مش موجود
	// للبيلد ده. فالكارت مايعرضش أي زرار تنفيذ.
	c.HasAction = false
	// الذروة تُحسب لكل خطوة على حدة (التنزيل والتثبيت متتاليان، مش مع بعض)،
	// فالمطلوب هو أكبر خطوة — لا مجموع الخطوتين.
	c.NeedBytes = 0
	for _, st := range c.Steps {
		if p := lcuPeakNeed(st.Bytes); p > c.NeedBytes {
			c.NeedBytes = p
		}
	}
	if c.NeedBytes > 0 && c.FreeCOK {
		c.Enough, c.EnoughKnown = c.FreeC >= c.NeedBytes, true
	}
	c.Lines = lcuCardLines(c)
	return c
}

// lcuIncompleteVerdict: يقول أي خانة مش مقروءة وإيه اللي محتاجه، بلا خطوات تقنية.
func lcuIncompleteVerdict(c lcuCard) string {
	missing := []string{}
	if !c.BuildOK {
		missing = append(missing, "بناء ويندوز")
	}
	if !c.SSUKnown {
		missing = append(missing, "نسخة Servicing Stack")
	}
	what := "محتاج البرنامج يشتغل مرة واحدة على الجهاز وهو مفتوح، وبعدها القراءة تبقى كاملة."
	if !c.ESU.Measured {
		what = "محتاج البرنامج يشتغل مرة واحدة على الجهاز وهو مفتوح، وبعدها القراءة تبقى كاملة."
	}
	return "مش قادر أقرا: " + strings.Join(missing, " و") + " — " + what
}

// lcuStepsFor: الخطوات الناقصة بترتيبها.
func lcuStepsFor(c lcuCard) []lcuStep {
	out := []lcuStep{}
	add := func(t lcuTarget) {
		out = append(out, lcuStep{KB: t.KB, Title: t.Title, What: t.What, Bytes: t.Bytes, URL: lcuCatalogURL(t.KB)})
	}
	if !c.SSUSufficient {
		add(lcuTargetPrereq)
	}
	if c.BuildOK && c.UBR < lcuTargetUBR {
		add(lcuTargetLatest)
	}
	return out
}

// lcuStepsPhrase: «KB5062554 وبعده KB5143583».
func lcuStepsPhrase(steps []lcuStep) string {
	if len(steps) == 0 {
		return "مفيش"
	}
	parts := make([]string, 0, len(steps))
	for _, s := range steps {
		parts = append(parts, "KB"+s.KB)
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], " و") + " وبعده " + parts[len(parts)-1]
}

// lcuCardLines: الحكم أولًا، وبعده التفاصيل المقيسة، وأي قراءة فاشلة تُقال
// «غير مقروء» ولا تُستبدل بصفر.
func lcuCardLines(c lcuCard) []string {
	lines := []string{c.Verdict}
	for _, s := range c.Steps {
		line := "KB" + s.KB + " — " + s.Title + ": " + s.What + " الحجم " + fmtBytes(s.Bytes) + ". " + s.URL
		lines = append(lines, line)
	}
	dev := "نسختك: "
	if c.BuildOK {
		dev += "بناء " + c.BuildLine
	} else {
		dev += "البناء غير مقروء"
	}
	if c.SSUOK {
		dev += "، Servicing Stack " + c.SSU + "."
	} else {
		dev += "، Servicing Stack غير مقروء."
	}
	lines = append(lines, dev)
	if c.NeedBytes > 0 {
		sp := "المساحة على C "
		if c.FreeCOK {
			sp += fmtBytes(c.FreeC) + "، والمطلوب تقديرًا لأكبر خطوة " + fmtBytes(c.NeedBytes) + " — "
			if c.Enough {
				sp += "تكفي."
			} else {
				sp += "مش كافية."
			}
		} else {
			sp += "غير مقروءة، فمش هأقول إنها تكفي ولا لأ."
		}
		lines = append(lines, sp)
	}
	switch {
	case !c.ESU.Measured:
		s := "ترخيص ESU: غير مقروء"
		if c.ESU.Err != "" {
			s += " (" + c.ESU.Err + ")"
		}
		lines = append(lines, s+".")
	case c.ESU.Licensed:
		lines = append(lines, "ترخيص ESU: مفعّل على الجهاز ("+c.ESU.Program+").")
	default:
		lines = append(lines, "ترخيص ESU: مش مفعّل.")
	}
	return lines
}

// fmtBytes: حجم مقروء، بلا كسور كاذبة.
func fmtBytes(n int64) string {
	const mb = 1 << 20
	if n >= 1<<30 {
		return strconv.FormatFloat(float64(n)/float64(1<<30), 'f', 1, 64) + " جيجابايت"
	}
	return strconv.FormatFloat(float64(n)/float64(mb), 'f', 0, 64) + " ميجابايت"
}

// lcuCardDefaults: القراءات الحقيقية حسب المنصّة.
var lcuCardDefaults func() lcuCardSeams

// registerLCUCard: GET /api/lcu/card — قراءة فقط، بلا أي أثر على الجهاز.
func registerLCUCard(mux *http.ServeMux) {
	mux.HandleFunc("/api/lcu/card", guard(func(w http.ResponseWriter, r *http.Request) {
		if lcuCardDefaults == nil {
			js(w, map[string]any{"ok": true, "measured": false, "hasAction": false,
				"lines": []string{"القراءة مش متاحة على هذه المنصّة."}})
			return
		}
		c := lcuCardFor(lcuCardDefaults())
		js(w, map[string]any{"ok": true, "card": c, "lines": c.Lines,
			"verdict": c.Verdict, "steps": c.Steps, "hasAction": c.HasAction})
	}))
}
