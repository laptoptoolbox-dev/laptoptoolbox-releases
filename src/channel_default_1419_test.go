package main

// 1.4.19: القناة مفتوحة افتراضيًا (opt-out)، واللي يقفلها بنفسه بنحترمه،
// والإعدادات القديمة اللي فيها channelOn:false صريح تفضل مقفولة.

import (
	"encoding/json"
	"os"
	"testing"
)

func TestChannelDefaultsOnWhenConfigHasNoKey(t *testing.T) {
	dir := withDataDir(t)
	old := appCfg
	t.Cleanup(func() { appCfg = old })
	os.WriteFile(cfgPath(), []byte(`{"port":8099}`), 0o600)
	loadConfig()
	if !channelEnabled() {
		t.Fatal("إعدادات من غير مفتاح القناة لازم تفتحها — الافتراضي بقى مفتوح")
	}
	_ = dir
}

func TestChannelStaysOffWhenUserTurnedItOff(t *testing.T) {
	withDataDir(t)
	old := appCfg
	t.Cleanup(func() { appCfg = old })
	os.WriteFile(cfgPath(), []byte(`{"port":8099,"channelOn":false}`), 0o600)
	loadConfig()
	if channelEnabled() {
		t.Fatal("channelOn:false صريح من المستخدم لازم يتحترم")
	}
	if !appCfg.ChannelOff {
		t.Fatal("القرار لازم يتحوّل للمفتاح الجديد channelOff")
	}
}

func TestChannelOffSurvivesSaveAndReload(t *testing.T) {
	withDataDir(t)
	old := appCfg
	t.Cleanup(func() { appCfg = old })
	setChannelOn(false)
	b, err := os.ReadFile(cfgPath())
	if err != nil {
		t.Fatalf("مفيش إعدادات محفوظة: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("الإعدادات مش JSON: %v", err)
	}
	if m["channelOff"] != true {
		t.Fatalf("channelOff مش محفوظ: %v", m)
	}
	appCfg = config{}
	loadConfig()
	if channelEnabled() {
		t.Fatal("بعد إعادة التحميل القناة رجعت مفتوحة — القرار ضاع")
	}
	setChannelOn(true)
	appCfg = config{}
	loadConfig()
	if !channelEnabled() {
		t.Fatal("بعد الفتح وإعادة التحميل القناة قفلت")
	}
}
