package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Read-only checks (v0.2). Fixed scripts only. A user-typed file path is passed through an
// environment variable, never inside the script text, and must be an existing regular file.
var ps2 = map[string]string{
	"selfdiag": `$ErrorActionPreference='SilentlyContinue'; [pscustomobject]@{PS=$PSVersionTable.PSVersion.ToString();OS=[string](Get-CimInstance Win32_OperatingSystem).Caption;Build=[string](Get-CimInstance Win32_OperatingSystem).BuildNumber;Winget=[bool](Get-Command winget -ErrorAction SilentlyContinue);Admin=([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)}|ConvertTo-Json -Compress`,
	"system":   `$o=Get-CimInstance Win32_OperatingSystem; $c=Get-CimInstance Win32_Processor | Select-Object -First 1; [pscustomobject]@{Caption=$o.Caption;Build=$o.BuildNumber;Sku=[int]$o.OperatingSystemSKU;Virt=$c.VirtualizationFirmwareEnabled;SandboxExe=(Test-Path "$env:windir\System32\WindowsSandbox.exe");Winget=[bool](Get-Command winget -ErrorAction SilentlyContinue)}|ConvertTo-Json -Compress`,
	"gpu":      `Get-CimInstance Win32_VideoController | Select-Object Name,DriverVersion,DriverDate | ConvertTo-Json -Compress`,
	"wu":       `$s=New-Object -ComObject Microsoft.Update.Session; $r=$s.CreateUpdateSearcher().Search("IsInstalled=0 and IsHidden=0"); $r.Updates | ForEach-Object {[pscustomobject]@{Title=$_.Title;Type=[int]$_.Type}} | ConvertTo-Json -Compress`,
	"winget":   `winget upgrade --accept-source-agreements 2>&1 | Out-String`,
	"sig":      `$f=Get-AuthenticodeSignature -LiteralPath $env:LC_PATH; $h=(Get-FileHash -LiteralPath $env:LC_PATH -Algorithm SHA256).Hash; [pscustomobject]@{Status=[string]$f.Status;Signer=$f.SignerCertificate.Subject;Hash=$h}|ConvertTo-Json -Compress`,
	"msi":      `try{$i=New-Object -ComObject WindowsInstaller.Installer; $db=$i.GetType().InvokeMember('OpenDatabase','InvokeMethod',$null,$i,@($env:LC_PATH,0)); $out=@{}; foreach($t in 'File','Registry','ServiceInstall','Shortcut'){ try{$v=$db.GetType().InvokeMember('OpenView','InvokeMethod',$null,$db,@("SELECT * FROM ` + "`" + `$t` + "`" + `")); $v.GetType().InvokeMember('Execute','InvokeMethod',$null,$v,$null)|Out-Null; $n=0; while($true){$r=$v.GetType().InvokeMember('Fetch','InvokeMethod',$null,$v,$null); if($r -eq $null){break}; $n++}; $out[$t]=$n}catch{$out[$t]=-1} }; $out|ConvertTo-Json -Compress}catch{'{}'}`,
}

// runPS2Why: نفس runPS2 بس بيرجّع سبب الفشل كمان، عشان الشاشة تقول
// «مش قادر أقيس كذا (السبب)» بدل «غير متاح» أو «انتهت المهلة» وخلاص.
func runPS2Why(key, envPath string, timeout time.Duration) (string, bool, string) {
	script, ok := ps2[key]
	if !ok {
		// 1.3.46: مفتاح الفحص الداخلي بيتسجل بس — المستخدم بيشوف عربي.
		logEv("probe-unknown", map[string]any{"probe": key})
		return "", false, "الفحص المطلوب مش متاح على النسخة دي"
	}
	if runtime.GOOS != "windows" {
		return "", false, "هذا الفحص يعمل على ويندوز فقط"
	}
	// المهلة والقتل بيتعملوا جوه os/exec بالـcontext، عشان مفيش goroutine
	// تلمس cmd.Process في نفس وقت Start (ده كان بيعمل data race في CI).
	r := runCmdTimeout("powershell.exe",
		[]string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script},
		[]string{"LC_PATH=" + envPath}, timeout)
	if r.TimedOut {
		return "", false, timeoutReason(timeout)
	}
	if r.Out == "" {
		why := r.Err
		if why == "" && r.Code != 0 {
			why = "فشل الأمر برمز خروج " + itoa(r.Code)
		}
		if why == "" {
			why = "لم تُرجع أي بيانات"
		}
		return "", false, why
	}
	return r.Out, true, ""
}

