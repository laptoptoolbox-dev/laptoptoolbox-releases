package main

// 1.4.93: كارت «التحديث التجميعي» — قراءة فقط.
//
// الغرض: أن يرى المستخدم مشكلته بالأرقام بدل أن تُسأل. الكارت يقرأ ولا يفعل:
//   - البناء ورقم UBR من الريجستري.
//   - نسخة Servicing Stack المثبتة (نفس قراءة 1.4.92).
//   - حالة ESU من WMI بمعرّفات التفعيل الرسمية، بلا صلاحية مدير.
//   - الهدف: KB5062554 إن كانت نسخة الـSSU أقل من 19044.6088، وإلا KB5143583.
//   - حجم الهدف، والمساحة الفاضية على C، وهل تكفي.
//
// لا تنزيل، ولا تثبيت، ولا زرار تنفيذ في هذه النسخة. كل رقم يُقال مقيسًا أو
// يُقال عنه «غير مقروء»؛ ولا يُستنتج سبب أي كود فشل من هذه القراءات.

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ssuMinForLCU: أقل نسخة SSU تقبلها حزمة KB5143583، من صفحة الحزمة نفسها.
const ssuMinForLCU = "19044.6088"

// lcuTarget: حزمة تجميعية مستهدفة وحجمها المقيس من كتالوج مايكروسوفت.
type lcuTarget struct {
	KB     string
	Bytes  int64
	Source string
}

var (
	// المقاسات مقيسة من Content-Length على رابط الكتالوج الرسمي في 2026-12-30.
	lcuTargetPrereq = lcuTarget{KB: "5062554", Bytes: 758501019, Source: "catalog Content-Length 2026-12-30"}
	lcuTargetLatest = lcuTarget{KB: "5143583", Bytes: 1033700528, Source: "catalog Content-Length 2026-12-30"}
)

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
	At           string `json:"at"`
	Build        int    `json:"build"`
	UBR          int    `json:"ubr"`
	BuildOK      bool   `json:"buildOk"`
	BuildLine    string `json:"buildLine"`
	SSU          string `json:"ssu"`
	SSUOK        bool   `json:"ssuOk"`
	SSUSufficient bool  `json:"ssuSufficient"`
	SSUKnown     bool   `json:"ssuKnown"`
	ESU          esuInfo `json:"esu"`
	Target       string `json:"target"`
	TargetBytes  int64  `json:"targetBytes"`
	TargetSource string `json:"targetSource"`
	FreeC        int64  `json:"freeC"`
	FreeCOK      bool   `json:"freeCOk"`
	NeedBytes    int64  `json:"needBytes"`
	Enough       bool   `json:"enough"`
	EnoughKnown  bool   `json:"enoughKnown"`
	Lines        []string `json:"lines"`
	Verdict      string `json:"verdict"`
}

// lcuCardSeams: كل قراءة قابلة للاستبدال، فتُختبر الحالات بلا ويندوز.
type lcuCardSeams struct {
	ReadBuild func() (int, int, bool)
	ReadSSU   func() (string, bool)
	ReadESU   func() esuInfo
	FreeC     func() (int64, bool)
	Now       func() time.Time
}

// lcuCardFor: بناء الكارت من القراءات.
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

	// الهدف: يُختار من نسخة الـSSU المقيسة، لا من التخمين.
	target := lcuTargetLatest
	reqBuild, reqRev, reqOK := parseSSUReq(ssuMinForLCU)
	if c.SSUOK && reqOK {
		if b, r, ok := parseSSU(c.SSU); ok {
			c.SSUKnown = true
			c.SSUSufficient = r >= reqRev
			if !sameServicingFamily(b, reqBuild) && b != reqBuild {
				c.SSUSufficient = b > reqBuild
			}
			if !c.SSUSufficient {
				target = lcuTargetPrereq
			}
		}
	}
	c.Target, c.TargetBytes, c.TargetSource = target.KB, target.Bytes, target.Source
	c.NeedBytes = lcuPeakNeed(c.TargetBytes)
	if c.FreeCOK {
		c.Enough, c.EnoughKnown = c.FreeC >= c.NeedBytes, true
	}

	c.Lines = lcuCardLines(c)
	c.Verdict = c.Lines[len(c.Lines)-1]
	return c
}

