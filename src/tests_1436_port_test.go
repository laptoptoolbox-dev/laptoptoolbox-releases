package main

import (
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 1) قراءة netstat: البورت المطلوب بس، وحالة LISTENING بس.
func TestParseNetstatPID(t *testing.T) {
	out := `  Proto  Local Address          Foreign Address        State           PID
  TCP    127.0.0.1:8099         0.0.0.0:0              LISTENING       13656
  TCP    127.0.0.1:8100         0.0.0.0:0              LISTENING       999
  TCP    127.0.0.1:8099         127.0.0.1:50505        ESTABLISHED     777
  TCP    0.0.0.0:8099           0.0.0.0:0              LISTENING       13656
`
	if got := parseNetstatPID(out, 8099); got != 13656 {
		t.Fatalf("pid للبورت 8099 = %d، المتوقع 13656", got)
	}
	if got := parseNetstatPID(out, 8100); got != 999 {
		t.Fatalf("pid للبورت 8100 = %d، المتوقع 999", got)
	}
	if got := parseNetstatPID(out, 8200); got != 0 {
		t.Fatalf("بورت مش موجود رجّع %d بدل صفر", got)
	}
	// اتصال مش listening على نفس البورت مايتحسبش.
	onlyEst := "  TCP    127.0.0.1:8099         127.0.0.1:50505        ESTABLISHED     777\n"
	if got := parseNetstatPID(onlyEst, 8099); got != 0 {
		t.Fatalf("اتصال established اتحسب كإنه ماسك البورت: %d", got)
	}
}

// 2) قراءة اسم العملية من tasklist CSV.
func TestParseTasklistImage(t *testing.T) {
	out := `"LaptopToolbox.exe","13656","Console","1","12,345 K"
`
	if got := parseTasklistImage(out); got != "LaptopToolbox.exe" {
		t.Fatalf("اسم العملية %q", got)
	}
	if got := parseTasklistImage("INFO: No tasks are running which match the specified criteria.\n"); got != "" {
		t.Fatalf("مخرج فاضي رجّع %q", got)
	}
}

// 3) القرار: بنقتل بس لما اللي ماسك البورت يبقى نسخة من نفس البرنامج.
func TestHolderIsOursDecision(t *testing.T) {
	me := selfImageName()
	if me == "" {
		t.Skip("مش عارف اسم الملف التنفيذي")
	}
	if !holderIsOurs(me) {
		t.Fatal("اسمنا نفسه اتحسب مش بتاعنا")
	}
	if holderIsOurs("chrome.exe") {
		t.Fatal("برنامج تاني اتحسب بتاعنا — كده نقتل عملية مش بتاعتنا")
	}
	if holderIsOurs("") {
		t.Fatal("اسم فاضي اتحسب بتاعنا")
	}
}

// 4) الاستيلاء على البورت: برنامج تاني = بنسيبه، وإحنا = بنقفله ونستنى.
func TestTakeOverPortFromOursBehaviour(t *testing.T) {
	// اللي ماسك مش بتاعنا: بنرجع true (يعني «مش مشكلتنا») من غير أي قتل.
	oldHolder := portHolderFn
	defer func() { portHolderFn = oldHolder }()

	portHolderFn = func(int) (int, string) { return 4242, "chrome.exe" }
	killed := 0
	if !takeOverPortFromOurs(8099, func(int) error { killed++; return nil }, func(int) bool { return false }) {
		t.Fatal("برنامج تاني منعناش من إننا نكمل على بورت تاني")
	}
	if killed != 0 {
		t.Fatal("قتلنا عملية مش بتاعتنا")
	}

	// اللي ماسك نسختنا: بنقفلها، والبورت بيتحرر.
	portHolderFn = func(int) (int, string) { return 4242, selfImageName() }
	killed = 0
	ok := takeOverPortFromOurs(8099, func(int) error { killed++; return nil }, func(int) bool { return true })
	if !ok || killed != 1 {
		t.Fatalf("الاستيلاء على نسختنا فشل: ok=%v killed=%d", ok, killed)
	}

	// وممنوع نقتل نفسنا.
	portHolderFn = func(int) (int, string) { return os.Getpid(), selfImageName() }
	killed = 0
	if takeOverPortFromOurs(8099, func(int) error { killed++; return nil }, func(int) bool { return false }) {
		t.Fatal("ادّعى إنه حرر بورت ماسكه هو نفسه")
	}
	if killed != 0 {
		t.Fatal("حاول يقتل نفسه")
	}
}

