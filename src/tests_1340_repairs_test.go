package main

// 1.3.40: اختبارات قسم «إصلاح». اللي بيتقاس هنا هو المسار اللي المستخدم بيمشي
// عليه فعلًا: شاشة → /api/repair/apply → تسجيل الحالة القديمة → /api/undo/run.
// سكربتات ويندوز نفسها بتتقاس على جهاز حقيقي، وده مذكور في التقرير.

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type repairFake struct {
	state      map[string]repairState
	stateErr   map[string]error
	prior      map[string]string
	applyErr   map[string]error
	restoreErr error
	applied    []string
	restored   []string
	noTrials   bool
}

func newRepairFake() *repairFake {
	return &repairFake{
		state:    map[string]repairState{},
		stateErr: map[string]error{},
		prior:    map[string]string{},
		applyErr: map[string]error{},
	}
}

func (f *repairFake) install(t *testing.T) {
	t.Helper()
	oldState, oldApply, oldRestore := opsRepairState, opsRepairApply, opsRepairRestore
	oldDir := dataDirPath()
	setDataDir(t.TempDir())
	undoMu.Lock()
	undoList = nil
	undoMu.Unlock()
	// الجهاز اللي التجربة نجحت عليه فعلًا: البنود مفتوحة. الاختبارات اللي
	// بتقيس الحجب بتمسح السجل بنفسها.
	trialMu.Lock()
	trials = map[string]trialResult{}
	if !f.noTrials {
		for _, r := range repairCatalog {
			trials[r.ID] = trialResult{Key: r.ID, ID: r.ID, OK: true, At: time.Now()}
		}
	}
	trialMu.Unlock()
	opsRepairState = func(id string) (repairState, error) {
		if e, ok := f.stateErr[id]; ok {
			return repairState{}, e
		}
		return f.state[id], nil
	}
	opsRepairApply = func(id string) (string, error) {
		if e, ok := f.applyErr[id]; ok {
			return "", e
		}
		f.applied = append(f.applied, id)
		p, ok := f.prior[id]
		if !ok {
			p = `{"v":"absent"}`
		}
		return p, nil
	}
	opsRepairRestore = func(id, prior string) error {
		if f.restoreErr != nil {
			return f.restoreErr
		}
		f.restored = append(f.restored, id+"|"+prior)
		return nil
	}
	t.Cleanup(func() {
		opsRepairState, opsRepairApply, opsRepairRestore = oldState, oldApply, oldRestore
		setDataDir(oldDir)
		undoMu.Lock()
		undoList = nil
		undoMu.Unlock()
	})
}

func repairTestMux(t *testing.T) *http.ServeMux {
	t.Helper()
	oldTok := token
	token = "tok-rep"
	t.Cleanup(func() { token = oldTok })
	mux := http.NewServeMux()
	registerRepairs(mux)
	registerUndo(mux)
	return mux
}

func repairCall(t *testing.T, mux *http.ServeMux, path, body string) map[string]any {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5555"
	req.AddCookie(&http.Cookie{Name: "lc", Value: "tok-rep"})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("%s رجع %d: %s", path, w.Code, w.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s رد مش JSON: %.200s", path, w.Body.String())
	}
	return out
}

// ١) مفيش تنفيذ من غير موافقة على الشاشة، والموافقة الناقصة مش بتنادي النظام.
func TestQA1340RepairApplyNeedsConfirmation(t *testing.T) {
	f := newRepairFake()
	f.install(t)
	mux := repairTestMux(t)
	out := repairCall(t, mux, "/api/repair/apply", `{"ID":"bgapps","Confirmed":false}`)
	if ok, _ := out["ok"].(bool); ok {
		t.Fatal("التنفيذ اتم من غير موافقة صريحة")
	}
	if len(f.applied) != 0 {
		t.Fatalf("النظام اتنادى رغم الرفض: %v", f.applied)
	}
	if len(undoPending()) != 0 {
		t.Fatal("اتسجل بند تراجع لعملية مرفوضة")
	}
}

