package main

// 1.4.68: باب دخول برمجي للوحة — من غير أي تذكرة في السجل.
//
// 1.4.67 كان بيكتب تذكرة دخول شغالة في app.log لما متغير بيئة يتظبط، والـQA
// قاس إن التذكرة دي بتفتح اللوحة كلها (كوكي جلسة + 200). اتشالت خالص.
// البديل: مسار ملف بيتحدد بمتغير بيئة؛ البرنامج بيكتب فيه تذكرة لمرة واحدة
// بصلاحية 0600، والتذكرة بتحترق أول استخدام والملف بيتشال معاها أو بعد ٢٠
// ثانية. مفيش مسار افتراضي: من غير المتغير مفيش أي ملف ومفيش أي أثر في السجل.

import (
	"os"
	"strings"
	"time"
)

// panelTicketFilePath: مسار ملف التذكرة، فاضي افتراضيًا (يعني الخدمة مقفولة).
func panelTicketFilePath() string {
	return strings.TrimSpace(os.Getenv("LTB_PANEL_TICKET_FILE"))
}

// panelTicketTTL: نفس عمر تذكرة الدخول — الملف مايعيشش أطول منها.
const panelTicketTTL = 20 * time.Second

// writePanelTicketFile: بيكتب التذكرة بصلاحية المالك بس، وبيشيل الملف بعد
// مدة التذكرة لو محدش استخدمه.
func writePanelTicketFile(path, ticket string) error {
	if path == "" || ticket == "" {
		return nil
	}
	if err := os.WriteFile(path, []byte(ticket+"\n"), 0o600); err != nil {
		return err
	}
	go func() {
		time.Sleep(panelTicketTTL)
		_ = os.Remove(path)
	}()
	return nil
}