// lcuCardLines: النص العربي — أربعة أسطر، والخامس فقط لو ESU مش مقروء أو مش مفعّل.
// كل قيمة مقيسة تُكتب، وأي قراءة فاشلة تُقال «غير مقروء» ولا تُستبدل بصفر.
func lcuCardLines(c lcuCard) []string {
	edition := "ويندوز"
	if c.BuildOK {
		switch {
		case c.Build >= 22000:
			edition = "ويندوز ١١"
		case c.Build >= 10240:
			edition = "ويندوز ١٠"
		}
	}
	line1 := "نسختك: " + edition
	if c.BuildOK {
		line1 += "، بناء " + c.BuildLine
	} else {
		line1 += "، والبناء غير مقروء"
	}
	if c.SSUOK {
		line1 += "، وServicing Stack " + c.SSU + "."
	} else {
		line1 += "، ونسخة Servicing Stack غير مقروءة."
	}

	line2 := "المطلوب لتثبيت حزمة KB" + lcuDefaultKB + ": Servicing Stack " + ssuMinForLCU + " أو أحدث."

	line3 := ""
	switch {
	case !c.SSUKnown:
		line3 = "الفرق: مش قادر أقول — نسخة Servicing Stack مش مقروءة على النظام ده."
	case c.SSUSufficient:
		line3 = "الفرق: نسختك تستوفي الشرط، فمفيش حاجة ناقصة من ناحية Servicing Stack."
	default:
		// رقم البناء يُكتب لعائلة الجهاز نفسه: 22H2 = 19045، و21H2 = 19044.
		// كتابة رقم العائلة الأخرى على جهاز المستخدم خطأ ظاهر.
		fam := 19045
		if c.BuildOK && c.Build >= 19041 && c.Build <= 19045 {
			fam = c.Build
		}
		line3 = "الترتيب: الأول التحديث التجميعي KB5062554 (٨ يوليو ٢٠٢٥) لأنه جواه SSU رقم KB5063706 نسخة 19044.6088، وبيرفع البناء لـ" +
			itoa(fam) + ".6093، وبعده KB5143583 — ومفيش حزمة SSU مستقلة تنزلها، فمن غير الأول التاني هيتقابل بكود 50."
	}

	line4 := "الهدف: حزمة KB" + c.Target + " بحجم " + fmtBytes(c.TargetBytes) + "، والمساحة الفاضية على C "
	if c.FreeCOK {
		line4 += fmtBytes(c.FreeC) + "، والمطلوب تقديرًا " + fmtBytes(c.NeedBytes) + " — "
		if c.Enough {
			line4 += "المساحة تكفي."
		} else {
			line4 += "المساحة مش كافية."
		}
	} else {
		line4 += "غير مقروءة، فمش هأقول إنها تكفي ولا لأ."
	}

	lines := []string{line1, line2, line3, line4}
	switch {
	case !c.ESU.Measured:
		lines = append(lines, "ترخيص ESU: غير مقروء"+
			func() string {
				if c.ESU.Err != "" {
					return " (" + c.ESU.Err + ")"
				}
				return ""
			}()+".")
	case c.ESU.Licensed:
		lines = append(lines, "ترخيص ESU: مفعّل على الجهاز ("+c.ESU.Program+").")
	default:
		lines = append(lines, "ترخيص ESU: مش مفعّل، فWindows Update مش هيعرض تحديثات لويندوز ١٠ من غير ترخيص.")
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
			js(w, map[string]any{"ok": true, "measured": false,
				"lines": []string{"القراءة مش متاحة على هذه المنصّة."}})
			return
		}
		c := lcuCardFor(lcuCardDefaults())
		js(w, map[string]any{"ok": true, "card": c, "lines": c.Lines})
	}))
}