// ٢) البند اللي مش في السجل مابيتنفّذش، حتى لو الطلب جه بمعرّفه.
func TestQA1340RepairApplyRejectsUnknownID(t *testing.T) {
	f := newRepairFake()
	f.install(t)
	mux := repairTestMux(t)
	for _, id := range []string{"services", "", "HKLM-run"} {
		out := repairCall(t, mux, "/api/repair/apply", `{"ID":"`+id+`","Confirmed":true}`)
		if ok, _ := out["ok"].(bool); ok {
			t.Fatalf("بند غير معروف اتنفّذ: %q", id)
		}
	}
	if len(f.applied) != 0 {
		t.Fatalf("النظام اتنادى على بند غير معروف: %v", f.applied)
	}
}

// ٣) المسار الكامل: تنفيذ → تسجيل الحالة القديمة → تراجع بيرجّعها بالظبط →
// البند مابيفضلش معلّق. لو الحالة القديمة مش متسجّلة، التراجع مالوش معنى.
func TestQA1340ApplyThenUndoRestoresExactPrior(t *testing.T) {
	f := newRepairFake()
	f.prior["fx"] = `{"v":"0","m":"9e3e078012000000"}`
	f.install(t)
	mux := repairTestMux(t)
	out := repairCall(t, mux, "/api/repair/apply", `{"ID":"fx","Confirmed":true}`)
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("التنفيذ فشل: %v", out)
	}
	if len(f.applied) != 1 || f.applied[0] != "fx" {
		t.Fatalf("التنفيذ مناداش fx: %v", f.applied)
	}
	pend := undoPending()
	if len(pend) != 1 {
		t.Fatalf("بند التراجع ماتسجلش: %d", len(pend))
	}
	if pend[0].Kind != "fx" || pend[0].Prior != `{"v":"0","m":"9e3e078012000000"}` {
		t.Fatalf("الحالة القديمة اتسجلت غلط: kind=%q prior=%q", pend[0].Kind, pend[0].Prior)
	}
	if _, err := undoRun(pend[0].ID, false); err == nil {
		t.Fatal("التراجع اتنفّذ من غير موافقة")
	}
	if _, err := undoRun(pend[0].ID, true); err != nil {
		t.Fatalf("التراجع فشل: %v", err)
	}
	if len(f.restored) != 1 || f.restored[0] != `fx|{"v":"0","m":"9e3e078012000000"}` {
		t.Fatalf("التراجع ماناداش fx بحالته القديمة: %v", f.restored)
	}
	if len(undoPending()) != 0 {
		t.Fatal("البند لسه معلّق بعد التراجع — يقدر يترجع مرتين")
	}
	if _, err := undoRun(pend[0].ID, true); err == nil {
		t.Fatal("نفس البند اترجع مرتين")
	}
}

// ٤) تراجع فشل = البند بيفضل معلّق. ممنوع «تم» والرجوع ماحصلش.
func TestQA1340FailedUndoStaysPending(t *testing.T) {
	f := newRepairFake()
	f.restoreErr = errors.New("النظام رفض")
	f.install(t)
	mux := repairTestMux(t)
	if out := repairCall(t, mux, "/api/repair/apply", `{"ID":"bgapps","Confirmed":true}`); out["ok"] != true {
		t.Fatalf("التنفيذ فشل: %v", out)
	}
	pend := undoPending()
	if len(pend) != 1 {
		t.Fatalf("بند التراجع ماتسجلش: %d", len(pend))
	}
	if _, err := undoRun(pend[0].ID, true); err == nil {
		t.Fatal("رجع نجاح والتراجع فشل")
	}
	if len(undoPending()) != 1 {
		t.Fatal("البند اختفى بعد فشل التراجع")
	}
}

// ٥) لو البند مطبّق بالفعل، مفيش تنفيذ تاني: الخطوة المتاحة هي التراجع.
func TestQA1340ApplyRefusesAlreadyApplied(t *testing.T) {
	f := newRepairFake()
	f.state["bgapps"] = repairState{Applied: true, Now: "1"}
	f.install(t)
	mux := repairTestMux(t)
	out := repairCall(t, mux, "/api/repair/apply", `{"ID":"bgapps","Confirmed":true}`)
	if ok, _ := out["ok"].(bool); ok {
		t.Fatal("البند اتنفّذ وهو مطبّق بالفعل")
	}
	if len(f.applied) != 0 {
		t.Fatalf("النظام اتنادى على بند مطبّق: %v", f.applied)
	}
}

