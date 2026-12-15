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
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// msuInstallResult: نتيجة التثبيت.
// 1.4.31: بقت بتحمل كمان نص dism الكامل وأكواد الخروج والمسار اللي اشتغلنا عليه،
// عشان أي فشل يتشخّص من نصه مش من كود لوحده.
type msuInstallResult struct {
	Installed   bool
	Reboot      bool
	Why         string
	DismOut     string
	ProbeCode   int
	InstallCode int
	SafePath    string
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
// 1.4.31: الملف بيتنقل لمسار من غير مسافات (ProgramData)، وdism بيتنادى من Go
// ببارامترات منفصلة من غير PowerShell ومن غير تنصيص يدوي، وفيه فحص قراءة قبل
// أي تثبيت. لو الفحص فشل، مفيش تثبيت خالص.
func installMSU(path string) (msuInstallResult, error) {
	if !isElevated() {
		return msuInstallResult{Why: "التثبيت محتاج البرنامج يشتغل بصلاحية مدير — دوس «شغّلني كمسؤول» في البرنامج وبعدين أبعت الأمر تاني، والملف اللي اتنزّل هيتستخدم من غير تنزيل جديد"}, nil
	}
	safe, err := msuSafeCopy(path)
	if err != nil {
		return msuInstallResult{}, err
	}
	inst, reboot, why, out, pcode, icode := lcuInstallFlow(safe, runDism)
	res := msuInstallResult{Installed: inst, Reboot: reboot, Why: why, DismOut: out,
		ProbeCode: pcode, InstallCode: icode, SafePath: safe}
	return res, nil
}

// msuSafeCopy: نسخة للملف في ProgramData\LaptopToolbox\updates — مسار من غير
// مسافات. لو النسخة موجودة بنفس الحجم بنستخدمها من غير نسخ تاني.
func msuSafeCopy(src string) (string, error) {
	base := filepath.Base(src)
	dst := msuSafePath(os.Getenv("ProgramData"), base)
	if st, err := os.Stat(dst); err == nil {
		if s2, err2 := os.Stat(src); err2 == nil && st.Size() == s2.Size() {
			return dst, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", errors.New("مقدرتش أجهّز مجلد التثبيت في ProgramData")
	}
	in, err := os.Open(src)
	if err != nil {
		return "", errors.New("مقدرتش أفتح ملف التحديث اللي اتنزّل")
	}
	defer in.Close()
	tmp := dst + ".part"
	outf, err := os.Create(tmp)
	if err != nil {
		return "", errors.New("مقدرتش أكتب نسخة التثبيت في ProgramData")
	}
	if _, err := io.Copy(outf, in); err != nil {
		outf.Close()
		os.Remove(tmp)
		return "", errors.New("النقل لمسار التثبيت ماخلصش")
	}
	if err := outf.Close(); err != nil {
		os.Remove(tmp)
		return "", errors.New("النقل لمسار التثبيت ماخلصش")
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return "", errors.New("مقدرتش أثبّت نسخة التثبيت في مكانها")
	}
	return dst, nil
}

// runDism: نداء dism مباشرة — بارامترات منفصلة، مفيش PowerShell ومفيش تنصيص.
func runDism(args ...string) (int, string) {
	dism := filepath.Join(os.Getenv("SystemRoot"), "System32", "dism.exe")
	cmd := exec.Command(dism, args...)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	} else if err != nil {
		code = -1
	}
	return code, decodeDismText(out)
}

// decodeDismText: dism بيكتب UTF-16LE في بعض اللغات؛ بنحوّل لنص مقروء.
func decodeDismText(b []byte) string {
	if len(b) >= 2 && b[1] == 0 && b[0] != 0 {
		u := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		}
		return strings.TrimSpace(string(utf16.Decode(u)))
	}
	return strings.TrimSpace(string(b))
}
