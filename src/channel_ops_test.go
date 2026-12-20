package main

// اختبارات 1.3.9: أوامر العمل على القناة.
// القاعدة اللي بتتختبر: أمر تنفيذ مبيغيّرش حاجة إلا لو موقّع، ومعرّفاته صادرة من
// قائمة عملها البرنامج نفسه على نفس الجهاز، والبند قابل للتنفيذ فعلًا.

import (
	"crypto/ecdh"
	"errors"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

// ——— أدوات ———

func withResChannel(t *testing.T) (*capRT, *ecdh.PrivateKey) {
	t.Helper()
	oldOff := appCfg.ChannelOff
	appCfg.ChannelOff = false
	resPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("توليد مفتاح النتايج: %v", err)
	}
	resPub := base64.StdEncoding.EncodeToString(resPriv.PublicKey().Bytes())
	if err := saveChanID(chanIdentity{Suffix: "testsuffix09", ResPub: resPub}); err != nil {
		t.Fatalf("مش قادر أكتب هوية القناة: %v", err)
	}
	rt := &capRT{}
	oldClient := channelHTTPClient()
	setChannelClient(&http.Client{Transport: rt})
	t.Cleanup(func() {
		appCfg.ChannelOff = oldOff
		setChannelClient(oldClient)
		_ = os.Remove(chanIDPath())
	})
	return rt, resPriv
}

func openResult(t *testing.T, priv *ecdh.PrivateKey, cmdID, dev, body string) map[string]any {
	t.Helper()
	var env struct {
		E, C string
	}
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		t.Fatalf("غلاف النتيجة مش JSON: %v", err)
	}
	ephRaw, err := base64.StdEncoding.DecodeString(env.E)
	if err != nil {
		t.Fatalf("مفتاح مؤقت تالف: %v", err)
	}
	ephPub, err := ecdh.X25519().NewPublicKey(ephRaw)
	if err != nil {
		t.Fatalf("مفتاح مؤقت تالف: %v", err)
	}
	shared, err := priv.ECDH(ephPub)
	if err != nil {
		t.Fatalf("ECDH فشل: %v", err)
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, []byte(chanResDomain), []byte("res")), key); err != nil {
		t.Fatalf("HKDF فشل: %v", err)
	}
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		t.Fatalf("AEAD: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(env.C)
	if err != nil || len(raw) < aead.NonceSize()+aead.Overhead() {
		t.Fatalf("حمولة مشفّرة تالفة")
	}
	aad := []byte(chanResDomain + "\n" + cmdID + "\n" + dev)
	open, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], aad)
	if err != nil {
		t.Fatalf("فك النتيجة فشل: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(open, &out); err != nil {
		t.Fatalf("النتيجة المفكوكة مش JSON: %v", err)
	}
	return out
}

func runSigned(t *testing.T, rt *capRT, cmd, arg string) *command {
	t.Helper()
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("مش قادر أولّد معرّف أمر: %v", err)
	}
	id := hex.EncodeToString(buf)
	c := sign(t, &command{
		ID: id, Cmd: cmd, Arg: arg, Dev: deviceID(), Ver: version,
		Issued:  time.Now().UTC().Format(time.RFC3339),
		Expires: time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339),
	}, testCmdPriv)
	rt.mu.Lock()
	rt.body = feed(t, cmdLine(t, c))
	rt.posts = nil
	rt.mu.Unlock()
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة رجّعت خطأ: %v", err)
	}
	return c
}

func lastPost(t *testing.T, rt *capRT) string {
	t.Helper()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.posts) == 0 {
		return ""
	}
	return rt.posts[len(rt.posts)-1]
}

// stubStartup: بديل PowerShell — بيرجّع قائمة، وبيسجّل كل تعديل اتعمل.
type startupStub struct {
	rows  []startupRow
	sets  []string
	fail  bool
	calls int
}