// ٦) العدّاد بيعد بس اللي قابل للتنفيذ فعلًا: مش المطبّق، ومش اللي حالته مش مقروءة.
func TestQA1340RunnableCountsOnlyReadableUnapplied(t *testing.T) {
	f := newRepairFake()
	f.state["bgapps"] = repairState{Applied: true, Now: "1"}
	f.stateErr["fx"] = errors.New("مش قادر أقرا")
	f.install(t)
	// 1.3.53: القايمة بقت بتشمل بنود بدء التشغيل كمان؛ الاختبار ده بيخص بنود
	// الإصلاح، فبنثبّت قراءة بنود بدء التشغيل على «مفيش» عشان يفضل حاسم.
	oldStartup := startupRowsForRepair
	startupRowsForRepair = func() ([]startupRow, error) { return nil, nil }
	t.Cleanup(func() { startupRowsForRepair = oldStartup })
	// 1.4.3: البنود الجديدة (hibernate, powerplan, menudelay, taskbaranim) بتقرا
	// من نفس مسار القراءة، فبنثبّت حالتها هنا عشان الاختبار يفضل حاسم.
	oldR2 := opsRepair2State
	opsRepair2State = func(id string) (repair2State, error) {
		return repair2State{Now: "0", Want: "0"}, nil
	}
	t.Cleanup(func() { opsRepair2State = oldR2 })
	items, runnable := repairList()
	if runnable != 0 {
		t.Fatalf("العدّاد قال %d وفي الحقيقة مفيش بند قابل للتنفيذ", runnable)
	}
	if len(items) != len(repairCatalog)+len(repair2Catalog) {
		t.Fatalf("البنود المعروضة %d مش %d", len(items), len(repairCatalog)+len(repair2Catalog))
	}
	var sawErr bool
	for _, it := range items {
		if it["id"] == "fx" {
			if s, _ := it["err"].(string); s == "" {
				t.Fatal("بند حالته مش مقروءة اتعرض من غير سبب")
			}
			sawErr = true
		}
	}
	if !sawErr {
		t.Fatal("البند اللي مش مقروء اختفى من الشاشة بدل ما يظهر بسببه")
	}
}

// ٧) الحالة القديمة المسجّلة بتتحقق قبل ما توصل للريجستري: مسار مفتاح غريب
// أو قيمة مش من الشكل المعروف = رفض.
func TestQA1340PriorValidation(t *testing.T) {
	good := []struct{ id, prior string }{
		{"bgapps", `{"v":"absent"}`},
		{"bgapps", `{"v":"0"}`},
		{"bgapps", `{"v":"1"}`},
		{"fx", `{"v":"absent","m":"absent"}`},
		{"fx", `{"v":"0","m":"9e3e078012000000"}`},
		{"fx", `{"v":"3","m":""}`},
	}
	for _, g := range good {
		if !validRepairPrior(g.id, g.prior) {
			t.Fatalf("حالة سليمة اترفضت: %s %s", g.id, g.prior)
		}
	}
	bad := []struct{ id, prior string }{
		{"bgapps", `{"v":"absent","m":"9e3e078012000000"}`},
		{"bgapps", `{"v":"2"}`},
		{"bgapps", `{"v":"yes"}`},
		{"fx", `{"v":"0","m":"zz"}`},
		{"fx", `{"v":"0","m":"9e3e0780120000"}`},
		{"fx", `{"v":"9"}`},
		{"fx", `not json`},
		{"weird", `{"v":"0"}`},
	}
	for _, b := range bad {
		if validRepairPrior(b.id, b.prior) {
			t.Fatalf("حالة غير سليمة اتحسبت سليمة: %s %s", b.id, b.prior)
		}
	}
	// والتراجع الحقيقي بيرفض قبل أي تنفيذ.
	called := false
	old := opsPS2Why
	opsPS2Why = func(key, envPath string, timeout time.Duration) (string, bool, string) {
		called = true
		return "", false, ""
	}
	t.Cleanup(func() { opsPS2Why = old })
	if err := repairRestoreReal("fx", `{"v":"0","m":"zz"}`); err == nil {
		t.Fatal("التراجع قبل حالة قديمة غير سليمة")
	}
	if called {
		t.Fatal("التراجع نادى النظام بحالة قديمة غير سليمة")
	}
}

