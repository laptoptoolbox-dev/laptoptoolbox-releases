package main

// 1.4.75: العيبين اللي الـQA كشفهم في 1.4.74 + قرارين الترخيص والـExecutionPolicy.
// كل اختبار هنا بيفشل على كود 1.4.74.

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

// عيب ١-أ: SSU مش مقاس. ممنوع «جاهز للتسطيب» وممنوع 100%.
func TestNextStepNoInstallWithoutSSUReading(t *testing.T) {
	s := decideNextStep(nextStepInput{
		SpaceMeasure: true, FreeBytes: 40 << 30, NeededBytes: 25 << 30,
	})
	if s.ID == "install" || s.Percent == 100 {
		t.Fatalf("من غير قراءة SSU ممنوع install/100: %q %d", s.ID, s.Percent)
	}
	if !strings.Contains(s.Title, "نسخة التحديث") {
		t.Fatalf("لازم يقول محتاج قراءة نسخة التحديث: %q", s.Title)
	}
	if s.Why == "" {
		t.Fatal("لازم يشرح السبب")
	}
}

// عيب ١-ب: قراءة موجودة بس الرقم المطلوب مش معروف — برضه ممنوع 100%.
func TestNextStepNoInstallWithoutRequiredVersion(t *testing.T) {
	s := decideNextStep(nextStepInput{
		SSUMeasured: true, SSUVersion: "10.0.19045.7000", SSURequired: "",
		SpaceMeasure: true, FreeBytes: 40 << 30, NeededBytes: 25 << 30,
	})
	if s.ID == "install" || s.Percent == 100 {
		t.Fatalf("من غير رقم مطلوب ممنوع install/100: %q %d", s.ID, s.Percent)
	}
	if s.ID != "ssu-read" {
		t.Fatalf("لازم ssu-read، طلع %q", s.ID)
	}
}

// الحالة السليمة تفضل شغالة: مقاس + مطلوب + كفاية ⇒ install 100.
func TestNextStepInstallOnlyWithFullEvidence(t *testing.T) {
	s := decideNextStep(nextStepInput{
		SSUMeasured: true, SSUVersion: "10.0.19045.7000", SSURequired: "19044.6088",
		SpaceMeasure: true, FreeBytes: 40 << 30, NeededBytes: 25 << 30,
	})
	if s.ID != "install" || s.Percent != 100 {
		t.Fatalf("لازم install 100، طلع %q %d", s.ID, s.Percent)
	}
	if !strings.Contains(s.Why, "19044.6088") {
		t.Fatalf("السبب لازم يحمل الرقم المطلوب: %q", s.Why)
	}
}

// عيب ٢: كود 3 أو فشل وسط ناجحين = نجاح جزئي بأعداد مقروءة، مش نجاح كامل.
func TestWUInstallPartialIsNotSuccess(t *testing.T) {
	o, ok := parseWUInstall(`{"ok":false,"code":3,"partial":true,"installed":2,"failed":1,"failedTitles":["KB1 [4]"],"eulaNeeded":0,"skipped":0,"reboot":false}`)
	if !ok {
		t.Fatal("الرد اتفكّ غلط")
	}
	if o.OK || !o.Partial {
		t.Fatalf("كود 3 لازم جزئي مش نجاح: ok=%v partial=%v", o.OK, o.Partial)
	}
	if o.Installed != 2 || o.Failed != 1 {
		t.Fatalf("الأعداد غلط: %d/%d", o.Installed, o.Failed)
	}
	txt := wuInstallText(o)
	if !strings.Contains(txt, "نجح جزئي") || !strings.Contains(txt, "2") || !strings.Contains(txt, "1") {
		t.Fatalf("الشرح لازم يقول جزئي بالأعداد: %q", txt)
	}
}

// رد قديم/غشيم بيقول نجاح كامل ومعاه فشل: مايتقبلش كنجاح.
func TestWUInstallZeroFailuresOnlyIsSuccess(t *testing.T) {
	o, ok := parseWUInstall(`{"ok":true,"code":2,"installed":3,"failed":0,"skipped":0}`)
	if !ok || !o.OK || o.Partial {
		t.Fatalf("نجاح كامل لازم يفضل نجاح: %+v", o)
	}
	if !strings.Contains(wuInstallText(o), "3") {
		t.Fatalf("الشرح لازم يقول 3: %q", wuInstallText(o))
	}
	// نفس الرد بس فيه فشل واحد: ممنوع يتقال عليه نجاح.
	o2, _ := parseWUInstall(`{"ok":true,"code":2,"installed":2,"failed":1}`)
	if o2.OK {
		t.Fatal("فشل وسط ناجحين مايتقالش عليه نجاح كامل")
	}
}