func (s *startupStub) install(t *testing.T) {
	t.Helper()
	old := opsPS2Why
	opsPS2Why = func(key, envPath string, timeout time.Duration) (string, bool, string) {
		s.calls++
		switch key {
		case "startuplist":
			b, _ := json.Marshal(s.rows)
			return string(b), true, ""
		case "startupset":
			if s.fail {
				return "", false, "رفض تجريبي"
			}
			s.sets = append(s.sets, envPath)
			parts := strings.SplitN(envPath, "\t", 2)
			if len(parts) == 2 {
				for i := range s.rows {
					if s.rows[i].Name == parts[1] && s.rows[i].Hive == "HKCU" {
						s.rows[i].State = "on"
						if parts[0] == "off" {
							s.rows[i].State = "off"
						}
					}
				}
			}
			return "ok", true, ""
		}
		return "", false, "مفتاح غير معروف"
	}
	t.Cleanup(func() { opsPS2Why = old })
}

func stubElevated(t *testing.T, v bool) {
	t.Helper()
	old := opsElevated
	opsElevated = func() bool { return v }
	t.Cleanup(func() { opsElevated = old })
}

func stubCleanRun(t *testing.T, freed int64, calls *int) {
	t.Helper()
	old := opsCleanRun
	opsCleanRun = func(it cleanItem) (int64, int, error) {
		*calls++
		return freed, 0, nil
	}
	oldD := opsCleanRunDetail
	opsCleanRunDetail = func(it cleanItem) (int64, int, []string, error) {
		*calls++
		return freed, 0, nil, nil
	}
	t.Cleanup(func() { opsCleanRun = old; opsCleanRunDetail = oldD })
}


func stubDirSize(t *testing.T) {
	t.Helper()
	old := opsDirSize
	opsDirSize = func(root string, limit time.Duration) (int64, bool, bool) { return 0, true, true }
	t.Cleanup(func() { opsDirSize = old })
}

// cleanIDs: بتعمل قائمة التنظيف وبترجّع خريطة الاسم → المعرّف الصادر.
func cleanIDs(t *testing.T) map[string]string {
	t.Helper()
	stubDirSize(t)
	out := map[string]string{}
	for _, it := range cleanListPayload(time.Now())["items"].([]map[string]any) {
		out[it["name"].(string)] = it["id"].(string)
		_ = it
	}
	return out
}

func idOf(t *testing.T, ids map[string]string, itemID string) string {
	t.Helper()
	for name, id := range ids {
		_ = name
		if id == issueID("clean", itemID) {
			return id
		}
	}
	t.Fatalf("مفيش معرّف صادر للبند %s", itemID)
	return ""
}

// ——— ١) التفاصيل: أرقام وفئات، ومفيش نص حر ———

func TestDetailPayloadHasNoFreeText(t *testing.T) {
	raw := &Raw{}
	raw.Mem = Probe{OK: true, Data: []map[string]any{{"Total": float64(8 * GB), "Free": float64(1 * GB)}}}
	raw.Disks = Probe{OK: true, Data: []map[string]any{{"DeviceID": "C:", "Size": float64(500 * GB), "FreeSpace": float64(20 * GB)}}}
	raw.UptimeSec = 10 * 86400
	raw.Startup = Probe{OK: true, Data: []map[string]any{{"Name": "AnyDesk"}}}
	raw.Temp = Temp{Bytes: 3 * GB, Files: 900}
	rep := &Report{
		Items: []Item{
			{Sev: "high", Cat: "ram", Title: "الذاكرة ممتلئة تقريبًا (91%)", Why: "C:\\Users\\Sobky\\Desktop\\secret.docx وبرنامج AnyDesk"},
			{Sev: "mid", Cat: "disk", Title: "قرص C: شبه ممتلئ", Why: "مسار C:\\Users\\Sobky\\Documents\\taxes.pdf"},
		},
		Missing: []string{"الذاكرة (سبب فيه مسار)"},
	}
	p := detailPayload(raw, rep)
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("مش قادر أشفّر التفاصيل: %v", err)
	}
	s := string(b)
	for _, bad := range []string{"Sobky", "AnyDesk", "secret.docx", "taxes.pdf", "C:\\\\", "Users"} {
		if strings.Contains(s, bad) {
			t.Fatalf("في تفصيلة شخصية في المطلوب على القناة: %q في %s", bad, s)
		}
	}
	if !strings.Contains(s, `"cat":"ram"`) || !strings.Contains(s, `"sev":"high"`) {
		t.Fatalf("الفئات والخطورة مش موجودين: %s", s)
	}
	// المفاتيح مسموحة بالاسم: أي مفتاح زيادة = تسريب محتمل.
	for k := range p {
		switch k {
		case "v", "metrics", "items", "issues", "missing_n", "trim":
		default:
			t.Fatalf("مفتاح غير مسموح في التفاصيل: %q", k)
		}
	}
	for _, it := range p["items"].([]map[string]any) {
		for k := range it {
			switch k {
			case "cat", "sev", "reason", "n":
			default:
				t.Fatalf("مفتاح غير مسموح في بند التفاصيل: %q", k)
			}
		}
		if it["reason"] != detailReason[it["cat"].(string)] {
			t.Fatalf("السبب مش من الجدول الثابت: %v", it)
		}
	}
	// الأرقام المقيسة نفسها لازم تكون موجودة، وإلا التفاصيل مش مفيدة.
	for _, want := range []string{`"mem_used_pct":88`, `"disk_free_pct":4`, `"uptime_h":240`, `"startup_n":1`, `"temp_mb":3072`} {
		if !strings.Contains(s, want) {
			t.Fatalf("رقم ناقص في التفاصيل: %s في %s", want, s)
		}
	}
}