// ٨) نوع تراجع مش معروف مابيتنفّذش.
func TestQA1340UndoRefusesUnknownKind(t *testing.T) {
	f := newRepairFake()
	f.install(t)
	undoMu.Lock()
	undoList = append(undoList, undoEntry{ID: "x1", Kind: "services", Name: "خدمة", Prior: ""})
	undoMu.Unlock()
	if _, err := undoRun("x1", true); err == nil {
		t.Fatal("تراجع بنوع غير معروف اتنفّذ")
	}
	if len(f.restored) != 0 {
		t.Fatalf("النظام اتنادى: %v", f.restored)
	}
	if len(undoPending()) != 1 {
		t.Fatal("البند اتشال رغم إن التراجع مرفوض")
	}
}

// ٩) الشاشة نفسها: قسم «إصلاح» قبل «تشخيص»، والواجهة بتنادي المسار الجديد،
// ومسار التنفيذ القديم اللي كان جوه «تشخيص» بقى بيشاور على قسم الإصلاح.
// (ده الاختبار اللي بيمسك الحالة اللي حصلت في 1.3.39: قيمة محسوبة ومش ظاهرة.)
func TestQA1340RepairSectionWiredInPanel(t *testing.T) {
	html, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	h := string(html)
	if !strings.Contains(h, `id="reps"`) || !strings.Contains(h, `id="reppill"`) {
		t.Fatal("قسم الإصلاح مش موجود في الصفحة")
	}
	iRep := strings.Index(h, "إصلاح — اللي بيتغيّر فعلًا")
	iDia := strings.Index(h, "تشخيص — أرقام بس، مش تغيير")
	if iRep < 0 || iDia < 0 {
		t.Fatalf("عنوان القسمين مش موجود: إصلاح=%d تشخيص=%d", iRep, iDia)
	}
	if iRep > iDia {
		t.Fatal("قسم التشخيص بيظهر قبل قسم الإصلاح — الترتيب اللي اتعتمد العكس")
	}
	js, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	j := string(js)
	if !strings.Contains(j, "async function showRepairs()") {
		t.Fatal("دالة عرض الإصلاحات مش موجودة")
	}
	if !strings.Contains(j, "/api/repair/list") || !strings.Contains(j, "/api/repair/apply") {
		t.Fatal("الواجهة مش بتنادي مسارات الإصلاح")
	}
	if !strings.Contains(j, "showRepairs();") {
		t.Fatal("دالة الإصلاحات مش متوصّلة بفتح التاب")
	}
	if strings.Count(j, "if (row.childNodes.length) d.appendChild(row);") != 2 {
		t.Fatal("فيه كارت بيطلع إطار فاضي لما مفيش إجراء — الشرط لازم في الإصلاحات وفي بنود بدء التشغيل")
	}
	if strings.Contains(j, "    d.appendChild(row);\n    d.appendChild(out);") {
		t.Fatal("الصف بيتضاف من غير شرط، فبيطلع صندوق فاضي")
	}
	if !strings.Contains(j, "ده بيتنفّذ من قسم «إصلاح» فوق") {
		t.Fatal("قسم التشخيص لسه بيعرض زرار تنفيذ بدل ما يشاور على قسم الإصلاح")
	}
}

// ١٠) «جرّب وارجّع»: بيكتب فعلًا، بيقرا، بيرجّع، بيقرا تاني — والقيم كلها
// متسجّلة في النتيجة اللي بتتعرض. لو أي خطوة ما تمّتش، النتيجة مش ناجحة.
func TestQA1340TrialWritesReadsAndRestores(t *testing.T) {
	f := newRepairFake()
	f.install(t)
	var readCount int
	oldState := opsRepairState
	opsRepairState = func(id string) (repairState, error) {
		readCount++
		switch readCount {
		case 1:
			return repairState{Applied: false, Now: "absent"}, nil
		case 2:
			return repairState{Applied: true, Now: "1"}, nil
		default:
			return repairState{Applied: false, Now: "absent"}, nil
		}
	}
	t.Cleanup(func() { opsRepairState = oldState })
	res := repairTrial("bgapps")
	if !res.OK {
		t.Fatalf("التجربة السليمة ما نجحتش: why=%q left=%q", res.Why, res.Left)
	}
	if len(res.Steps) != 1 {
		t.Fatalf("عدد الخطوات %d", len(res.Steps))
	}
	s := res.Steps[0]
	if s.Before != "مش موجودة" || s.Wrote != "1" || s.Read != "1" || s.Final != "مش موجودة" {
		t.Fatalf("القيم المسجّلة غلط: %+v", s)
	}
	if len(f.restored) != 1 || f.restored[0] != `bgapps|{"v":"absent"}` {
		t.Fatalf("الرجوع ماناداش الحالة القديمة: %v", f.restored)
	}
}

