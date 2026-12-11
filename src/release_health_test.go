package main

import (
	"os"
	"strings"
	"testing"
)

func loadFixture(t *testing.T) []rhRow {
	t.Helper()
	b, err := os.ReadFile("testdata/release_health_table.html")
	if err != nil {
		t.Fatalf("مش قادر أقرا العيّنة: %v", err)
	}
	rows := parseReleaseHealth(string(b))
	if len(rows) == 0 {
		t.Fatal("التحليل طلّع صفر صفوف من جدول حقيقي")
	}
	return rows
}

// ١) التحليل بيقرا الجدول الحقيقي صح: نسخة + بناء + مراجعة.
func TestQA1341ReleaseHealthParsesRealTable(t *testing.T) {
	rows := loadFixture(t)
	if len(rows) < 5 {
		t.Fatalf("عدد الصفوف %d أقل من المتوقع", len(rows))
	}
	var got *rhRow
	for i := range rows {
		if rows[i].Version == "26H2" {
			got = &rows[i]
		}
	}
	if got == nil {
		t.Fatalf("مفيش صف لـ26H2: %+v", rows)
	}
	if got.LatestBuild != 26300 || got.LatestRev != 10248 {
		t.Fatalf("بناء 26H2 اتقرا غلط: %d.%d", got.LatestBuild, got.LatestRev)
	}
	if got.Available != "2026-09-29" {
		t.Fatalf("تاريخ الإتاحة اتقرا غلط: %q", got.Available)
	}
}

// ٢) الأحدث = أحدث تاريخ إتاحة في GA، مش أكبر بناء. (26H1 بناء 28000 ومش الأحدث)
func TestQA1341NewestIsNotBiggestBuild(t *testing.T) {
	rows := loadFixture(t)
	newest, ok := newestGA(rows)
	if !ok {
		t.Fatal("مفيش أحدث مقروء")
	}
	if newest.Version != "26H2" {
		t.Fatalf("الأحدث اتحدد %q — القاعدة بايظة", newest.Version)
	}
	var h1 *rhRow
	for i := range rows {
		if rows[i].Version == "26H1" {
			h1 = &rows[i]
		}
	}
	if h1 == nil || h1.LatestBuild <= newest.LatestBuild {
		t.Fatal("العيّنة مش بتثبت الفرق — الاختبار مش بيقيس اللي بيقول إنه بيقيسه")
	}
}

// ٣) الدعم: نسخة خلص دعمها بتتقري كده، ونسخة لسه بتاخد تحديثات بتتقري بتاريخ.
func TestQA1341ServicingStatus(t *testing.T) {
	rows := loadFixture(t)
	old, ok := rowForVersion(rows, "24H2")
	if !ok {
		t.Fatal("مفيش صف لـ24H2")
	}
	if old.Serviced() {
		t.Fatalf("24H2 اتقرأ مدعوم وهو مكتوب End of updates: %q", old.EndHomePro)
	}
	cur, ok := rowForVersion(rows, "26H2")
	if !ok || !cur.Serviced() {
		t.Fatalf("26H2 اتقرأ مش مدعوم: %+v", cur)
	}
	if cur.EndHomePro != "2028-10-10" {
		t.Fatalf("تاريخ نهاية الدعم غلط: %q", cur.EndHomePro)
	}
}

// ٤) صفحة غلط أو فاضية: صفر صفوف، ومفيش أحدث مخترع، ومفيش panic.
func TestQA1341GarbageGivesNothing(t *testing.T) {
	for _, in := range []string{"", "<html><body>no table</body></html>", "<table><tr><td>1</td></tr></table>"} {
		if rows := parseReleaseHealth(in); len(rows) != 0 {
			t.Fatalf("طلّع صفوف من صفحة مش جدول: %+v", rows)
		}
	}
	if _, ok := newestGA(nil); ok {
		t.Fatal("قال فيه أحدث من غير صفوف")
	}
	if _, ok := rowForVersion(nil, "26H2"); ok {
		t.Fatal("لقى نسخة في صفوف فاضية")
	}
}

// ٥) مفيش رقم إصدار مكتوب في الكود — في الملف ده كمان.
func TestQA1341ReleaseHealthHasNoVersionLiteral(t *testing.T) {
	for _, f := range []string{"release_health.go", "install_recommend.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("مش قادر أقرا %s: %v", f, err)
		}
		for _, bad := range []string{"26H2", "26H1", "25H2", "24H2", "23H2", "26300", "28000", "26200", "26100"} {
			if strings.Contains(string(src), bad) {
				t.Fatalf("%s فيه رقم إصدار مكتوب: %s", f, bad)
			}
		}
	}
}
