package main

// 1.3.48: تاب «التحكم من الهاتف» بيعرض اسم عربي لكل أمر، والمعرّف التقني بيفضل
// ظاهر جنبه بخط صغير، لأنه هو اللي بيتكتب في واتساب.

import (
	"strings"
	"testing"
	"unicode"
)

// كل أمر مسموح لازم يكون له اسم عربي، ومفيش حروف إنجليزية في الاسم.
func TestEveryChannelCommandHasArabicTitle(t *testing.T) {
	for id := range allowedCmds {
		title := cmdTitle(id)
		if title == "" || title == "أمر" {
			t.Errorf("الأمر %q من غير اسم عربي", id)
			continue
		}
		arabic := false
		for _, r := range title {
			if r >= 0x0600 && r <= 0x06FF {
				arabic = true
			}
			if unicode.IsLetter(r) && r < 0x0600 {
				t.Errorf("اسم الأمر %q فيه حروف إنجليزية: %q", id, title)
				break
			}
		}
		if !arabic {
			t.Errorf("اسم الأمر %q مش عربي: %q", id, title)
		}
	}
}

// القائمة اللي بتروح للواجهة فيها الاسم والمعرّف ونوع الأمر، مرتبة، ومن غير تكرار.
func TestCmdItemsCarryTitleIDAndReadOnly(t *testing.T) {
	items := cmdItems()
	if len(items) != len(allowedCmds) {
		t.Fatalf("عدد الأوامر في القائمة %d، والمتوقع %d", len(items), len(allowedCmds))
	}
	seen := map[string]bool{}
	prev := ""
	for _, it := range items {
		id, _ := it["id"].(string)
		title, _ := it["title"].(string)
		if id == "" {
			t.Fatal("عنصر من غير معرّف")
		}
		if seen[id] {
			t.Errorf("معرّف مكرر: %q", id)
		}
		seen[id] = true
		if title == "" || title == "أمر" {
			t.Errorf("الأمر %q في القائمة من غير اسم عربي", id)
		}
		if _, ok := it["ro"].(bool); !ok {
			t.Errorf("الأمر %q من غير بيان قراءة/تنفيذ", id)
		}
		if id < prev {
			t.Errorf("القائمة مش مرتبة: %q بعد %q", id, prev)
		}
		prev = id
	}
}

// أمر مجهول مابيرجعش المعرّف الإنجليزي زي ما هو.
func TestCmdTitleFallbackIsArabic(t *testing.T) {
	if got := cmdTitle("no-such-cmd"); got != "أمر" {
		t.Fatalf("الاسم الاحتياطي %q، والمتوقع «أمر»", got)
	}
}

// الواجهة نفسها: الاسم العربي الأول، والمعرّف التقني ظاهر معاه، وقائمة الانتظار كذلك.
func TestPhoneControlTabShowsArabicNameFirst(t *testing.T) {
	js := readUI(t, "app.js")
	for _, need := range []string{
		"renderCmds(cm, c)",
		"function renderCmds(",
		"el('code', '', it.id)",
		"cmdName(it.cmd)",
	} {
		if !strings.Contains(js, need) {
			t.Errorf("الواجهة ناقصة: %q", need)
		}
	}
	if strings.Contains(js, "cm.textContent = (c.cmds || []).join(' · ')") {
		t.Error("الواجهة لسه بتحط معرّفات إنجليزية خام مكان الأسماء")
	}
}
