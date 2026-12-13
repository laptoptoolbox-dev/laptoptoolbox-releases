package main

// 1.3.53: سجل العمليات، وبنود بدء التشغيل جوه قايمة الإصلاح، والسؤال قبل
// محاولة أي بند محتاج صلاحية مدير.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// السجل بيتكتب ويتقرا بالترتيب الصح، وبيفضل بعد إعادة التشغيل.
func TestOpsLogAppendAndRead(t *testing.T) {
	withDataDir(t)
	appendOpsLog(opEntry{Kind: "clean", Item: "ملفات مؤقتة", OK: true, FreedMB: 120, Deleted: 44})
	appendOpsLog(opEntry{Kind: "repair", Item: "إيقاف تطبيقات الخلفية", OK: true, UndoID: "u1"})
	got := readOpsLog(10)
	if len(got) != 2 {
		t.Fatalf("عدد السطور = %d، المفروض 2", len(got))
	}
	// الأحدث الأول.
	if got[0].Kind != "repair" || got[1].Kind != "clean" {
		t.Fatalf("الترتيب غلط: %+v", got)
	}
	if got[1].FreedMB != 120 || got[1].Deleted != 44 {
		t.Fatalf("أرقام التنظيف غلط: %+v", got[1])
	}
	if got[0].UndoID != "u1" {
		t.Fatalf("حالة التراجع مش متسجلة: %+v", got[0])
	}
}

// السجل مايزدادش بلا حد: بيقصّ نفسه.
func TestOpsLogIsBounded(t *testing.T) {
	withDataDir(t)
	for i := 0; i < 620; i++ {
		appendOpsLog(opEntry{Kind: "clean", Item: "بند", OK: true, Deleted: i})
	}
	if n := len(readOpsLog(2000)); n > opsLogMax*2+5 {
		t.Fatalf("السجل كبر أكتر من الحد: %d سطر", n)
	}
	if n := len(readOpsLog(50)); n != 50 {
		t.Fatalf("قراءة آخر ٥٠ رجّعت %d", n)
	}
}

// المسار بيرجع JSON سليم.
func TestOpsLogRoute(t *testing.T) {
	withDataDir(t)
	token = "testtoken"
	mux := http.NewServeMux()
	registerOpsLog(mux)
	req := httptest.NewRequest("GET", "/api/ops/log", nil)
	req.RemoteAddr = "127.0.0.1:41234"
	req.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("رد مش JSON: %v", err)
	}
	if out["ok"] != true {
		t.Fatalf("الرد: %+v", out)
	}
}

// بند بدء تشغيل من غير تجربة ناجحة مايتنفّذش من قايمة الإصلاح.
func TestStartupRepairRequiresTrial(t *testing.T) {
	withDataDir(t)
	token = "testtoken"
	mux := http.NewServeMux()
	registerRepairs(mux)
	req := httptest.NewRequest("POST", "/api/repair/apply", strings.NewReader(`{"ID":"startup:SomeApp","Confirmed":true}`))
	req.RemoteAddr = "127.0.0.1:41234"
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("رد مش JSON: %v", err)
	}
	if out["ok"] == true {
		t.Fatalf("بند من غير تجربة اتنفّذ: %+v", out)
	}
	why, _ := out["why"].(string)
	if strings.TrimSpace(why) == "" {
		t.Fatalf("مفيش سبب للرفض: %+v", out)
	}
}

// من غير موافقة على الشاشة: مفيش تنفيذ.
func TestStartupRepairNeedsConfirmation(t *testing.T) {
	withDataDir(t)
	token = "testtoken"
	mux := http.NewServeMux()
	registerRepairs(mux)
	req := httptest.NewRequest("POST", "/api/repair/apply", strings.NewReader(`{"ID":"startup:SomeApp","Confirmed":false}`))
	req.RemoteAddr = "127.0.0.1:41234"
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	if out["ok"] == true {
		t.Fatalf("اتنفّذ من غير موافقة: %+v", out)
	}
}

// الواجهة: السؤال عن الصلاحية بيحصل قبل المحاولة، مش بعد الفشل.
func TestCleanPanelAsksAdminBeforeTrying(t *testing.T) {
	js, err := readUIFile(t, "app.js"), error(nil)
	_ = err
	if !strings.Contains(js, "clAskAdmin") {
		t.Fatal("مفيش سؤال صلاحية قبل التنفيذ في تاب التنظيف")
	}
	if !strings.Contains(js, "if (needAdmin) { clAskAdmin(") {
		t.Fatal("السؤال مش متوصّل بمسار التنفيذ")
	}
	if !strings.Contains(js, "/api/clean/elevate-retry") {
		t.Fatal("السؤال مش بيستخدم مسار الرفع الموجود")
	}
}
