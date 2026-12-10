package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// طبقة القياس (1.3.38، وكود الفهرس الميت اتشال في 1.3.39): كل قياس PowerShell نسخته مدمجة في الـexe، والبصمة
// المتوقعة لكل واحد مضمّنة هنا في الكود — مش في ملف على القرص.
// قبل كده كانت البصمة بتتقري من dataDir/scripts/index.json، وأي حد يقدر يكتب
// في مجلد بيانات البرنامج كان يقدر يوجّه البرنامج لسكربت تاني. اتشال خلاص.

// scriptHashes: البصمة المتوقعة لكل سكربت مدمج. أي اختلاف = السكربت مش بيتنفّذ.
var scriptHashes = map[string]string{
	"battery":     "3f962b6c15cb4376deb5e493869fb1dffc2eddbaec098f4e8dea10a1d0f48052",
	"batteryWear": "7adc67f10128c75b31cea95ac8f7175439202b3735e47deb3f922cfd993a27d7",
	"disks":       "8506831cf7ecaaafbaf1ab0848710a4657464c07a96a14096df33baf33612dff",
	"events":      "b43dfa4d1ea9790f528ca734adc5470c181ef4ef5a127bab344abeae1e624168",
	"mem":         "6e436842009f0a8ea9ef49c1e9b0f42de32e8245090fb6dc84690563d4cadc7f",
	"physical":    "6e0364069309b252deb3f7da6d9ab08635309afc682355a17d2d00ce27d47d81",
	"procs":       "9fc68e49acdd4e90b61b5658223a81a739bc72979e6c3f48048c00fff1cf11db",
	"startup":     "148dd2e469d9a54df91e920a9d316144b887c3fde85ac3f862264a71119ced1c",
}

// probeScript: السكريبت المدمج للقياس، بعد التحقق من بصمته المضمّنة في البرنامج.
// بيرجّع نص فاضي لو المفتاح مش معروف أو البصمة مش مطابقة.
func probeScript(key string) (string, string) {
	embedded, ok := ps[key]
	if !ok {
		return "", ""
	}
	want, has := scriptHashes[key]
	if !has {
		logEv("script-no-hash", map[string]any{"check": key})
		return "", ""
	}
	sum := sha256.Sum256([]byte(embedded))
	if !strings.EqualFold(hex.EncodeToString(sum[:]), want) {
		logEv("script-hash-mismatch", map[string]any{"check": key})
		return "", ""
	}
	return embedded, "embedded"
}

// patchScript: اتشال في 1.3.38 — تعديل سكربت القياس بقى بإصدار جديد بس،
// عشان البصمات تفضل جوه الـexe الموقّع مش في ملف على القرص.
func patchScript(c *command) (map[string]any, error) {
	return nil, errors.New("تعديل سكربتات القياس اتشال: البصمات بقت جوه البرنامج، والتعديل بييجي بإصدار جديد")
}

// س٤ (مراجعة أنيسة): الباتش بيتنفّذ PowerShell على جهاز المستخدم، فمينفعش
// يبقى نص حر. القائمة هنا ثابتة في الكود — مفيش أمر يوسّعها (لا config ولا أمر موقّع).
var allowedPSCommands = map[string]bool{
	"get-ciminstance": true, "get-winevent": true, "get-physicaldisk": true,
	"get-process": true, "get-counter": true, "get-date": true, "get-item": true,
	"get-itemproperty": true, "get-childitem": true, "get-volume": true,
	"get-disk": true, "get-netadapter": true, "get-netipconfiguration": true,
	"get-service": true, "get-computerinfo": true, "get-winuserlanguagelist": true,
	"select-object": true, "sort-object": true, "group-object": true,
	"measure-object": true, "where-object": true, "foreach-object": true,
	"convertto-json": true, "convertfrom-json": true, "format-list": true,
	"format-table": true, "write-output": true, "out-string": true,
	"if": true, "elseif": true, "else": true, "try": true, "catch": true,
	"finally": true, "throw": true, "foreach": true, "while": true,
	"return": true, "param": true,
}

// bannedPS: حاجات بتنفّذ كود جاهز، بتنزّل من الشبكة، بتمسح، أو بتغيّر إعدادات.
var bannedPS = []string{
	"invoke-expression", "iex", "-encodedcommand", "start-process", "invoke-webrequest",
	"invoke-restmethod", "downloadstring", "downloadfile", "webclient", "add-type",
	"remove-item", "set-item", "new-item", "set-content", "add-content", "out-file",
	"copy-item", "move-item", "rename-item", "start-job", "register-scheduledtask",
	"schtasks", "sc.exe", "reg.exe", "reg add", "cmd.exe", "powershell", "pwsh",
	"wmic", "netsh", "regsvr32", "rundll32", "mshta", "cscript", "wscript",
	"set-executionpolicy", "stop-process", "restart-computer", "stop-computer",
	"set-mppreference", "new-netfirewallrule", "set-service", "&", "`",
}

// psGate: بيرفض الباتش لو فيه حاجة مش في القائمة. بيرجع اسم أول حاجة مرفوضة.
func psGate(src string) error {
	low := strings.ToLower(src)
	for _, b := range bannedPS {
		if strings.Contains(low, b) {
			return fmt.Errorf("الباتش يحتوي شيئًا غير مسموح: %q", b)
		}
	}
	for _, name := range psCommands(src) {
		if !allowedPSCommands[name] {
			return fmt.Errorf("أمر ليس في القائمة المسموحة: %q", name)
		}
	}
	return nil
}

// psCommands: بيطلّع الكلمات اللي واقفة في موضع أمر (أول حاجة بعد | ; = ( { أو سطر جديد).
func psCommands(src string) []string {
	var out []string
	cmdPos := true
	i, n := 0, len(src)
	sep := func(c byte) bool {
		return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '|' || c == ';' ||
			c == '(' || c == ')' || c == '{' || c == '}' || c == '=' || c == ',' || c == '"' || c == '\''
	}
	for i < n {
		c := src[i]
		if sep(c) {
			if c == '|' || c == ';' || c == '\n' || c == '(' || c == '{' || c == '=' {
				cmdPos = true
			} else {
				cmdPos = false
			}
			i++
			continue
		}
		start := i
		for i < n && !sep(src[i]) {
			i++
		}
		tok := src[start:i]
		if !cmdPos {
			continue
		}
		cmdPos = false
		if tok == "" || tok[0] == '-' || tok[0] == '$' || tok[0] == '[' || tok[0] == '@' || tok[0] == '#' || tok[0] == ':' {
			continue
		}
		if i < n && src[i] == '=' {
			continue // إسناد مش أمر
		}
		if isDigits(tok) {
			continue // رقم جوه قيمة زي DriveType=3
		}
		out = append(out, strings.ToLower(tok))
	}
	return out
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}
