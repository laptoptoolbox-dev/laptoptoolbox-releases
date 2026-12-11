package main

// 1.3.47: القفل بيتظبط قبل التنزيل. ضغطتين ورا بعض = محاولة واحدة، والتانية
// بترجع سبب عربي بدل ما تبدأ تنزيل تاني على نفس الملف.

import (
	"strings"
	"testing"
	"time"
)

func TestSelfUpdateLocksBeforeDownload(t *testing.T) {
	old := updating.Load()
	updating.Store(false)
	defer updating.Store(old)

	// أول محاولة: القفل بيتاخد فورًا حتى لو الشغل نفسه فشل بعدها.
	updating.Store(true) // كأن تنزيل شغال
	v, err := selfUpdate(time.Now())
	if err == nil || v != "" {
		t.Fatalf("محاولة تانية بدأت تنزيل وهي فيه واحدة شغالة: v=%q err=%v", v, err)
	}
	if !strings.Contains(err.Error(), "شغال بالفعل") {
		t.Fatalf("السبب مش واضح: %q", err.Error())
	}
	// القفل مرفوع برضه (المحاولة الشغالة ما اتلغتش).
	if !updating.Load() {
		t.Fatal("المحاولة التانية فكّت قفل المحاولة الشغالة")
	}
}

// لما المحاولة تفشل، القفل لازم يرجع يتفك — وإلا البرنامج يفضل مقفول للأبد.
func TestSelfUpdateReleasesLockOnFailure(t *testing.T) {
	oldDef := defaultUpdateManifest
	oldCfg := appCfg
	oldUpd := updating.Load()
	updating.Store(false)
	defer func() { defaultUpdateManifest = oldDef; appCfg = oldCfg; updating.Store(oldUpd) }()

	appCfg = config{}
	defaultUpdateManifest = "" // مفيش عنوان تحديث: فشل فوري قبل أي شبكة
	if _, err := selfUpdate(time.Now()); err == nil {
		t.Fatal("تحديث من غير عنوان نجح")
	}
	if updating.Load() {
		t.Fatal("القفل فضل مرفوع بعد فشل التحديث — مفيش تحديث تاني هينفع")
	}
}
