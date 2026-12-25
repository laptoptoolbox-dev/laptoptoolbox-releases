package main

// 1.4.23: نتيجة الفحص التلقائي لازم تفضل متاحة للقناة، وسطر حالة القناة يقول الحقيقة.

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestBootSelfTestPersistsForChannel(t *testing.T) {
	withDataDir(t)
	old := appCfg
	t.Cleanup(func() { appCfg = old })
	appCfg.LastSelftestVer = "" // كأنها نسخة جديدة
	selftestOnBoot()
	line, at := getLastSelftest()
	if line == "" || at == "" {
		t.Fatal("الفحص التلقائي مالوش نتيجة متاحة للقناة")
	}
	// ومحفوظة على القرص
	if _, err := os.ReadFile(selftestStatePath()); err != nil {
		t.Fatalf("النتيجة مش محفوظة على القرص: %v", err)
	}
	// وبعد «إعادة تشغيل» (تصفير الذاكرة) بترجع
	lastSelftestMu.Lock()
	lastSelftestLine, lastSelftestAt = "", ""
	lastSelftestMu.Unlock()
	loadSelftestState()
	line2, _ := getLastSelftest()
	if line2 != line {
		t.Fatalf("النتيجة ضاعت بعد إعادة التشغيل: %q ≠ %q", line2, line)
	}
}

func TestChannelStateLineSaysClosedWhenOff(t *testing.T) {
	withDataDir(t)
	old := appCfg
	t.Cleanup(func() { appCfg = old })
	setChannelOn(false)
	got := channelStateLine(time.Now())
	if got != "القناة: مقفولة بطلبك" {
		t.Fatalf("سطر الحالة غلط والقناة مقفولة: %q", got)
	}
	setChannelOn(true)
	got = channelStateLine(time.Now())
	if got == "" {
		t.Fatal("سطر الحالة فاضي والقناة مفتوحة")
	}
}

// 1.4.23: خطأ قديم ممنوع يظهر بعد ما الاتصال رجع.
func TestChannelStateLineHidesOldErrorAfterSuccess(t *testing.T) {
	withDataDir(t)
	old := appCfg
	t.Cleanup(func() { appCfg = old })
	// 1.4.90: القناة المضبوطة بقت شرط للسطر العادي — من غير رمز موضوع
	// الحالة بتقول إنه ناقص (وهو الصح).
	_ = saveChanID(chanIdentity{Suffix: "testsuffix01", Pub: chanPubTest})
	setChannelOn(true)
	now := time.Now()
	chanMu.Lock()
	chanLastAt = now.Add(-5 * time.Second)
	chanLastErr = "فشل قديم قبل ما الاتصال يرجع"
	chanMu.Unlock()
	got := channelStateLine(now)
	if strings.Contains(got, "فشلت") || strings.Contains(got, "فشل قديم") {
		t.Fatalf("السطر لسه بيذكر فشل قديم بعد نبضة ناجحة: %q", got)
	}
	if !strings.Contains(got, "آخر نبضة ناجحة") {
		t.Fatalf("السطر مش بيقول إن النبضة ناجحة: %q", got)
	}
}
