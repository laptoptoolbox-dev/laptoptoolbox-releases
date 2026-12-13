package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ——— 1.3.49: القياسات ما تفشلش كلها مع بعض على جهاز بطيء ———

// الترتيب: الرخيص الأول، عشان القياسات السريعة تخلص قبل ما الثقيلة تاخد وقتها.
func TestScanProbeOrderIsCheapFirst(t *testing.T) {
	want := []string{"mem", "disks", "procs", "startup", "events", "battery", "batteryWear", "physical"}
	if strings.Join(probeOrder, ",") != strings.Join(want, ",") {
		t.Fatalf("ترتيب القياسات = %v، المفروض %v", probeOrder, want)
	}
	if len(probeOrder) != 8 {
		t.Fatalf("عدد القياسات = %d، المفروض 8", len(probeOrder))
	}
}

// مفيش قياس بياخد مهلة أقل من مهلة الجولة الأولى (كان فيه أرضية ٥ ثواني
// بتخلّي القياسات اللي في آخر الطابور تفشل من غير ما تقيس حاجة).
func TestNoProbeGetsStarvedTimeout(t *testing.T) {
	old := probeRun
	t.Cleanup(func() { probeRun = old })

	var mu sync.Mutex
	got := map[string]time.Duration{}
	probeRun = func(key string, timeout time.Duration) Probe {
		mu.Lock()
		got[key] = timeout
		mu.Unlock()
		return Probe{OK: true, Check: key}
	}

	collect()

	mu.Lock()
	defer mu.Unlock()
	if len(got) != len(probeOrder) {
		t.Fatalf("اتقاس %d قياس، المفروض %d", len(got), len(probeOrder))
	}
	for _, k := range probeOrder {
		to, ok := got[k]
		if !ok {
			t.Fatalf("القياس %s ماشتغلش خالص", k)
		}
		if to < scanProbeFirst {
			t.Fatalf("القياس %s خد مهلة %v، أقل من مهلة الجولة الأولى %v", k, to, scanProbeFirst)
		}
	}
}

// القياس اللي ماخلصش بيتعاد لوحده وبمهلة أطول، والناجح مايتعادش.
func TestTimedOutProbeRetriedAloneWithLongerTimeout(t *testing.T) {
	old := probeRun
	t.Cleanup(func() { probeRun = old })

	var mu sync.Mutex
	calls := map[string][]time.Duration{}
	probeRun = func(key string, timeout time.Duration) Probe {
		mu.Lock()
		calls[key] = append(calls[key], timeout)
		n := len(calls[key])
		mu.Unlock()
		if key == "mem" && n == 1 {
			return Probe{Check: key, TimedOut: true, Err: "الجهاز بطيء جدًا: القياس ماخلصش في 30 ثانية فاتوقف"}
		}
		return Probe{OK: true, Check: key}
	}

	r := collect()

	mu.Lock()
	defer mu.Unlock()
	if len(calls["mem"]) != 2 {
		t.Fatalf("القياس البطيء اتعاد %d مرة، المفروض مرة واحدة زيادة", len(calls["mem"])-1)
	}
	if calls["mem"][1] <= calls["mem"][0] {
		t.Fatalf("إعادة المحاولة بمهلة مش أطول: %v ثم %v", calls["mem"][0], calls["mem"][1])
	}
	for _, k := range probeOrder {
		if k == "mem" {
			continue
		}
		if len(calls[k]) != 1 {
			t.Fatalf("قياس ناجح (%s) اتعاد %d مرة من غير داعي", k, len(calls[k])-1)
		}
	}
	if !r.Mem.OK {
		t.Fatalf("نتيجة إعادة المحاولة مش ظاهرة في التقرير: %+v", r.Mem)
	}
	if r.Mem.Attempts != 2 {
		t.Fatalf("عدد المحاولات المسجل = %d، المفروض 2", r.Mem.Attempts)
	}
}