func TestDetailPayloadStaysUnderCap(t *testing.T) {
	rep := &Report{}
	for i := 0; i < 80; i++ {
		rep.Items = append(rep.Items, Item{Sev: "mid", Cat: "cat" + itoa(i), Title: "t", Why: "w"})
	}
	b, _ := json.Marshal(detailPayload(&Raw{}, rep))
	if len(b) > maxDetail {
		t.Fatalf("التفاصيل تعدّت السقف: %d بايت", len(b))
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["trim"] != true {
		t.Fatalf("مفيش علامة قص مع إن الحجم اتقص: %s", string(b))
	}
}

func TestDetailWithoutScanOnRealPath(t *testing.T) {
	rt, priv := withResChannel(t)
	mu.Lock()
	lastRaw, lastRep = nil, nil
	mu.Unlock()
	c := runSigned(t, rt, "detail", "")
	res := openResult(t, priv, c.ID, deviceID(), lastPost(t, rt))
	if res["ok"] == true {
		t.Fatalf("التفاصيل رجعت نجاح من غير فحص: %v", res)
	}
	if s, _ := res["summary"].(string); !strings.Contains(s, "لا يوجد فحص حديث") {
		t.Fatalf("سبب الرفض مش واضح: %v", res)
	}
}

// ——— ٢) التنفيذ: لازم معرّف صادر من قائمة ———

func TestCleanApplyRefusesUnissuedID(t *testing.T) {
	calls := 0
	stubCleanRun(t, 0, &calls)
	stubElevated(t, true)
	issueReset()
	_, err := cleanApply("0123456789", time.Now())
	if err == nil {
		t.Fatal("معرّف مش صادر من قائمة اتنفّذ")
	}
	if !strings.Contains(err.Error(), "غير صادر") {
		t.Fatalf("الرفض لسبب تاني: %v", err)
	}
	if calls != 0 {
		t.Fatalf("التنفيذ اشتغل رغم الرفض: %d مرة", calls)
	}
}

func TestCleanApplyRefusesIDFromAnotherList(t *testing.T) {
	calls := 0
	stubCleanRun(t, 0, &calls)
	stubElevated(t, true)
	// القائمة اللي اتعملت كانت قائمة سرعة (معرّفات بدء تشغيل).
	issueReset()
	sid := issuePut("startup", "HKCU\tFake", "Fake", time.Now())
	if _, err := cleanApply(sid, time.Now()); err == nil {
		t.Fatal("معرّف من قائمة تانية اتنفّذ")
	}
	if calls != 0 {
		t.Fatal("التنفيذ اشتغل رغم الرفض")
	}
}

func TestCleanApplyRefusesIrreversibleItem(t *testing.T) {
	calls := 0
	stubCleanRun(t, 0, &calls)
	stubElevated(t, true)
	ids := cleanIDs(t)
	if _, err := cleanApply(idOf(t, ids, "recycle"), time.Now()); err == nil {
		t.Fatal("بند غير قابل للتراجع اتنفّذ من القناة")
	}
	if _, err := cleanApply(idOf(t, ids, "windowsold"), time.Now()); err == nil {
		t.Fatal("حذف Windows.old اتنفّذ من القناة")
	}
	if calls != 0 {
		t.Fatalf("التنفيذ اشتغل رغم الرفض: %d مرة", calls)
	}
}

func TestCleanApplyRefusesAdminItemWhenNotElevated(t *testing.T) {
	calls := 0
	stubCleanRun(t, 0, &calls)
	stubElevated(t, false)
	ids := cleanIDs(t)
	if _, err := cleanApply(idOf(t, ids, "wintemp"), time.Now()); err == nil {
		t.Fatal("بند محتاج مدير اتنفّذ والبرنامج مش مسؤول")
	}
	if calls != 0 {
		t.Fatal("التنفيذ اشتغل رغم الرفض")
	}
}

func TestCleanApplyRunsOnlyListedItems(t *testing.T) {
	calls := 0
	stubCleanRun(t, 100*MB, &calls)
	stubElevated(t, true)
	ids := cleanIDs(t)
	list := cleanListPayload(time.Now())
	applies := 0
	for _, it := range list["items"].([]map[string]any) {
		if it["applies"] == true {
			applies++
		}
	}
	if applies == 0 {
		t.Fatal("مفيش بنود قابلة للتنفيذ في القائمة")
	}
	sum, err := cleanApply(ids["ملفات مؤقتة (مجلد TEMP الخاص بك)"], time.Now())
	if err != nil {
		t.Fatalf("التنفيذ فشل: %v", err)
	}
	if calls != 1 {
		t.Fatalf("التنفيذ اشتغل %d مرة بدل مرة", calls)
	}
	if sum["changed"] != 1 || sum["freed_mb"] != 100 {
		t.Fatalf("النتيجة مش مطابقة: %v", sum)
	}
	// نفس المعرّف مبيتنفّذش مرتين.
	if _, err := cleanApply(ids["ملفات مؤقتة (مجلد TEMP الخاص بك)"], time.Now()); err == nil {
		t.Fatal("نفس المعرّف اتنفّذ مرتين")
	}
	if calls != 1 {
		t.Fatalf("التنفيذ اشتغل تاني: %d", calls)
	}
}

func TestIssuedExpiresAndIsStable(t *testing.T) {
	issueReset()
	now := time.Now()
	id := issuePut("clean", "usertemp", "ملفات مؤقتة", now)
	if len(id) != 10 {
		t.Fatalf("المعرّف مش ١٠ حروف: %q", id)
	}
	if id != issueID("clean", "usertemp") {
		t.Fatal("المعرّف مش ثابت لنفس البند")
	}
	if id == issueID("startup", "usertemp") {
		t.Fatal("نفس المعرّف لنوعين مختلفين")
	}
	if _, ok := issueGet(id, now.Add(issuedTTL-time.Minute)); !ok {
		t.Fatal("المعرّف لاغي قبل انتهاء صلاحيته")
	}
	if _, ok := issueGet(id, now.Add(issuedTTL+time.Minute)); ok {
		t.Fatal("المعرّف لسه صالح بعد انتهاء صلاحيته")
	}
}

// ——— ٣) برامج بدء التشغيل ———

func TestSpeedListAndApplyToggle(t *testing.T) {
	st := &startupStub{rows: []startupRow{
		{Name: "Fake", State: "on", Hive: "HKCU"},
		{Name: "SystemThing", State: "on", Hive: "HKLM"},
	}}
	st.install(t)
	list, err := speedListPayload(time.Now())
	if err != nil {
		t.Fatalf("قائمة السرعة فشلت: %v", err)
	}
	items := list["items"].([]map[string]any)
	if len(items) != 2 {
		t.Fatalf("عدد البنود غلط: %d", len(items))
	}
	var fakeID string
	for _, it := range items {
		if it["applies"] == true {
			fakeID, _ = it["id"].(string)
		}
		if it["hive"] == "HKLM" && it["applies"] == true {
			t.Fatal("بند في مفتاح النظام اتعرض كقابل للتنفيذ")
		}
	}
	if fakeID == "" {
		t.Fatal("مفيش بند قابل للتنفيذ في القائمة")
	}
	sum, err := speedApply(fakeID, time.Now())
	if err != nil {
		t.Fatalf("تنفيذ الإيقاف فشل: %v", err)
	}
	if len(st.sets) != 1 || st.sets[0] != "off\tFake" {
		t.Fatalf("التعديل مش صح: %v", st.sets)
	}
	if sum["changed"] != 1 || sum["verified"] != 1 {
		t.Fatalf("النتيجة مش مطابقة: %v", sum)
	}
	// ورجوع: القائمة الجديدة بتقول off، فالتنفيذ التالي بيرجّعه on.
	list2, _ := speedListPayload(time.Now())
	for _, it := range list2["items"].([]map[string]any) {
		if it["applies"] == true {
			if it["state"] != "off" || it["action"] != "on" {
				t.Fatalf("الحالة بعد الإيقاف غلط: %v", it)
			}
			sum2, err := speedApply(it["id"].(string), time.Now())
			if err != nil {
				t.Fatalf("تنفيذ الرجوع فشل: %v", err)
			}
			for _, rr := range sum2["items"].([]map[string]any) {
				if _, ok := rr["id"]; !ok {
					t.Fatal("النتيجة من غير معرّف")
				}
			}
		}
	}
	if len(st.sets) != 2 || st.sets[1] != "on\tFake" {
		t.Fatalf("الرجوع مش صح: %v", st.sets)
	}
}

func TestSpeedApplyRefusesSystemHiveAndUnissued(t *testing.T) {
	st := &startupStub{rows: []startupRow{{Name: "SystemThing", State: "on", Hive: "HKLM"}}}
	st.install(t)
	list, _ := speedListPayload(time.Now())
	sysID := list["items"].([]map[string]any)[0]["id"].(string)
	if _, err := speedApply(sysID, time.Now()); err == nil {
		t.Fatal("بند في مفتاح النظام اتنفّذ من القناة")
	}
	if len(st.sets) != 0 {
		t.Fatalf("حصل تعديل رغم الرفض: %v", st.sets)
	}
	if _, err := speedApply("abcdef0123", time.Now()); err == nil {
		t.Fatal("معرّف عشوائي اتنفّذ")
	}
}

func TestStartupNameValidation(t *testing.T) {
	for _, bad := range []string{"", "a\tb", "a\nb", strings.Repeat("x", 121)} {
		if validStartupName(bad) {
			t.Fatalf("اسم غير صالح اتحسب صالح: %q", bad)
		}
	}
	if !validStartupName("OneDrive") {
		t.Fatal("اسم صالح اترفض")
	}
}

// سكريبت التعديل بياخد الاسم من متغيّر بيئة، ومفيش اسم بند جوه النص.
func TestStartupSetScriptTakesNameFromEnv(t *testing.T) {
	s, ok := ps2["startupset"]
	if !ok {
		t.Fatal("سكريبت startupset مش موجود")
	}
	if !strings.Contains(s, "LC_PATH") {
		t.Fatal("السكريبت مش بيقرا الاسم من متغيّر البيئة")
	}
	if !strings.Contains(s, "StartupApproved") {
		t.Fatal("السكريبت مش بيكتب حالة بدء التشغيل")
	}
	// صيغة ثنائية: ٣ = موقوف. الرجوع = مسح القيمة.
	if !strings.Contains(s, "Remove-ItemProperty") {
		t.Fatal("مفيش مسار رجوع في السكريبت")
	}
}

// ——— ٤) على المسار الحقيقي: أمر تنفيذ مش في القائمة = رفض منشور ———

func TestApplyUnlistedRefusedOnRealPath(t *testing.T) {
	rt, priv := withResChannel(t)
	calls := 0
	stubCleanRun(t, 0, &calls)
	stubElevated(t, true)
	issueReset()
	c := runSigned(t, rt, "clean-apply", "0123456789")
	res := openResult(t, priv, c.ID, deviceID(), lastPost(t, rt))
	if res["ok"] == true {
		t.Fatalf("أمر تنفيذ بلا قائمة رجع نجاح: %v", res)
	}
	if s, _ := res["summary"].(string); !strings.Contains(s, "غير صادر") {
		t.Fatalf("سبب الرفض مش واضح: %v", res)
	}
	if calls != 0 {
		t.Fatal("التنفيذ اشتغل رغم الرفض")
	}
}

func TestApplyUnsignedNotRun(t *testing.T) {
	rt, _ := withResChannel(t)
	calls := 0
	stubCleanRun(t, 0, &calls)
	c := &command{
		ID: strings.Repeat("7c", 16), Cmd: "clean-apply", Arg: "0123456789", Dev: deviceID(), Ver: version,
		Issued:  time.Now().UTC().Format(time.RFC3339),
		Expires: time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339),
	}
	rt.mu.Lock()
	rt.body = feed(t, cmdLine(t, c))
	rt.posts = nil
	rt.mu.Unlock()
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة رجّعت خطأ: %v", err)
	}
	if isSeen(c.ID) {
		t.Fatal("أمر تنفيذ غير موقّع اتنفّذ")
	}
	if rt.count() != 0 {
		t.Fatal("اتبعتت نتيجة لأمر غير موقّع")
	}
	if calls != 0 {
		t.Fatal("التنفيذ اشتغل رغم إن الأمر غير موقّع")
	}
}

