//go:build windows

package main

// 1.4.28: التحقق من توقيع ملف تحديث ويندوز وتثبيته.
//   - التوقيع: Get-AuthenticodeSignature، ولازم Status=Valid والجهة تكون مايكروسوفت.
//   - التثبيت: dism /online /add-package. لو البرنامج مش مرفوع، بينفتح طلب UAC
//     والمستخدم بيضغط «نعم» — من غير كده ويندوز مش هيقبل التثبيت.
//   - مفيش ريستارت تلقائي: /norestart، والريستارت قراره هو.

import (
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
)

// msuInstallResult: نتيجة التثبيت.
type msuInstallResult struct {
	Installed bool
	Reboot    bool
	Why       string
}

func verifyMSUSignature(path string) (bool, error) {
	ps := `$s=Get-AuthenticodeSignature -FilePath '` + path + `';` +
		`if($s -eq $null){[pscustomobject]@{status='none';subject=''}|ConvertTo-Json -Compress}` +
		`else{[pscustomobject]@{status=[string]$s.Status;subject=[string]$s.SignerCertificate.Subject}|ConvertTo-Json -Compress}`
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", psUTF8+ps)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return false, errors.New("مش قادر أقرا توقيع ملف التحديث")
	}
	var m map[string]string
	if json.Unmarshal([]byte(strings.TrimSpace(string(out))), &m) != nil {
		return false, errors.New("رد غير مفهوم من ويندوز وأنا بقرا توقيع التحديث")
	}
	if !strings.EqualFold(strings.TrimSpace(m["status"]), "Valid") {
		return false, nil
	}
	return strings.Contains(strings.ToLower(m["subject"]), "microsoft"), nil
}

// installMSU: تثبيت الملف بـdism — بصلاحية البرنامج نفسها.
// 1.4.28: البرنامج مش بيرفع صلاحيته لوحده (قاعدة ثابتة ومختبرة). لو مش مرفوع
// بيرجع بسبب واضح، والمستخدم بيرفع من زرار «ارفع الصلاحية» ويعيد الأمر.
func installMSU(path string) (msuInstallResult, error) {
	if !isElevated() {
		return msuInstallResult{Why: "التثبيت محتاج البرنامج يشتغل بصلاحية مدير — دوس «ارفع الصلاحية» في البرنامج وبعدين أبعت الأمر تاني، والملف اللي اتنزّل هيتستخدم من غير تنزيل جديد"}, nil
	}
	// dism بيرجّع كود الخروج بتاعه في ExitCode؛ 0 = تم، 3010/1641 = تم ومحتاج ريستارت.
	ps := `$a='/online','/add-package','/packagepath:' + '"` + path + `"','/quiet','/norestart';` +
		`$p=Start-Process -FilePath (Join-Path $env:SystemRoot 'System32\dism.exe') -ArgumentList $a -Wait -PassThru;` +
		`[pscustomobject]@{code=$p.ExitCode}|ConvertTo-Json -Compress`
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", psUTF8+ps)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return msuInstallResult{}, errors.New("التثبيت ما اشتغلش — راجع سجل ويندوز")
	}
	var m map[string]any
	if json.Unmarshal([]byte(strings.TrimSpace(string(out))), &m) != nil {
		return msuInstallResult{}, errors.New("رد غير مفهوم من ويندوز بعد التثبيت")
	}
	code := -1
	if v, ok := m["code"].(float64); ok {
		code = int(v)
	}
	switch code {
	case 0:
		return msuInstallResult{Installed: true}, nil
	case 3010, 1641:
		return msuInstallResult{Installed: true, Reboot: true}, nil
	case -1:
		return msuInstallResult{Why: "مش قادر أقرا نتيجة التثبيت من ويندوز"}, nil
	default:
		return msuInstallResult{Why: "ويندوز رفض تثبيت التحديث (كود " + itoa(code) + ")"}, nil
	}
}