// جهاز بطيء لدرجة إن القياسات ماخلصتش: التقرير يقولها بصراحة، مش يطلع فاضي.
func TestSlowMachineSaysSoInsteadOfEmptyReport(t *testing.T) {
	slow := Probe{TimedOut: true, Err: "الجهاز بطيء جدًا: القياس ماخلصش في 60 ثانية فاتوقف", Attempts: 2}
	r := &Raw{At: time.Now(), Mem: slow, Disks: slow, Procs: slow, Startup: Probe{OK: true}}
	rep := analyze(r)

	found := false
	for _, it := range rep.Items {
		if strings.Contains(it.Title, "الجهاز بطيء جدًا للقياس") {
			found = true
			if it.Sev != "high" {
				t.Fatalf("خطورة البند = %q، المفروض high", it.Sev)
			}
		}
	}
	if !found {
		t.Fatalf("مفيش بند بيقول إن الجهاز بطيء جدًا للقياس: %+v", rep.Items)
	}
	if len(rep.Missing) == 0 {
		t.Fatal("القياسات الناقصة ما اتسجلتش")
	}
}

// المهلة نصها بيقول السبب الحقيقي: الجهاز بطيء، مش «خطأ غامض».
func TestTimeoutReasonBlamesSlowMachine(t *testing.T) {
	why := probeReason(Probe{TimedOut: true, Err: "الجهاز بطيء جدًا: القياس ماخلصش في 30 ثانية فاتوقف"})
	if !strings.Contains(why, "بطيء") {
		t.Fatalf("سبب المهلة مش بيقول إن الجهاز بطيء: %q", why)
	}
}

// ——— 1.3.49: مكان النسخة الاحتياطية قرار المستخدم ———

func authedReq(t *testing.T, mux *http.ServeMux, method, path, body string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:41234"
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: الرد مش JSON (%d): %s", method, path, w.Code, w.Body.String())
	}
	return out
}

func TestBackupPlanAPIBlocksWithoutChosenPlace(t *testing.T) {
	old := appCfg
	t.Cleanup(func() { appCfg = old })
	appCfg.BackupDst = ""
	token = "testtoken"

	out := authedReq(t, newMux(8099), "GET", "/api/backup/plan", "")
	if out["ok"] != false {
		t.Fatalf("الخطة اتقبلت من غير مكان مختار: %+v", out)
	}
	why, _ := out["blocked"].(string)
	if strings.TrimSpace(why) == "" {
		t.Fatalf("سبب المنع مش واضح: %+v", out)
	}
	// مفيش مكان اتحدد تلقائيًا، ومفيش مسار نسخة في الرد.
	if dst, _ := out["dst"].(string); dst != "" {
		t.Fatalf("الرد فيه مكان تلقائي: %q", dst)
	}
	if _, has := out["dstDir"]; has {
		t.Fatalf("الرد فيه مسار نسخة من غير اختيار المستخدم: %+v", out)
	}
}

func TestBackupDestAPIRejectsForbiddenAndAcceptsChosen(t *testing.T) {
	old := appCfg
	t.Cleanup(func() { appCfg = old })
	appCfg.BackupDst = ""
	// 1.4.26: D: بقى مسموح بقرار صاحب البرنامج، فالحماية بتتجرّب بقرص في قايمة المنع.
	oldF := backupForbiddenVolumes
	backupForbiddenVolumes = []string{"D:"}
	t.Cleanup(func() { backupForbiddenVolumes = oldF })
	token = "testtoken"
	mux := newMux(8099)

	out := authedReq(t, mux, "POST", "/api/backup/dest", `{"dst":"D:\\Backups"}`)
	if out["ok"] != false {
		t.Fatalf("القرص المستثنى اتقبل: %+v", out)
	}
	if why, _ := out["why"].(string); !strings.Contains(why, "مستثنى") {
		t.Fatalf("سبب الرفض مش واضح: %+v", out)
	}
	if appCfg.BackupDst != "" {
		t.Fatalf("مكان مرفوض اتحفظ: %q", appCfg.BackupDst)
	}

	dst := filepath.Join(t.TempDir(), "Backups")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	out = authedReq(t, mux, "POST", "/api/backup/dest", `{"dst":"`+strings.ReplaceAll(dst, `\`, `\\`)+`"}`)
	if out["ok"] != true {
		t.Fatalf("مكان صالح اترفض: %+v", out)
	}
	if appCfg.BackupDst != dst {
		t.Fatalf("المكان المحفوظ = %q، المفروض %q", appCfg.BackupDst, dst)
	}

	get := authedReq(t, mux, "GET", "/api/backup/dest", "")
	if get["dst"] != dst {
		t.Fatalf("القراءة رجّعت %+v", get)
	}
}