// 5) السيناريو الكامل: البورت المفضّل ماسكاه نسختنا اللي مش بترد → البرنامج
// بيفتح على البورت المفضّل بعد ما يقفلها. ولو ماسكه برنامج تاني → بيفتح على
// بورت تاني واللوحة بترد.
func TestBindPanelTakesOverOwnHolder(t *testing.T) {
	port := freePort(t)
	holder, _, err := bindLocal(port)
	if err != nil {
		t.Fatalf("مش قادر أمسك البورت: %v", err)
	}

	oldHolder := portHolderFn
	oldKill := killPIDFn
	defer func() { portHolderFn, killPIDFn = oldHolder, oldKill }()

	// اللي ماسكه «نسختنا»: القتل بيقفل المستمع الحقيقي.
	portHolderFn = func(int) (int, string) { return 4242, selfImageName() }
	killPIDFn = func(int) error { holder.Close(); return nil }

	ln, got, err := bindPanel(port, false)
	if err != nil {
		t.Fatalf("فشل الحجز بعد الاستيلاء: %v", err)
	}
	defer ln.Close()
	if got != port {
		t.Fatalf("بعد استيلاء ناجح على نسختنا، البورت %d مش %d", got, port)
	}
}

// 6) ولو ماسكه برنامج تاني: بناخد بورت تاني، واللوحة بترد عليه.
func TestBindPanelLeavesOtherProgramAlone(t *testing.T) {
	port := freePort(t)
	holder, _, err := bindLocal(port)
	if err != nil {
		t.Fatalf("مش قادر أمسك البورت: %v", err)
	}
	defer holder.Close()

	oldHolder := portHolderFn
	defer func() { portHolderFn = oldHolder }()
	portHolderFn = func(int) (int, string) { return 4242, "chrome.exe" }

	ln, got, err := bindPanel(port, false)
	if err != nil {
		t.Fatalf("وقف بدل ما ياخد بورت فاضي: %v", err)
	}
	defer ln.Close()
	if got == port {
		t.Fatal("خد البورت بتاع برنامج تاني")
	}
	if !portAnswers(got) {
		t.Fatalf("البورت البديل %d مش بيرد", got)
	}
	_ = strconv.Itoa(got)
}

// 7) أمر panel على القناة بيفتح على البورت الفعلي، مش 8099.
func TestPanelCommandUsesActualPort(t *testing.T) {
	oldOpen := openPanel
	oldPort := panelPort
	defer func() { openPanel = oldOpen; panelPort = oldPort }()

	var gotURL string
	openPanel = func(u string) bool { gotURL = u; return true }
	panelPort = 8123

	sum, err := runCommand(&command{Cmd: "panel"})
	if err != nil {
		t.Fatalf("أمر panel فشل: %v", err)
	}
	if opened, _ := sum["opened"].(bool); !opened {
		t.Fatalf("panel مردش opened: %v", sum)
	}
	if !strings.Contains(gotURL, "127.0.0.1:8123") {
		t.Fatalf("الرابط مش على البورت الفعلي: %q", gotURL)
	}
	if strings.Contains(gotURL, "8099") {
		t.Fatalf("الرابط لسه على 8099 الثابت: %q", gotURL)
	}
	if p := sum["port"]; p != 8123 {
		t.Fatalf("الرد بيرجّع بورت %v مش 8123", p)
	}
}

// 8) السيناريو كامل على مستوى البورت: البورت المفضّل واخده برنامج تاني →
// البرنامج بياخد بورت تاني → اللوحة بترد عليه فعلًا.
func TestPanelServesOnFallbackPort(t *testing.T) {
	port := freePort(t)
	holder, _, err := bindLocal(port)
	if err != nil {
		t.Fatalf("مش قادر أمسك البورت: %v", err)
	}
	defer holder.Close()

	oldHolder := portHolderFn
	defer func() { portHolderFn = oldHolder }()
	portHolderFn = func(int) (int, string) { return 4242, "chrome.exe" }

	ln, got, err := bindPanel(port, false)
	if err != nil {
		t.Fatalf("البرنامج وقف بدل ما يفتح على بورت تاني: %v", err)
	}
	defer ln.Close()
	if got == port {
		t.Fatal("خد البورت بتاع برنامج تاني")
	}

	oldToken := token
	token = "tkn1436"
	defer func() { token = oldToken }()
	mux := newMux(got)
	go http.Serve(ln, recoverer(secHeaders(mux)))

	cl := &http.Client{Timeout: 3 * time.Second}
	var lastErr error
	for i := 0; i < 20; i++ {
		req, _ := http.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(got)+"/", nil)
		req.AddCookie(&http.Cookie{Name: "lc", Value: token})
		resp, err := cl.Do(req)
		if err == nil {
			code := resp.StatusCode
			resp.Body.Close()
			if code == http.StatusOK {
				return
			}
			lastErr = fmt.Errorf("رد %d", code)
		} else {
			lastErr = err
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("اللوحة مش بترد على البورت البديل %d: %v", got, lastErr)
}
