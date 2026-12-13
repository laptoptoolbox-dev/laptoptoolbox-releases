package main

// 1.3.51: حراسة على الحاجات اللي QA شافتها بتختفي في الصمت.

import (
	"os"
	"strings"
	"testing"
	"time"
)

// فقرة «أما الاتصال بالإنترنت» لازم تفضل موجودة في تاب التحديث: هي اللي بتقول
// اللي بيتبعت لوحده، وإن تحليل المثبّت جزئي. اختفت مرة في 1.3.50.
func TestUpdateTabKeepsInternetParagraph(t *testing.T) {
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	i := strings.Index(html, "أما الاتصال بالإنترنت")
	if i < 0 {
		t.Fatal("فقرة «أما الاتصال بالإنترنت» مش موجودة في الواجهة خالص")
	}
	iUpdate := strings.Index(html, `<section id="update"`)
	iInstall := strings.Index(html, `<section id="install"`)
	if !(iUpdate < i && i < iInstall) {
		t.Fatal("الفقرة مش جوه تاب التحديث")
	}
	// نافذة البحث بالنص مش بالبايت (العربي حرفين للبايت)، وبحدود القسم نفسه.
	seg := html[iUpdate:iInstall]
	for _, must := range []string{"MSI", "غير معروف", "كل ٦ ساعات", "عنوان IP"} {
		if !strings.Contains(seg, must) {
			t.Fatalf("القسم فقد جزء مهم: %q", must)
		}
	}
}

// الطبقة الدفاعية في planBackup نفسها: حتى لو المكان جه من إعدادات محفوظة أو
// من مسار مكتوب بالإيد، القرص اللي في قايمة المنع مايتكتبش عليه.
// 1.4.26: D: بقى مسموح بقرار صاحب البرنامج، فالاختبار بيحط قرصًا في القايمة بنفسه.
func TestPlanBackupRefusesForbiddenVolume(t *testing.T) {
	old := backupForbiddenVolumes
	backupForbiddenVolumes = []string{"D:"}
	defer func() { backupForbiddenVolumes = old }()
	base := t.TempDir()
	src := base
	p := planBackup([]string{src}, `D:\Backups`, time.Now())
	if p.Blocked == "" || !strings.Contains(p.Blocked, "مستثنى") {
		t.Fatalf("planBackup ما رفضش القرص المستثنى — %q", p.Blocked)
	}
	if p.DstDir != "" {
		t.Fatalf("planBackup بنى مسار نسخة على قرص ممنوع — %q", p.DstDir)
	}
}

// ونفس الطبقة ما تمنعش مكانًا مشروعًا.
func TestPlanBackupAcceptsNormalPlace(t *testing.T) {
	base := t.TempDir()
	dst := base + "/backup"
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	p := planBackup([]string{base + "/src"}, dst, time.Now())
	if strings.Contains(p.Blocked, "مستثنى") {
		t.Fatalf("مكان مشروع اترفض كقرص مستثنى: %q", p.Blocked)
	}
}