func runPS2(key, envPath string, timeout time.Duration) (string, bool) {
	out, ok, _ := runPS2Why(key, envPath, timeout)
	return out, ok
}

func parseJSON(s string) any {
	var v any
	if s != "" && json.Unmarshal([]byte(s), &v) == nil {
		return v
	}
	return nil
}

func registerExtra(mux *http.ServeMux) {
	// تشخيص سريع: البرنامج شايف نفسه إيه، وهل المجمّعات بتشتغل.
	// أي مشكلة زي «مش قادر أقرا معلومات النظام» تبان هنا في ثانية.
	mux.HandleFunc("/api/selfdiag", guard(func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{"goos": runtime.GOOS, "version": version, "arch": runtime.GOARCH}
		ps, ok, why := runPS2Why("selfdiag", "", 30*time.Second)
		out["psOk"] = ok
		out["psWhy"] = why
		out["ps"] = strings.TrimSpace(ps)
		js(w, out)
	}))
	mux.HandleFunc("/api/system", guard(func(w http.ResponseWriter, r *http.Request) {
		logEv("system-check", nil)
		// المهلة كانت ٢٥ ثانية، وأول استدعاء CIM على جهاز بطيء بيتعداها بسهولة
		// (وكانت النتيجة «مش قادر أقرا معلومات النظام» من غير سبب).
		a, ok1, why1 := runPS2Why("system", "", 90*time.Second)
		g, ok2, why2 := runPS2Why("gpu", "", 60*time.Second)
		js(w, map[string]any{"platform": runtime.GOOS, "ok": ok1, "why": why1, "system": parseJSON(a),
			"gpuOk": ok2, "gpuWhy": why2, "gpu": parseJSON(g)})
	}))
	// On-demand only. Windows Update and winget talk to Microsoft themselves; this app does not.
	mux.HandleFunc("/api/updates", guard(func(w http.ResponseWriter, r *http.Request) {
		logEv("updates-check", nil)
		// البحث في Windows Update بطيء بطبيعته (بيكلّم مايكروسوفت). ١٨٠ ثانية.
		wu, ok1, why1 := runPS2Why("wu", "", 180*time.Second)
		wg, ok2, wgWhy := runPS2Why("winget", "", 60*time.Second)
		js(w, map[string]any{"platform": runtime.GOOS, "wuOk": ok1, "wuWhy": why1, "wu": parseJSON(wu),
			"wingetOk": ok2, "wingetWhy": wgWhy, "winget": wg})
	}))
	mux.HandleFunc("/api/filecheck", guard(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Path, Hash string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
		p := strings.Trim(strings.TrimSpace(in.Path), `"`)
		st, err := os.Stat(p)
		if p == "" || err != nil || !st.Mode().IsRegular() || !filepath.IsAbs(p) {
			js(w, map[string]any{"ok": false, "reason": "الملف غير موجود أو المسار غير كامل (يلزم مسار كامل مثل C:\\Users\\...\\file.exe)"})
			return
		}
		logEv("file-check", map[string]any{"name": filepath.Base(p)})
		s, ok := runPS2("sig", p, 60*time.Second)
		res := map[string]any{"ok": ok, "sig": parseJSON(s), "size": st.Size()}
		if m, k := res["sig"].(map[string]any); k {
			if h, _ := m["Hash"].(string); h != "" && strings.TrimSpace(in.Hash) != "" {
				res["hashMatch"] = strings.EqualFold(h, strings.TrimSpace(in.Hash))
			}
		}
		if strings.EqualFold(filepath.Ext(p), ".msi") {
			ms, _ := runPS2("msi", p, 60*time.Second)
			res["msi"] = parseJSON(ms)
		}
		js(w, res)
	}))
}
