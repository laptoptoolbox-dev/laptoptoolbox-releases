//go:build windows

package main

// 1.4.93: القراءات الحقيقية لكارت التحديث التجميعي على ويندوز.

import (
	"encoding/json"
	"os/exec"
	"strings"
	"time"
)

// esuActivationIDs: معرّفات التفعيل الرسمية لبرامج ESU الثلاثة، من صفحة
// مايكروسوفت «Enable Windows 10 Extended Security Updates (ESU)».
var esuActivationIDs = map[string]string{
	"f520e45e-7413-4a34-a497-d2765967d094": "ESU سنة ١",
	"1043add5-23b1-4afb-9a0f-64343c8f3f8d": "ESU سنة ٢",
	"83d49986-add3-41d7-ba33-87c7bfb5c0fb": "ESU سنة ٣",
}

// readESU: قراءة حالة الترخيص من WMI ، بلا صلاحية مدير وبلا أي كتابة.
func readESU() esuInfo {
	ids := []string{}
	for id := range esuActivationIDs {
		ids = append(ids, id)
	}
	quoted := make([]string, 0, len(ids))
	for _, id := range ids {
		quoted = append(quoted, "'"+id+"'")
	}
	script := `$ErrorActionPreference='Stop'
try {
  $ids = @(` + strings.Join(quoted, ",") + `)
  $r = @()
  foreach ($id in $ids) {
    $p = Get-CimInstance -ClassName SoftwareLicensingProduct -Filter ("ID='" + $id + "'") -ErrorAction SilentlyContinue
    foreach ($x in $p) { $r += [pscustomobject]@{ id=$id; name=[string]$x.Name; status=[int]$x.LicenseStatus } }
  }
  ConvertTo-Json -Compress -InputObject $r
} catch { '{"err":"' + $_.Exception.Message + '"}' }`
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", psUTF8+script)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return esuInfo{Err: "تعذّرت قراءة ترخيص ESU"}
	}
	txt := strings.TrimSpace(string(out))
	if txt == "" || txt == "[]" || txt == "null" {
		return esuInfo{Measured: true, Licensed: false}
	}
	type row struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Status int    `json:"status"`
	}
	var rows []row
	if json.Unmarshal([]byte(txt), &rows) != nil {
		var one row
		if json.Unmarshal([]byte(txt), &one) != nil {
			return esuInfo{Err: "رد غير مفهوم من ويندوز"}
		}
		rows = []row{one}
	}
	best := esuInfo{Measured: true}
	for _, r := range rows {
		if r.Status == 1 { // 1 = Licensed
			best.Licensed = true
			best.Status = r.Status
			if p, ok := esuActivationIDs[strings.ToLower(r.ID)]; ok {
				best.Program = p
			} else {
				best.Program = strings.TrimSpace(r.Name)
			}
			return best
		}
		best.Status = r.Status
	}
	return best
}

func init() {
	lcuCardDefaults = func() lcuCardSeams {
		return lcuCardSeams{
			ReadBuild: func() (int, int, bool) {
				b, ok := windowsBuild()
				if !ok {
					return 0, 0, false
				}
				return b.Family, b.UBR, true
			},
			ReadSSU: ssuCurrent,
			ReadESU: readESU,
			FreeC: func() (int64, bool) {
				free, _, ok := freeBytes(sysDriveLetter() + `:\`)
				return free, ok
			},
			Now: time.Now,
		}
	}
}