func TestApplyForgedSignatureNotRun(t *testing.T) {
	rt, _ := withResChannel(t)
	calls := 0
	stubCleanRun(t, 0, &calls)
	stubElevated(t, true)
	ids := cleanIDs(t)
	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("توليد مفتاح غريب: %v", err)
	}
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	c := &command{
		ID: hex.EncodeToString(buf), Cmd: "clean-apply", Arg: ids["ملفات مؤقتة (مجلد TEMP الخاص بك)"],
		Dev: deviceID(), Ver: version,
		Issued:  time.Now().UTC().Format(time.RFC3339),
		Expires: time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339),
	}
	c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(otherPriv, []byte(c.canonical())))
	rt.mu.Lock()
	rt.body = feed(t, cmdLine(t, c))
	rt.posts = nil
	rt.mu.Unlock()
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة رجّعت خطأ: %v", err)
	}
	if isSeen(c.ID) {
		t.Fatal("أمر بتوقيع مزوّر اتنفّذ")
	}
	if rt.count() != 0 {
		t.Fatal("اتبعتت نتيجة لأمر بتوقيع مزوّر")
	}
	if calls != 0 {
		t.Fatal("التنفيذ اشتغل رغم التوقيع المزوّر")
	}
}

// ——— ٥) أمر التحديث الذاتي ———

