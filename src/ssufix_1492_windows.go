//go:build windows

package main

// 1.4.92: التنفيذ الحقيقي لمسارات الإصلاح الذاتي على ويندوز.
//   - البحث في كتالوج مايكروسوفت باسم المنتج نفسه (يُقرأ من الريجستري).
//   - التنزيل من نطاق windowsupdate.com الرسمي فقط.
//   - الفحص: حجم الكتالوج + بصمته (SHA-1) + بصمة SHA-256 تُسجَّل + شكل MSU +
//     توقيع مايكروسوفت على الملف الذي سيُثبَّت.
//   - التثبيت والإزالة بـdism وبـ/norestart، بلا إعادة تشغيل تلقائية.

import (
	"encoding/json"
	"io"
	"net/http"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func init() { ssuPhraseFn = ssuPhraseWindows }

// ssuPhraseWindows: عبارة المنتج كما يكتبها الكتالوج. اسم المنتج يُقرأ من
// الريجستري، لأن السيرفر وويندوز 11 قد يتشاركان رقم البناء نفسه.
func ssuPhraseWindows(build int) (string, bool) {
	name := strings.ToLower(regValue("ProductName"))
	if strings.Contains(name, "server") {
		switch build {
		case 26100:
			return "Windows Server 2025", true
		case 20348:
			return "Windows Server 2022", true
		case 17763:
			return "Windows Server 2019", true
		}
	}
	return ssuPhraseForBuild(build)
}

// lcuDialogPage: صفحة التنزيل الكاملة من الكتالوج (رابط + بصمة + اسم ملف).
func lcuDialogPage(updateID string) (string, error) {
	body := `updateIDs=[{"size":0,"languages":"","uidInfo":"` + updateID + `","updateID":"` + updateID +
		`"}]&updateIDsBlockedForImport=&wsusApiPresent=&contentImport=&sku=&serverName=&ssl=&portNumber=&version=`
	req, err := http.NewRequest("POST", lcuCatalogBase+"/DownloadDialog.aspx", strings.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", lcuUA)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := lcuHTTPClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", errors.New("رد الكتالوج بحالة " + itoa(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ssuPendingSSUKB: رقم KB لتحديث Servicing Stack المعلّق على الجهاز، من وكيل
// Windows Update نفسه — أي من مايكروسوفت مباشرة، لا من تخمين.
func ssuPendingSSUKB() (string, error) {
	script := `$ErrorActionPreference='Stop'
try {
  $s = New-Object -ComObject Microsoft.Update.Session
  $r = $s.CreateUpdateSearcher().Search("IsInstalled=0 and Type='Software'")
  $out = @()
  for ($i=0; $i -lt $r.Updates.Count; $i++) {
    $u = $r.Updates.Item($i)
    if ($u.Title -match 'Servicing Stack') { $out += ($u.KBArticleIDs -join ',') }
  }
  'KB=' + ($out -join ';')
} catch { 'ERR:' + $_.Exception.Message }`
	out, code := runPSRaw(script, 3*time.Minute)
	out = strings.TrimSpace(out)
	if strings.HasPrefix(out, "ERR:") {
		return "", errors.New("تعذّر سؤال Windows Update: " + lastN(out, 200))
	}
	i := strings.Index(out, "KB=")
	if i < 0 {
		return "", errors.New("رد غير مفهوم من Windows Update (كود " + itoa(code) + ")")
	}
	list := strings.TrimSpace(out[i+3:])
	if list == "" {
		return "", nil
	}
	for _, kb := range strings.Split(list, ";") {
		for _, one := range strings.Split(kb, ",") {
			one = strings.TrimSpace(one)
			if one != "" {
				return one, nil
			}
		}
	}
	return "", nil
}

// ssuResolveByKB: حزمة SSU رسمية برقم الـKB من الكتالوج.
func ssuResolveByKB(kb string) (ssuArtifact, error) {
	page, err := lcuGet(lcuCatalogBase + "/Search.aspx?q=" + url.QueryEscape("KB"+kb))
	if err != nil {
		return ssuArtifact{}, errors.New("تعذّر فتح صفحة الكتالوج: " + err.Error())
	}
	rows := parseSSUCatalogRows(page)
	var best catalogRow
	for _, r := range rows {
		t := ssuNormTitle(r.Title)
		if !strings.Contains(t, "servicing stack") || !strings.Contains(t, "kb"+strings.ToLower(kb)) {
			continue
		}
		if !strings.Contains(t, "x64-based") {
			continue
		}
		best = r
		break
	}
	if best.UpdateID == "" {
		return ssuArtifact{}, errors.New("الكتالوج لا يعرض حزمة SSU للرقم KB" + kb + " لهذه المعمارية")
	}
	dlg, err := lcuDialogPage(best.UpdateID)
	if err != nil {
		return ssuArtifact{}, errors.New("تعذّرت قراءة صفحة التنزيل من الكتالوج: " + err.Error())
	}
	dl, digest, name := parseSSUDialog(dlg)
	if err := checkMsuURL(dl, kb); err != nil {
		return ssuArtifact{}, err
	}
	return ssuArtifact{KB: kb, UpdateID: best.UpdateID, Title: best.Title, URL: dl,
		FileName: name, CatalogSHA1: digest, CatalogSize: best.Size}, nil
}

// ssuResolveWindows: أي حزمة SSU رسمية تُنزَّل؟
//  ١. رقم الـKB من Windows Update نفسه (المصدر الذي يعرف ما ينقص الجهاز).
//  ٢. إن لم يكن هناك تحديث معلّق: لا شيء يُنزَّل، ويُقال ذلك صراحةً — لا تثبيت
//     تحديث نظام لا حاجة له.
func ssuResolveWindows(build int, phrase string) (ssuArtifact, error) {
	kb, err := ssuPendingSSUKB()
	if err != nil {
		return ssuArtifact{}, err
	}
	if kb == "" {
		return ssuArtifact{}, errors.New("لا يوجد تحديث Servicing Stack معلّق على هذا الجهاز حسب Windows Update، فلا شيء يُنزَّل")
	}
	return ssuResolveByKB(kb)
}

// ssuSigCheck: توقيع الملف — الحالة والجهة الموقّعة.
func ssuSigCheck(path string) (bool, string, error) {
	ps := `$s=Get-AuthenticodeSignature -FilePath '` + path + `';` +
		`if($s -eq $null){[pscustomobject]@{status='none';subject=''}|ConvertTo-Json -Compress}` +
		`else{[pscustomobject]@{status=[string]$s.Status;subject=[string]$s.SignerCertificate.Subject}|ConvertTo-Json -Compress}`
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", psUTF8+ps)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return false, "", errors.New("تعذّرت قراءة توقيع الملف")
	}
	var m map[string]string
	if json.Unmarshal([]byte(strings.TrimSpace(string(out))), &m) != nil {
		return false, "", errors.New("رد غير مفهوم من ويندوز أثناء قراءة التوقيع")
	}
	subj := strings.TrimSpace(m["subject"])
	valid := strings.EqualFold(strings.TrimSpace(m["status"]), "Valid") &&
		strings.Contains(strings.ToLower(subj), "microsoft")
	return valid, subj, nil
}

// ssuSSUPackageName: اسم حزمة الـSSU المثبتة حاليًا — يُستخدم للرجوع عنها.
var reSSUPkgName = regexp.MustCompile(`Package_for_ServicingStack[^\s]*`)

func ssuSSUPackageName() string {
	res := runCmdTimeout("dism", dismProbeArgs(), nil, 90*time.Second)
	if res.Code != 0 && res.Out == "" {
		return ""
	}
	out := decodeCmdOut(res.Out)
	best := ""
	for _, m := range reSSUPkgName.FindAllString(out, -1) {
		// أحدث حزمة = أكبر رقم إصدار داخل الاسم.
		if best == "" {
			best = m
			continue
		}
		b1, r1, _ := parseSSU(best)
		b2, r2, _ := parseSSU(m)
		if b2 > b1 || (b2 == b1 && r2 > r1) {
			best = m
		}
	}
	return best
}

// ssuRemovePackage: الرجوع — إزالة الحزمة التي ثبّتها البرنامج.
func ssuRemovePackage(pkg string) (int, string) {
	return runDism("/online", "/remove-package", "/packagename:"+pkg, "/quiet", "/norestart")
}

// ssuDefaultOp: العملية التي فشلت بكود 50 — إعادة تثبيت الحزمة التجميعية التي
// نزّلها البرنامج. إن لم تكن موجودة فلا ندّعي محاولة.
func ssuDefaultOp(kb string) (int, string) {
	// لا بد أن يكون الملف هو الحزمة التجميعية المطلوبة نفسها: اسمه فيه رقم
	// الـKB، وليس ملف SSU نزّلناه في نفس المجلد.
	want := "kb" + strings.ToLower(strings.TrimSpace(kb))
	path := ""
	if entries, err := os.ReadDir(lcuDir()); err == nil {
		for _, e := range entries {
			name := strings.ToLower(e.Name())
			if !strings.HasSuffix(name, ".msu") || strings.Contains(name, "ssu") {
				continue
			}
			if want != "" && !strings.Contains(name, want) {
				continue
			}
			path = filepath.Join(lcuDir(), e.Name())
		}
	}
	if path == "" {
		return -1, "لا توجد حزمة تجميعية منزّلة للرقم KB" + kb + " لإعادة المحاولة"
	}
	return runDism(dismInstallArgs(path)...)
}

// ssuDownloadArtifact: تنزيل الملف الرسمي إلى مجلد البرنامج.
func ssuDownloadArtifact(a ssuArtifact, dir string) (string, error) {
	name := filepath.Base(a.FileName)
	if name == "" || !strings.HasSuffix(strings.ToLower(name), ".msu") {
		name = "ssu-kb" + a.KB + "-x64.msu"
	}
	dst := filepath.Join(dir, name)
	if st, err := os.Stat(dst); err == nil && st.Size() > 0 && a.CatalogSize > 0 && st.Size() == a.CatalogSize {
		return dst, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", errors.New("تعذّر تجهيز مجلد التنزيل")
	}
	n, err := lcuDownload(a.URL, dst, a.CatalogSize)
	if err != nil {
		return "", err
	}
	if n <= 0 {
		return "", errors.New("نُزّل ملف فارغ")
	}
	return dst, nil
}

func ssuFixSeamsWindows() ssuFixSeams {
	return ssuFixSeams{
		ReadSSU:  ssuCurrent,
		RunOp:    func() (int, string) { return ssuDefaultOp(lcuDefaultKB) },
		Resolve:  ssuResolveWindows,
		Download: ssuDownloadArtifact,
		Verify: func(path string, a ssuArtifact) (ssuVerified, error) {
			return ssuVerifyFile(path, a, ssuSigCheck, msuSHA256)
		},
		Install: func(path string) (int, string) { return runDism(dismInstallArgs(path)...) },
		Remove:  ssuRemovePackage,
		SSUPkg:  ssuSSUPackageName,
	}
}

func init() { ssuFixDefault = ssuFixSeamsWindows }
