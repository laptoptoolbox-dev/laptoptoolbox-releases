package main

import (
	"testing"
	"time"
)

// أي مجمّع بيفشل لازم يرجع سبب مقروء، مش نص فاضي.
// الباج اللي المستخدم شافه: «مش قادر أقرا معلومات النظام» من غير أي سبب.
func TestEveryProbeReturnsReasonOnFailure(t *testing.T) {
	for key := range ps2 {
		_, ok, why := runPS2Why(key, "", 20*time.Second)
		if !ok && why == "" {
			t.Fatalf("probe %q failed with no reason", key)
		}
		if !ok && len(why) < 4 {
			t.Fatalf("probe %q reason too short: %q", key, why)
		}
	}
}
