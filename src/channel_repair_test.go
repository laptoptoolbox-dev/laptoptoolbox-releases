package main

// اختبارات أوامر الإصلاح على القناة (1.4.7).

import (
	"strings"
	"testing"
	"time"
)

// قايمة الإصلاح قراءة بس، وبترجّع معرّفات وأسماء وحالات.
func TestRepairListIsReadOnlyAndListsItems(t *testing.T) {
	if _, ok := allowedCmds["repair-list"]; !ok {
		t.Fatal("أمر repair-list مش في قائمة الأوامر")
	}
	if !readOnly["repair-list"] {
		t.Fatal("repair-list مش مصنّف قراءة")
	}
	if cmdNeedsApproval("repair-list") {
		t.Fatal("repair-list بيطلب موافقة وهو قراءة")
	}
	out := repairListPayload()
	items, _ := out["items"].([]map[string]any)
	if len(items) == 0 {
		t.Fatal("قايمة الإصلاح رجعت فاضية")
	}
	for _, it := range items {
		if str(it, "id") == "" || str(it, "title") == "" {
			t.Fatalf("بند من غير معرّف أو اسم: %v", it)
		}
	}
}

// تنفيذ بند إصلاح بيقف على موافقة المستخدم على الشاشة.
func TestRepairApplyNeedsOnScreenApproval(t *testing.T) {
	if _, ok := allowedCmds["repair-apply"]; !ok {
		t.Fatal("أمر repair-apply مش في قائمة الأوامر")
	}
	if !approvalCmds["repair-apply"] || !cmdNeedsApproval("repair-apply") {
		t.Fatal("repair-apply بيتنفّذ من غير موافقة على الشاشة")
	}
	if readOnly["repair-apply"] {
		t.Fatal("repair-apply مصنّف قراءة وهو بيغيّر الجهاز")
	}
}

// معرّف غلط بيترفض قبل ما المستخدم يضغط، عشان ما يضيّعش ضغطة على الفاضي.
func TestRepairApplyPrecheckRejectsUnknownID(t *testing.T) {
	now := time.Now()
	if why := precheckApproval(&command{Cmd: "repair-apply", Arg: "nope-123"}, now); why == "" {
		t.Fatal("معرّف غير معروف عدّى الفحص المبكر")
	}
	if why := precheckApproval(&command{Cmd: "repair-apply", Arg: "hibernate"}, now); why != "" {
		t.Fatalf("بند معروف اترفض في الفحص المبكر: %s", why)
	}
	if why := precheckApproval(&command{Cmd: "repair-apply", Arg: ""}, now); why == "" {
		t.Fatal("أمر من غير بند عدّى الفحص المبكر")
	}
}

// بند غير معروف ما بيتنفّذش حتى لو وصل للتنفيذ.
func TestRepairApplyRefusesUnknownID(t *testing.T) {
	if _, err := repairApplyPayload("nope-123"); err == nil || !strings.Contains(err.Error(), "غير معروف") {
		t.Fatalf("بند غير معروف اتنفّذ أو السبب مش واضح: %v", err)
	}
}
