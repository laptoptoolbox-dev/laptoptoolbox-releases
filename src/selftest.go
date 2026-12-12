package main

// 1.4.21: فحص ذاتي على جهاز المستخدم. زرار واحد بيجري فحوص سريعة على
// المسارات الحساسة، وكل فحص بيرجّع pass/fail وسبب. النتيجة بتظهر سطر واحد
// في الشات، وبتتكتب في السجل بصيغة يقراها أنيس من القناة.
// الفحص ده مابيغيّرش أي حاجة على الجهاز: قراءة وكتابة ملف واحد في مجلد البيانات.

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// readEmbeddedUI: ملف واجهة من اللي مدمج في البناء نفسه.
func readEmbeddedUI(name string) ([]byte, error) {
	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		return nil, err
	}
	return fs.ReadFile(sub, name)
}

// lastSelftestLine: آخر سطر فحص ذاتي، عشان أمر القناة يقراه من غير جهاز المستخدم.
var (
	lastSelftestMu   sync.Mutex
	lastSelftestLine string
	lastSelftestAt   string
)

func setLastSelftest(res *selfResult) {
	at := time.Now().UTC().Format(time.RFC3339)
	lastSelftestMu.Lock()
	lastSelftestLine = res.Log
	lastSelftestAt = at
	lastSelftestMu.Unlock()
	// 1.4.23: النتيجة بتتحفظ على القرص، عشان تفضل بعد أي إعادة تشغيل
	// وأمر القناة يقراها من غير ما الجهاز يعمل فحص جديد.
	saveSelftestState(res.Log, at)
}

// selftestStatePath: ملف صغير في مجلد البيانات.
func selftestStatePath() string { return filepath.Join(dataDirPath(), "selftest.json") }

func saveSelftestState(line, at string) {
	b, err := json.Marshal(map[string]string{"line": line, "at": at})
	if err != nil {
		return
	}
	os.WriteFile(selftestStatePath(), b, 0o600)
}

// loadSelftestState: بيتنادى عند الإقلاع قبل أي شيء يقرا النتيجة.
func loadSelftestState() {
	b, err := os.ReadFile(selftestStatePath())
	if err != nil {
		return
	}
	var m map[string]string
	if json.Unmarshal(b, &m) != nil {
		return
	}
	lastSelftestMu.Lock()
	lastSelftestLine = m["line"]
	lastSelftestAt = m["at"]
	lastSelftestMu.Unlock()
}

func getLastSelftest() (string, string) {
	lastSelftestMu.Lock()
	defer lastSelftestMu.Unlock()
	return lastSelftestLine, lastSelftestAt
}

type selfCheck struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Why  string `json:"why,omitempty"`
}

type selfResult struct {
	Total  int         `json:"total"`
	Passed int         `json:"passed"`
	Items  []selfCheck `json:"items"`
	Line   string      `json:"line"` // سطر واحد جاهز للعرض
	Log    string      `json:"log"`  // سطر واحد جاهز للسجل/القناة
}

func (r *selfResult) add(id, name string, ok bool, why string) {
	if !ok && why == "" {
		why = "سبب غير معروف"
	}
	r.Items = append(r.Items, selfCheck{ID: id, Name: name, OK: ok, Why: why})
	r.Total++
	if ok {
		r.Passed++
	}
}

// uiFileList: كل ملفات الواجهة اللي بتتفحص (جافاسكريبت وصفحات).
func uiFileList() ([]string, error) {
	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		return nil, err
	}
	ents, err := fs.ReadDir(sub, ".")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if strings.HasSuffix(n, ".js") || strings.HasSuffix(n, ".html") {
			out = append(out, n)
		}
	}
	return out, nil
}

// selftestUIPaths: نفس القاعدة اللي في اختبارات الواجهة، بس بتشتغل على الجهاز.
func selftestChatChips(html string) (int, string) {
	i := strings.Index(html, `id="chatopts"`)
	if i < 0 {
		return 0, "مفيش صف أوامر في الشات"
	}
	j := strings.Index(html[i:], "</div>")
	if j < 0 {
		return 0, "صف الأوامر مش مقفول"
	}
	block := html[i : i+j]
	re := regexp.MustCompile(`<button[^>]*class="opt"[^>]*>`)
	btns := re.FindAllString(block, -1)
	if len(btns) == 0 {
		return 0, "مفيش أي زرار في صف الأوامر"
	}
	return len(btns), ""
}

