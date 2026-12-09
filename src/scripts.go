package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// طبقة القياس القابلة للتعديل (1.3.1): كل قياس PowerShell ليه نسخة مدمجة في الـexe،
// ولو فيه ملف في dataDir/scripts/<name>.ps1 مطابق للبصمة المسجلة، بنستخدمه هو.
// التعديل بييجي بأمر موقّع + موافقة المستخدم، ومفيش أي مسار تاني بيتنفّذ.

type scriptEntry struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	At     string `json:"at"`
	CmdID  string `json:"cmdId"`
	// Ver: نسخة الـexe اللي وافقت على الباتش. باتش قديم مبيشتغلش بعد تحديث النسخة.
	Ver string `json:"ver"`
}

// maxScriptSize: ٨ كيلو — أقل من حد سطر أوامر ويندوز بمساحة.
const maxScriptSize = 8 * 1024

func scriptsDir() string       { return filepath.Join(dataDirPath(), "scripts") }
func scriptsIndexPath() string { return filepath.Join(scriptsDir(), "index.json") }

func loadScriptIndex() map[string]scriptEntry {
	out := map[string]scriptEntry{}
	b, err := os.ReadFile(scriptsIndexPath())
	if err != nil {
		return out
	}
	var list []scriptEntry
	if json.Unmarshal(b, &list) != nil {
		return out
	}
	for _, e := range list {
		out[e.Name] = e
	}
	return out
}

func saveScriptIndex(m map[string]scriptEntry) error {
	list := make([]scriptEntry, 0, len(m))
	for _, e := range m {
		list = append(list, e)
	}
	sortScripts(list)
	if err := os.MkdirAll(scriptsDir(), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return os.WriteFile(scriptsIndexPath(), b, 0o600)
}

func sortScripts(l []scriptEntry) {
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && l[j].Name < l[j-1].Name; j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}

// probeScript: السكريبت الفعلي للقياس — الملف المعدّل لو سليم، وإلا المدمج.
func probeScript(key string) (string, string) {
	embedded, ok := ps[key]
	if !ok {
		return "", ""
	}
	e, ok := loadScriptIndex()[key]
	if !ok {
		return embedded, "embedded"
	}
	if e.Ver != version {
		logEv("script-fallback", map[string]any{"check": key, "why": "أُعدَّ الباتش لنسخة أخرى من البرنامج"})
		return embedded, "embedded"
	}
	p := filepath.Join(scriptsDir(), key+".ps1")
	b, err := os.ReadFile(p)
	if err != nil || int64(len(b)) != e.Size {
		logEv("script-fallback", map[string]any{"check": key, "why": "الملف غير موجود أو تغيّر حجمه"})
		return embedded, "embedded"
	}
	sum := sha256.Sum256(b)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), e.SHA256) {
		logEv("script-fallback", map[string]any{"check": key, "why": "تغيّرت بصمة الملف"})
		return embedded, "embedded"
	}
	return string(b), "file"
}

// patchScript: تنفيذ أمر التعديل بعد الموافقة. الاسم لازم يكون قياس معروف،
// والمحتوى لازم يطابق البصمة اللي في الأمر الموقّع.
func patchScript(c *command) (map[string]any, error) {
	name := strings.TrimSpace(c.Arg)
	if _, ok := ps[name]; !ok {
		return nil, fmt.Errorf("اسم قياس غير معروف: %q", name)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(c.Data))
	if err != nil {
		return nil, errors.New("محتوى السكريبت ليس base64 صالحًا")
	}
	if int64(len(raw)) != c.Size || len(raw) == 0 || len(raw) > maxScriptSize {
		return nil, errors.New("حجم السكريبت غير مطابق أو أكبر من الحد")
	}
	sum := sha256.Sum256(raw)
	if !constEq(strings.ToLower(hex.EncodeToString(sum[:])), strings.ToLower(strings.TrimSpace(c.SHA256))) {
		return nil, errors.New("بصمة السكريبت غير مطابقة")
	}
	// س٤: البوابة قبل أي كتابة على القرص.
	if err := psGate(string(raw)); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(scriptsDir(), 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(scriptsDir(), name+".ps1")
	// رجوع: بنحفظ النسخة القديمة قبل الكتابة، ولو الجديدة فشلت بنرجعها لوحدنا.
	if old, err := os.ReadFile(p); err == nil && len(old) > 0 {
		_ = os.WriteFile(p+".prev", old, 0o600)
	}
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		return nil, err
	}
	idx := loadScriptIndex()
	idx[name] = scriptEntry{Name: name, SHA256: strings.ToLower(c.SHA256), Size: c.Size, At: time.Now().UTC().Format(time.RFC3339), CmdID: c.ID, Ver: version}
	if err := saveScriptIndex(idx); err != nil {
		return nil, err
	}
	return map[string]any{"patched": name, "size": c.Size, "sha256": strings.ToLower(c.SHA256)}, nil
}

// revertScript: رجوع لباتش وحش — النسخة القديمة لو موجودة، وإلا السكريبت المدمج.
// بترجع (الاسم اللي رجعنا ليه، هل حصل رجوع).
func revertScript(name string) (string, bool) {
	p := filepath.Join(scriptsDir(), name+".ps1")
	idx := loadScriptIndex()
	if _, ok := idx[name]; !ok {
		return "embedded", false
	}
	if old, err := os.ReadFile(p + ".prev"); err == nil && len(old) > 0 {
		sum := sha256.Sum256(old)
		if err := os.WriteFile(p, old, 0o600); err == nil {
			idx[name] = scriptEntry{Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(old)), At: time.Now().UTC().Format(time.RFC3339), CmdID: "revert", Ver: version}
			_ = saveScriptIndex(idx)
			_ = os.Remove(p + ".prev")
			logEv("script-revert", map[string]any{"check": name})
			return "prev", true
		}
	}
	delete(idx, name)
	_ = saveScriptIndex(idx)
	_ = os.Remove(p)
	_ = os.Remove(p + ".prev")
	logEv("script-revert", map[string]any{"check": name, "to": "embedded"})
	return "embedded", true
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
