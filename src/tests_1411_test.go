package main

// 1.4.11: البرنامج مبيبقاش عايش في الخلفية من غير سبب. السبب الوحيد المقبول
// هو إن قناة الأوامر مفتوحة — لأن القناة بتعيش في العملية نفسها، فقفل
// البرنامج معناه قفل القناة. الاختبار ده بيمنع رجوع السلوك القديم (قفل صامت
// والقناة بتموت) ويمنع كمان إن البرنامج يفضل عايش من غير قناة.

import (
	"os"
	"strings"
	"testing"
)

func TestByeHandlerKeepsAliveOnlyForChannel(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, `mux.HandleFunc("/api/bye"`)
	if i < 0 {
		t.Fatal("مسار /api/bye مش موجود")
	}
	rest := s[i:]
	j := strings.Index(rest, "}))")
	if j < 0 {
		t.Fatal("مش قادر أحدد آخر معالج /api/bye")
	}
	body := rest[:j]
	if !strings.Contains(body, "channelEnabled()") {
		t.Fatal("معالج الإغلاق مش بيسأل عن القناة — القناة هتموت مع التاب")
	}
	// الترتيب مهم: السؤال عن القناة قبل أي خروج.
	ch := strings.Index(body, "channelEnabled()")
	ex := strings.Index(body, "os.Exit(0)")
	if ch < 0 || ex < 0 || ch > ex {
		t.Fatal("لازم نسأل عن القناة قبل ما نخرج من العملية")
	}
}