func runSelfTest(now time.Time) *selfResult {
	r := &selfResult{}

	// ١) ملفات الواجهة موجودة ومقروءة
	idx, err := indexWithVersion()
	if err != nil {
		r.add("ui-files", "ملفات الواجهة", false, "مش قادر أقرا الصفحة: "+err.Error())
	} else {
		r.add("ui-files", "ملفات الواجهة", true, "")
	}

	// ٢) رقم الإصدار محقون في الصفحة (مش مكان فاضي)
	if len(idx) > 0 {
		ok := !strings.Contains(string(idx), "{{VER}}") && strings.Contains(string(idx), version)
		r.add("ui-version", "رقم الإصدار في الصفحة", ok, "الصفحة مش فيها إصدار البناء "+version)
	}

	// ٣) أزرار الشات موجودة
	if len(idx) > 0 {
		n, why := selftestChatChips(string(idx))
		r.add("ui-chips", "أزرار الشات", n >= 13, fmt.Sprintf("%d زرار فقط (%s)", n, why))
	}

	// ٤) مفيش دايالوجات متصفح في أي ملف واجهة
	bad := ""
	files, _ := uiFileList()
	for _, f := range files {
		b, err := readEmbeddedUI(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			c := strings.TrimSpace(line)
			if strings.HasPrefix(c, "//") || strings.HasPrefix(c, "*") {
				continue
			}
			if (strings.Contains(c, "confirm(") || strings.Contains(c, "alert(") || strings.Contains(c, "prompt(")) &&
				!strings.Contains(c, "armedConfirm(") {
				bad = f
				break
			}
		}
		if bad != "" {
			break
		}
	}
	r.add("ui-dialogs", "مفيش دايالوجات متصفح", bad == "", "فيه دايالوج في "+bad)

	// ٥) مجلد البيانات قابل للكتابة
	probe := filepath.Join(dataDirPath(), "selftest.tmp")
	werr := os.WriteFile(probe, []byte("ok"), 0o600)
	if werr == nil {
		os.Remove(probe)
	}
	r.add("data-dir", "مجلد البيانات", werr == nil, "مش قادر أكتب في مجلد البيانات: "+errWhy(werr))

	// ٦) الإعدادات مقروءة (مش تالفة)
	r.add("config", "الإعدادات", cfgBrokenWhy == "", cfgBrokenWhy)

	// ٧) عنوان التحديث مدمج في البناء
	r.add("update-url", "عنوان التحديث", strings.HasPrefix(defaultUpdateManifest, "https://"),
		"البناء مفيهوش عنوان تحديث")

	// ٨) القناة عندها رمز موضوع
	topic := chanTopic()
	r.add("channel-topic", "رمز القناة", topic != "", "مفيش رمز موضوع للقناة")

	// ٩) سقف عمر الأمر معقول
	r.add("cmd-age", "عمر الأمر", cmdMaxAge >= 30*time.Minute,
		fmt.Sprintf("سقف عمر الأمر %d دقيقة", int(cmdMaxAge.Minutes())))

	// ١٠) السجل قابل للكتابة (بنكتب سطر الفحص نفسه)
	logEv("selftest-probe", map[string]any{"t": now.Format(time.RFC3339)})
	_, statErr := os.Stat(filepath.Join(dataDirPath(), "app.log"))
	r.add("log-write", "السجل", statErr == nil, "مفيش ملف سجل بعد الكتابة")

	// ١١) مسار تنزيل النسخة موجود (دالة مايكروسوفت مربوطة)
	r.add("iso-path", "مسار تنزيل ويندوز", msWin10Edition != "" && msWin11Edition != "", "معرّفات نسخ ويندوز مش مضبوطة")


	// السطرين النهائيين
	var fails []string
	for _, it := range r.Items {
		if !it.OK {
			fails = append(fails, it.Name)
		}
	}
	if len(fails) == 0 {
		r.Line = fmt.Sprintf("فحص ذاتي: %d/%d — كله تمام", r.Passed, r.Total)
		r.Log = fmt.Sprintf("selftest: %d/%d ok", r.Passed, r.Total)
	} else {
		r.Line = fmt.Sprintf("فحص ذاتي: %d/%d — فشل: %s", r.Passed, r.Total, strings.Join(fails, "، "))
		ids := make([]string, 0, len(fails))
		for _, it := range r.Items {
			if !it.OK {
				ids = append(ids, it.ID)
			}
		}
		r.Log = fmt.Sprintf("selftest: %d/%d fail:%s", r.Passed, r.Total, strings.Join(ids, ","))
	}
	return r
}

// selftestOnBoot: بعد أي نسخة جديدة، فحص ذاتي تلقائي مرة واحدة، ونتيجته في السجل.
func selftestOnBoot() {
	if appCfg.LastSelftestVer == version {
		return
	}
	res := runSelfTest(time.Now())
	// 1.4.23: الفحص التلقائي لازم كمان يخلي النتيجة متاحة للقناة — قبل كده
	// كان بيسجل في السجل بس، فأمر selftest كان بيرد «لسه ماعملش فحص».
	setLastSelftest(res)
	logEv("selftest", map[string]any{"line": res.Log, "passed": res.Passed, "total": res.Total, "auto": true})
	cfgMu.Lock()
	appCfg.LastSelftestVer = version
	cfgMu.Unlock()
	saveConfig()
}

// registerSelfTest: مسار واحد بيرجّع نتيجة الفحص.
func registerSelfTest(mux *http.ServeMux) {
	mux.HandleFunc("/api/selftest", guard(func(w http.ResponseWriter, r *http.Request) {
		res := runSelfTest(time.Now())
		setLastSelftest(res)
		logEv("selftest", map[string]any{"line": res.Log, "passed": res.Passed, "total": res.Total})
		js(w, res)
	}))
}