func stubSelfUpdate(t *testing.T, ver string, err error, calls *int) {
	t.Helper()
	oldUp := opsSelfUpdate
	oldExit := opsExit
	oldDelay := updateExitDelay
	opsSelfUpdate = func(now time.Time) (string, error) {
		*calls++
		return ver, err
	}
	opsExit = func() {}
	updateExitDelay = time.Millisecond
	t.Cleanup(func() { opsSelfUpdate = oldUp; opsExit = oldExit; updateExitDelay = oldDelay })
}

// approveViaPanel: نفس المسار اللي زر الموافقة في اللوحة بيناديه.
func approveViaPanel(t *testing.T, id string) map[string]any {
	t.Helper()
	mux := http.NewServeMux()
	registerChannel(mux)
	hash := pendingHashOf(id)
	body := `{"ID":"` + id + `","Hash":"` + hash + `","Approve":true}`
	r := httptest.NewRequest("POST", "/api/channel/decide", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:5555"
	r.AddCookie(&http.Cookie{Name: "lc", Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func TestUpdateCommandSignedReportsVersion(t *testing.T) {
	rt, priv := withResChannel(t)
	calls := 0
	stubSelfUpdate(t, "1.3.99", nil, &calls)
	c := runSigned(t, rt, "update", "")
	res := openResult(t, priv, c.ID, deviceID(), lastPost(t, rt))
	if calls != 0 {
		t.Fatalf("التحديث اشتغل من غير موافقة على الشاشة (%d مرة)", calls)
	}
	if sm, _ := res["summary"].(string); !strings.Contains(sm, "بانتظار موافقة") {
		t.Fatalf("أمر التحديث مامرّش على مسار الموافقة: %v", res)
	}
	approveViaPanel(t, c.ID)
	if calls != 1 {
		t.Fatalf("التحديث اشتغل %d مرة بعد الموافقة بدل مرة", calls)
	}
	res = openResult(t, priv, c.ID, deviceID(), lastPost(t, rt))
	if res["ok"] != true {
		t.Fatalf("النتيجة مش نجاح: %v", res)
	}
	if s, _ := res["summary"].(string); !strings.Contains(s, "1.3.99") {
		t.Fatalf("الملخص مش فيه النسخة الجديدة: %v", res)
	}
}

func TestUpdateCommandFailureIsReported(t *testing.T) {
	rt, priv := withResChannel(t)
	calls := 0
	stubSelfUpdate(t, "", errors.New("المانيفست ليس أحدث من النسخة التي تعمل"), &calls)
	c := runSigned(t, rt, "update", "")
	approveViaPanel(t, c.ID)
	res := openResult(t, priv, c.ID, deviceID(), lastPost(t, rt))
	if res["ok"] == true {
		t.Fatalf("فشل التحديث اتنشر كنجاح: %v", res)
	}
	if s, _ := res["summary"].(string); !strings.Contains(s, "ليس أحدث") {
		t.Fatalf("سبب الفشل مش منشور: %v", res)
	}
}

func TestUpdateCommandForgedNotRun(t *testing.T) {
	rt, _ := withResChannel(t)
	calls := 0
	stubSelfUpdate(t, "1.3.99", nil, &calls)
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	c := &command{
		ID: hex.EncodeToString(buf), Cmd: "update", Dev: deviceID(), Ver: version,
		Issued:  time.Now().UTC().Format(time.RFC3339),
		Expires: time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339),
	}
	c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(otherPriv, []byte(c.canonical())))
	rt.mu.Lock()
	rt.body = feed(t, cmdLine(t, c))
	rt.posts = nil
	rt.mu.Unlock()
	if err := pollChannelOnce(time.Now()); err != nil {
		t.Fatalf("الدورة رجّعت خطأ: %v", err)
	}
	if calls != 0 {
		t.Fatal("تحديث بأمر مزوّر اتنفّذ")
	}
	if rt.count() != 0 {
		t.Fatal("اتبعتت نتيجة لأمر مزوّر")
	}
}

func TestCleanApplyEndToEndThroughChannel(t *testing.T) {
	rt, priv := withResChannel(t)
	calls := 0
	stubCleanRun(t, 250*MB, &calls)
	stubElevated(t, true)
	ids := cleanIDs(t)
	c := runSigned(t, rt, "clean-apply", ids["ملفات مؤقتة (مجلد TEMP الخاص بك)"]+","+ids["ملفات مؤقتة لويندوز (Windows\\Temp)"])
	if calls != 0 {
		t.Fatalf("التنظيف اشتغل من غير موافقة على الشاشة (%d مرة)", calls)
	}
	approveViaPanel(t, c.ID)
	res := openResult(t, priv, c.ID, deviceID(), lastPost(t, rt))
	if res["ok"] != true {
		t.Fatalf("التنفيذ رجع فشل بعد الموافقة: %v", res)
	}
	if calls != 2 {
		t.Fatalf("التنفيذ اشتغل %d مرة بدل مرتين", calls)
	}
	if s, _ := res["summary"].(string); !strings.Contains(s, "تحرّر") {
		t.Fatalf("الملخص مش فيه النتيجة: %v", res)
	}
}