// ١١) لو الرجوع فشل: البند يتقفل، والقيمة اللي سابها تتقال، ومفيش تنفيذ عادي.
func TestQA1340FailedTrialBlocksRepair(t *testing.T) {
	f := newRepairFake()
	f.restoreErr = errors.New("النظام رفض")
	f.install(t)
	oldState := opsRepairState
	n := 0
	opsRepairState = func(id string) (repairState, error) {
		n++
		if n == 1 {
			return repairState{Now: "absent"}, nil
		}
		return repairState{Applied: true, Now: "1"}, nil
	}
	t.Cleanup(func() { opsRepairState = oldState })
	res := repairTrial("bgapps")
	if res.OK {
		t.Fatal("التجربة اتحسبت ناجحة والرجوع فشل")
	}
	if res.Left == "" {
		t.Fatal("مفيش بيان بالقيمة اللي سابتها التجربة")
	}
	mux := repairTestMux(t)
	out := repairCall(t, mux, "/api/repair/apply", `{"ID":"bgapps","Confirmed":true}`)
	if ok, _ := out["ok"].(bool); ok {
		t.Fatal("البند اتنفّذ بعد تجربة فاشلة")
	}
	if ok, why := trialGate("bgapps"); ok || why == "" {
		t.Fatalf("البوابة مفتوحة بعد تجربة فاشلة: ok=%v why=%q", ok, why)
	}
}

// ١٢) مفيش تنفيذ قبل تجربة ناجحة — لا للبند الجديد ولا لبند بدء التشغيل الموجود.
func TestQA1340NothingAppliesBeforeTrial(t *testing.T) {
	f := newRepairFake()
	f.noTrials = true
	f.install(t)
	mux := repairTestMux(t)
	out := repairCall(t, mux, "/api/repair/apply", `{"ID":"bgapps","Confirmed":true}`)
	if ok, _ := out["ok"].(bool); ok {
		t.Fatal("البند اتنفّذ قبل أي تجربة")
	}
	if len(f.applied) != 0 {
		t.Fatal("النظام اتنادى قبل التجربة")
	}
	trialPut(trialResult{Key: "bgapps", ID: "bgapps", OK: true, At: time.Now()})
	out = repairCall(t, mux, "/api/repair/apply", `{"ID":"bgapps","Confirmed":true}`)
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("التنفيذ اترفض بعد تجربة ناجحة: %v", out)
	}
	if ok, _ := trialGate("speed:OneDrive"); ok {
		t.Fatal("بوابة بند بدء التشغيل مفتوحة قبل التجربة")
	}
	trialPut(trialResult{Key: "speed:OneDrive", ID: "speed", OK: true, At: time.Now()})
	if ok, why := trialGate("speed:OneDrive"); !ok {
		t.Fatalf("البوابة لسه مقفولة بعد تجربة ناجحة: %s", why)
	}
}

// ١٣) التجربة نفسها محتاجة موافقة صريحة، ومابتكتبش حاجة من غيرها.
func TestQA1340TrialNeedsConfirmation(t *testing.T) {
	f := newRepairFake()
	f.install(t)
	repairTestMux(t)
	mux2 := http.NewServeMux()
	registerRepairTrial(mux2)
	out := repairCall(t, mux2, "/api/repair/selftest", `{"ID":"bgapps","Confirmed":false}`)
	if ok, _ := out["ok"].(bool); ok {
		t.Fatal("التجربة اتنفّذت من غير موافقة")
	}
	if len(f.applied) != 0 || len(f.restored) != 0 {
		t.Fatalf("النظام اتنادى من غير موافقة: applied=%v restored=%v", f.applied, f.restored)
	}
	repairCall(t, mux2, "/api/repair/selftest", `{"ID":"bgapps","Confirmed":true}`)
	if len(f.applied) != 1 {
		t.Fatalf("التجربة ما نفّذتش: %v", f.applied)
	}
	if len(f.restored) != 1 {
		t.Fatalf("التجربة ما رجّعتش: %v", f.restored)
	}
}
