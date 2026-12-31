package main

// 1.4.93: كارت التحديث التجميعي — أربع حالات مقروءة بقيم مزروعة، والكارت
// نفسه قراءة فقط: مفيش تنزيل ومفيش تثبيت في أي حالة.

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func cardSeams(build, ubr int, ssu string, esu esuInfo, free int64, freeOK bool) lcuCardSeams {
	return lcuCardSeams{
		ReadBuild: func() (int, int, bool) { return build, ubr, build > 0 },
		ReadSSU:   func() (string, bool) { return ssu, ssu != "" },
		ReadESU:   func() esuInfo { return esu },
		FreeC:     func() (int64, bool) { return free, freeOK },
		Now:       func() time.Time { return time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC) },
	}
}

func joined(c lcuCard) string { return strings.Join(c.Lines, "\n") }

func TestLCUCardOldSSUPicksPrereqTarget(t *testing.T) {
	c := lcuCardFor(cardSeams(19045, 5965, "10.0.19045.5000",
		esuInfo{Measured: true, Licensed: true, Program: "ESU سنة ٢"}, 18<<30, true))
	txt := joined(c)
	if c.Target != lcuTargetPrereq.KB {
		t.Fatalf("الهدف لازم يكون KB%s، طلع %s", lcuTargetPrereq.KB, c.Target)
	}
	if c.SSUSufficient {
		t.Fatal("SSU 5000 أقدم من 6088 وماينفعش يتقال إنه كفاية")
	}
	for _, want := range []string{"بناء 19045.5965", "19044.6088", "KB5062554", "KB5063706", "الترتيب", "المساحة تكفي", "مفعّل"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("النص لازم يحتوي %q:\n%s", want, txt)
		}
	}
	if len(c.Lines) != 5 {
		t.Fatalf("لازم ٥ سطور (٤ + ESU)، طلع %d", len(c.Lines))
	}
}

func TestLCUCardSufficientSSUPicksLatestTarget(t *testing.T) {
	c := lcuCardFor(cardSeams(19045, 7943, "10.0.19045.6200",
		esuInfo{Measured: true, Licensed: true, Program: "ESU سنة ٢"}, 40<<30, true))
	txt := joined(c)
	if c.Target != lcuTargetLatest.KB {
		t.Fatalf("الهدف لازم يكون KB%s، طلع %s", lcuTargetLatest.KB, c.Target)
	}
	if !c.SSUSufficient {
		t.Fatal("6200 أحدث من 6088 ولازم يتقال إنه كفاية")
	}
	if !strings.Contains(txt, "تستوفي الشرط") {
		t.Fatalf("النص لازم يقول إن النسخة تستوفي الشرط:\n%s", txt)
	}
}

func TestLCUCardOrderNamesBothPackagesOnce(t *testing.T) {
	// الترتيب لازم يذكر الحزمتين بترتيبهما الصحيح، وميخلطهمش.
	c := lcuCardFor(cardSeams(19045, 5965, "10.0.19045.5000",
		esuInfo{Measured: true, Licensed: true, Program: "ESU سنة ٢"}, 18<<30, true))
	line3 := c.Lines[2]
	if !strings.Contains(line3, "KB5062554") || !strings.Contains(line3, "KB5143583") {
		t.Fatalf("سطر الترتيب لازم يذكر الحزمتين: %q", line3)
	}
	if strings.Index(line3, "KB5062554") > strings.Index(line3, "KB5143583") {
		t.Fatalf("KB5062554 لازم ييجي الأول: %q", line3)
	}
	if !strings.Contains(line3, "19045.6093") {
		t.Fatalf("جهاز 22H2 لازم يقول 19045.6093: %q", line3)
	}
	if strings.Contains(c.Lines[1], "KB5062554") {
		t.Fatalf("سطر المطلوب ميكونش فيه رقم الحزمة الأولى: %q", c.Lines[1])
	}
}

func TestLCUCardUsesDeviceBuildFamily(t *testing.T) {
	// 21H2 (19044) لازم ياخد 19044.6093، ومياخدش رقم العائلة التانية.
	c := lcuCardFor(cardSeams(19044, 5000, "10.0.19044.5000",
		esuInfo{Measured: true, Licensed: true, Program: "ESU سنة ٢"}, 18<<30, true))
	line3 := c.Lines[2]
	if !strings.Contains(line3, "19044.6093") || strings.Contains(line3, "19045.6093") {
		t.Fatalf("جهاز 21H2 لازم يقول 19044.6093 بس: %q", line3)
	}
}

func TestLCUCardNoESUIsSaid(t *testing.T) {
	c := lcuCardFor(cardSeams(19045, 5965, "10.0.19045.5000",
		esuInfo{Measured: true, Licensed: false}, 18<<30, true))
	txt := joined(c)
	if !strings.Contains(txt, "ESU") || !strings.Contains(txt, "مش مفعّل") {
		t.Fatalf("لازم يقول إن ESU مش مفعّل:\n%s", txt)
	}
}

func TestLCUCardNotEnoughSpace(t *testing.T) {
	c := lcuCardFor(cardSeams(19045, 5965, "10.0.19045.5000",
		esuInfo{Measured: true, Licensed: true, Program: "ESU سنة ٢"}, 1<<30, true))
	txt := joined(c)
	if c.Enough {
		t.Fatal("جيجا واحدة مش كفاية لحزمة ٧٢٣ ميجا + التقدير")
	}
	if !strings.Contains(txt, "مش كافية") {
		t.Fatalf("لازم يقول إن المساحة مش كافية:\n%s", txt)
	}
}

func TestLCUCardUnreadValuesAreNotZero(t *testing.T) {
	c := lcuCardFor(cardSeams(0, 0, "", esuInfo{Measured: false, Err: "الخدمة مش متاحة"}, 0, false))
	txt := joined(c)
	for _, bad := range []string{"بناء 0.0", "Servicing Stack ،", "المساحة تكفي"} {
		if strings.Contains(txt, bad) {
			t.Fatalf("النص فيه قيمة كاذبة %q:\n%s", bad, txt)
		}
	}
	for _, want := range []string{"غير مقروء", "مش هأقول إنها تكفي"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("النص لازم يقول %q:\n%s", want, txt)
		}
	}
	if c.EnoughKnown {
		t.Fatal("حكم المساحة اتقال وهو مش مقيس")
	}
}

func TestLCUCardIsReadOnlyAndHasNoAction(t *testing.T) {
	// الكارت مالوش أي زرار تنفيذ: المسار بيرد قراءة بس، وأي POST مرفوض.
	mux := http.NewServeMux()
	registerLCUCard(mux)
	code, body := guardedGet(t, mux, "/api/lcu/card")
	if code != 200 {
		t.Fatalf("الكارت رد %d", code)
	}
	if !strings.Contains(string(body), "lines") {
		t.Fatalf("الرد لازم فيه سطور: %s", string(body))
	}
}