// السكربت لازم يعدّ نتائج كل تحديث، وممنوع يعتبر عدد القائمة عدد المثبت.
func TestWUInstallScriptCountsPerUpdate(t *testing.T) {
	sc := wuInstallScriptFor(true)
	if !strings.Contains(sc, "GetUpdateResult") {
		t.Fatal("السكربت مش بيقرا نتيجة كل تحديث")
	}
	if strings.Contains(sc, "installed = $coll.Count") {
		t.Fatal("عدد القائمة مش عدد المثبت")
	}
	if !strings.Contains(sc, "$okN") || !strings.Contains(sc, "$failN") {
		t.Fatal("مفيش عدّاد نجاح/فشل")
	}
}

// قرار (أ): الترخيص مابيتقبلش من نفسه.
func TestWUInstallEulaNeedsConsent(t *testing.T) {
	no := wuInstallScriptFor(false)
	if strings.Contains(no, "AcceptEula") {
		t.Fatal("من غير موافقة المستخدم ممنوع قبول الترخيص")
	}
	if !strings.Contains(no, "$skipped++") || !strings.Contains(no, "$eulaNeeded++") {
		t.Fatal("لازم يعدّ اللي محتاج ترخيص ويسيبه")
	}
	yes := wuInstallScriptFor(true)
	if !strings.Contains(yes, "AcceptEula") {
		t.Fatal("لما المستخدم يوافق لازم يقبل الترخيص")
	}
	if !strings.Contains(wuStateScript, "EulaAccepted") || !strings.Contains(wuStateScript, "eula = $e") {
		t.Fatal("القراءة لازم تقول كام تحديث محتاج ترخيص قبل أي تثبيت")
	}
}

// قرار (ب): مفيش التفاف على سياسة التنفيذ.
func TestWUNoExecutionPolicyBypass(t *testing.T) {
	b, err := os.ReadFile("wu_1474.go")
	if err != nil {
		t.Fatalf("مش قادر أقرا الملف: %v", err)
	}
	src := string(b)
	if strings.Contains(src, `"-ExecutionPolicy"`) {
		t.Fatal("مفيش داعي لـ-ExecutionPolicy مع -Command")
	}
	if !strings.Contains(src, `"-Command"`) {
		t.Fatal("السكربت لازم يتنفّذ بـ-Command")
	}
}

// المسار بيرد بالحقول اللي الواجهة بتقراها، ومابيبدأش تثبيت من غير تأكيد.
func TestWUInstallRouteFieldsAndConfirm(t *testing.T) {
	mux := http.NewServeMux()
	registerWindowsUpdate(mux)
	code, body := postGuarded(t, mux, "/api/windows-update/install?confirm=1")
	if code != 200 {
		t.Fatalf("بتأكيد لازم 200، رد %d: %s", code, body)
	}
	for _, k := range []string{`"partial"`, `"installed"`, `"failed"`, `"eulaNeeded"`, `"skipped"`, `"why"`} {
		if !strings.Contains(string(body), k) {
			t.Fatalf("الرد ناقص %s: %s", k, body)
		}
	}
	if code, _ := postGuarded(t, mux, "/api/windows-update/install"); code != 400 {
		t.Fatalf("من غير تأكيد لازم 400، رد %d", code)
	}
}

func TestWUUIEulaVisibleAndPartialShown(t *testing.T) {
	extra := readUIFile(t, "extra.js")
	if !strings.Contains(extra, "ترخيص مايكروسوفت") {
		t.Fatal("الترخيص مش بيبان للمستخدم في التأكيد")
	}
	if !strings.Contains(extra, "&eula=1") {
		t.Fatal("الموافقة مش بتتبعت")
	}
	if !strings.Contains(extra, "نجح جزئي") {
		t.Fatal("الواجهة مش بتفرّق بين نجاح كامل وجزئي")
	}
}
