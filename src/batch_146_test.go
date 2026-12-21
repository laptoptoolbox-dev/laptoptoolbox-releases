package main

// اختبارات 1.4.6: كارت الموافقة المجمّعة والاستبعاد.
// القاعدة: التنفيذ بيمشي على البنود اللي المستخدم سابها بس، ولازم تكون مجموعة
// جزئية من الأمر المعلّق نفسه؛ وأي بند مالوش رجوع بيتطلب بموافقة لوحده.

import (
	"strings"
	"testing"
	"time"
)

// أمر تنظيف معلّق على بنود حقيقية من الجهاز (بعد تثبيت بدائل القياس).
func pendingCleanCmd(t *testing.T, itemIDs ...string) (*command, map[string]string) {
	t.Helper()
	ids := cleanIDs(t)
	arg := []string{}
	for _, it := range itemIDs {
		id := idOf(t, ids, it)
		if id == "" {
			t.Fatalf("مفيش معرّف للبند %s", it)
		}
		arg = append(arg, id)
	}
	return &command{ID: "abc123", Cmd: "clean-apply", Arg: strings.Join(arg, ","), Ver: version,
		Issued:  time.Now().UTC().Format(time.RFC3339),
		Expires: time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339)}, ids
}

func TestPendingBatchListsItemsWithIDs(t *testing.T) {
	oldOff := appCfg.ChannelOff
	appCfg.ChannelOff = false
	t.Cleanup(func() { appCfg.ChannelOff = oldOff })
	c, _ := pendingCleanCmd(t, "usertemp", "wintemp")

	list := chanPendingList()
	if len(list) != 0 {
		t.Fatalf("القائمة المفروض تبدأ فاضية: %v", list)
	}
	queueApproval(c)
	defer takePending(c.ID)
	rows := chanPendingList()
	if len(rows) != 1 {
		t.Fatalf("عدد الأوامر المعلّقة %d، والمتوقع 1", len(rows))
	}
	if batch, _ := rows[0]["batch"].(bool); !batch {
		t.Fatal("الأمر مش معلّم كأمر مجموعة")
	}
	items, _ := rows[0]["items"].([]map[string]any)
	if len(items) != 2 {
		t.Fatalf("البنود %v، والمتوقع اتنين", rows[0]["items"])
	}
	for _, it := range items {
		if str(it, "id") == "" || str(it, "name") == "" {
			t.Fatalf("بند من غير معرّف أو اسم: %v", it)
		}
	}
}

// المستخدم شال بند: التنفيذ بيمشي على المختار بس.
func TestSubsetKeepsOnlyChosen(t *testing.T) {
	c, ids := pendingCleanCmd(t, "usertemp", "wintemp")
	one := idOf(t, ids, "usertemp")
	arg, why := chosenSubset(c, []string{one}, time.Now())
	if why != "" {
		t.Fatalf("الاستبعاد اترفض: %s", why)
	}
	if arg != one {
		t.Fatalf("الأمر اتنفّذ على %q، والمختار %q", arg, one)
	}
}

// معرّف من بره الأمر المعلّق = رفض الأمر كله.
func TestSubsetRejectsForeignID(t *testing.T) {
	c, ids := pendingCleanCmd(t, "usertemp", "wintemp")
	_, why := chosenSubset(c, []string{idOf(t, ids, "usertemp"), "aaaaaaaaaa"}, time.Now())
	if why == "" || !strings.Contains(why, "مش من ضمن") {
		t.Fatalf("معرّف غريب عدّى: %q", why)
	}
}

// بند مالهوش رجوع مستحيل يدخل التنفيذ المجمّع حتى لو اتبعت في القائمة.
func TestSubsetRejectsIrreversibleItem(t *testing.T) {
	c, ids := pendingCleanCmd(t, "usertemp", "recycle")
	_, why := chosenSubset(c, []string{idOf(t, ids, "recycle")}, time.Now())
	if why == "" || !strings.Contains(why, "مالهوش رجوع") {
		t.Fatalf("بند مالهوش رجوع عدّى في التنفيذ المجمّع: %q", why)
	}
}

// ولا بند مختار = مفيش تنفيذ.
func TestSubsetEmptyIsRefused(t *testing.T) {
	c, _ := pendingCleanCmd(t, "usertemp")
	if _, why := chosenSubset(c, nil, time.Now()); why == "" {
		t.Fatal("قائمة فاضية عدّت")
	}
}

// الاستبعاد مبيشتغلش على أمر مش أمر مجموعة (زي restart).
func TestSubsetOnlyForBatchCommands(t *testing.T) {
	c := &command{ID: "x", Cmd: "restart", Arg: ""}
	if _, why := chosenSubset(c, []string{"aaaaaaaaaa"}, time.Now()); why == "" {
		t.Fatal("الاستبعاد اشتغل على أمر مش أمر مجموعة")
	}
}

// كارت الموافقة بيقيس أحجام البنود لما يتفتح، والمجموع بيطلع منها.
func TestPendingSizesSumItems(t *testing.T) {
	c, _ := pendingCleanCmd(t, "usertemp", "wintemp")
	old := pendingItemSize
	pendingItemSize = func(ci cleanItem) (int64, bool) { return 3 * MB, true }
	t.Cleanup(func() { pendingItemSize = old })

	items, total, known := pendingSizes(c, time.Now())
	if len(items) != 2 {
		t.Fatalf("البنود %d، والمتوقع 2", len(items))
	}
	if !known {
		t.Fatal("المجموع مش مقروء والقياس رجع تمام")
	}
	if total != 6*MB {
		t.Fatalf("المجموع %d، والمتوقع %d", total, 6*MB)
	}
	for _, it := range items {
		if b, _ := it["bytes"].(int64); b != 3*MB {
			t.Fatalf("حجم البند %v، والمتوقع %d", it["bytes"], 3*MB)
		}
		if ok, _ := it["known"].(bool); !ok {
			t.Fatalf("البند %v مش مقروء والقياس رجع تمام", it["name"])
		}
	}
}
