//go:build windows

package main

// 1.4.26: هل حرفين على نفس القرص الفيزيائي؟ (D: و C: على نفس الهارد)
// ده بيحدد نص التحذير اللي بيظهر للمستخدم: النسخة على نفس الهارد بتحمي من
// خطر الترقية، مش من عطل في الهارد نفسه.

import (
	"encoding/json"
	"os/exec"
	"strings"
)

func samePhysicalDisk(a, b string) (bool, bool) {
	la := strings.TrimSuffix(strings.ToUpper(strings.TrimSpace(a)), ":")
	lb := strings.TrimSuffix(strings.ToUpper(strings.TrimSpace(b)), ":")
	if la == "" || lb == "" || la == lb {
		return false, false
	}
	ps := `$r=@{};foreach($l in @('` + la + `','` + lb + `')){try{$p=Get-Partition -DriveLetter $l -ErrorAction Stop|Select-Object -First 1;if($p){$r[$l]=[string]$p.DiskNumber}}catch{}};[pscustomobject]$r|ConvertTo-Json -Compress`
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", psUTF8+ps)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return false, false
	}
	var m map[string]string
	if json.Unmarshal([]byte(strings.TrimSpace(string(out))), &m) != nil {
		return false, false
	}
	x, ok1 := m[la]
	y, ok2 := m[lb]
	if !ok1 || !ok2 || strings.TrimSpace(x) == "" || strings.TrimSpace(y) == "" {
		return false, false
	}
	return strings.TrimSpace(x) == strings.TrimSpace(y), true
}
