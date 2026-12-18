package main

// 1.4.22: الفحص الذاتي مايقولش نجاح لحاجة ماقاسهاش، والقناة تكون جاهزة قبل الفحص.

import (
	"strings"
	"testing"
	"time"
)

func TestSelfTestHasNoUnmeasuredPass(t *testing.T) {
	withDataDir(t)
	res := runSelfTest(time.Now())
	for _, it := range res.Items {
		if it.ID == "install-gate" {
			t.Fatal("بند «بوابة التسطيب» بيرجّع نجاح من غير قياس — لازم يتشال")
		}
	}
	if res.Total != len(res.Items) {
		t.Fatalf("العدّ %d مش مطابق لعدد البنود %d", res.Total, len(res.Items))
	}
}

func TestChannelReadyBeforeSelfTest(t *testing.T) {
	withDataDir(t)
	old := appCfg
	t.Cleanup(func() { appCfg = old })
	setChannelOn(true)
	ensureChannelReady()
	if chanTopic() == "" {
		t.Fatal("بعد التجهيز لازم يكون فيه رمز موضوع للقناة")
	}
	res := runSelfTest(time.Now())
	for _, it := range res.Items {
		if it.ID == "channel-topic" && !it.OK {
			t.Fatalf("فحص رمز القناة فشل بعد التجهيز: %s", it.Why)
		}
	}
	if !strings.HasPrefix(res.Log, "selftest: ") {
		t.Fatalf("سطر السجل مش بالشكل: %q", res.Log)
	}
}

func TestSelftestChannelCommandReturnsText(t *testing.T) {
	withDataDir(t)
	res := runSelfTest(time.Now())
	setLastSelftest(res)
	line, _ := getLastSelftest()
	if line == "" {
		t.Fatal("آخر نتيجة فحص مش محفوظة للقناة")
	}
	if !strings.Contains(line, "selftest:") {
		t.Fatalf("السطر المحفوظ مش بالصيغة المتفق عليها: %q", line)
	}
}
