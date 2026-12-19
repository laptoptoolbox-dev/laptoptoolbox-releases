package main

// 1.4.50 (ملاحظة البوابة): النشاط = فعل مستخدم حقيقي، مش قراءات اللوحة
// الدورية. القاعدة بالنوع (method) عشان أي نداء دوري جديد يبقى مغطّى تلقائيًا.

import (
	"regexp"
	"sort"
	"strings"
	"testing"
)

// ١) القاعدة: أي قراءة مش نشاط، والفعل POST/PUT/PATCH/DELETE نشاط.
func Test1450ActivityIsUserActionOnly(t *testing.T) {
	for _, m := range []string{"GET", "HEAD"} {
		if activityRequest(m, "/api/scan") {
			t.Fatalf("%s المفروض مش نشاط", m)
		}
	}
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		if !activityRequest(m, "/api/scan") {
			t.Fatalf("%s المفروض نشاط", m)
		}
	}
	if activityRequest("POST", "/api/ping") {
		t.Fatal("POST /api/ping مش نشاط — هي نبضة دورية")
	}
}

// ٢) النداءات الدورية اللي اللوحة بتستخدمها فعلًا (زي ما البوابة رصدتها) كلها مش نشاط.
func Test1450PeriodicPanelCallsAreNotActivity(t *testing.T) {
	periodic := []struct{ method, path string }{
		{"GET", "/api/channel/pending"},
		{"GET", "/api/r/state"},
		{"GET", "/api/channel"},
		{"GET", "/api/channel/grant"},
		{"GET", "/api/shell"},
		{"GET", "/api/scan/progress"},
		{"GET", "/api/log"},
		{"POST", "/api/ping"},
	}
	for _, c := range periodic {
		if activityRequest(c.method, c.path) {
			t.Fatalf("%s %s بيعتبر نشاط وهو نداء دوري", c.method, c.path)
		}
	}
}

// ٣) أي مسار /api/ جديد في الواجهة: قراءته مش نشاط — يعني لو ظهر نداء دوري
// جديد (قراءة) بيبقى مغطّى من غير ما حد يفتكر.
func Test1450EveryUIPathReadIsNotActivity(t *testing.T) {
	re := regexp.MustCompile(`/api/[a-zA-Z0-9/_-]+`)
	seen := map[string]bool{}
	for _, f := range []string{"app.js", "extra.js", "remote.js"} {
		src := uiFileForTest(t, f)
		for _, m := range re.FindAllString(src, -1) {
			seen[m] = true
		}
	}
	if len(seen) < 10 {
		t.Fatalf("المسارات اللي اتقرأت من الواجهة قليلة: %d", len(seen))
	}
	paths := make([]string, 0, len(seen))
	for p := range seen {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if activityRequest("GET", p) {
			t.Fatalf("قراءة %s بتعتبر نشاط — نداء دوري جديد هيمنع الخروج", p)
		}
	}
}

// ٤) قايمة النداءات الدورية من نوع POST مثبّتة: أي إضافة لازم تكون بقصد.
func Test1450PeriodicPostPathsPinned(t *testing.T) {
	got := make([]string, 0, len(periodicPaths))
	for p := range periodicPaths {
		got = append(got, p)
	}
	sort.Strings(got)
	want := []string{"/api/ping"}
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("قايمة النداءات الدورية اتغيّرت.\nعندنا: %v\nالمثبّت: %v", got, want)
	}
}
