package main

// ت٢: فحص تحديث في الخلفية — إشعار بس، مفيش تنزيل، ومفيش معرّف جهاز بيطلع.

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func t2Fixture(t *testing.T, ver string) (*httptest.Server, *[]string) {
	t.Helper()
	withDataDir(t)
	m := testManifest(t, ver)
	raw, _ := json.Marshal(m)
	body := base64.StdEncoding.EncodeToString(raw)
	var paths []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		if r.URL.Path != "/m.json" || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	oldClient := updateClient
	updateClient = srv.Client()
	t.Cleanup(func() { updateClient = oldClient })

	oldHosts := manifestHosts
	manifestHosts = append(append([]string{}, oldHosts...), "127.0.0.1")
	t.Cleanup(func() { manifestHosts = oldHosts })

	oldCfg := appCfg
	appCfg.UpdateManifest = srv.URL + "/m.json"
	t.Cleanup(func() { appCfg = oldCfg })
	return srv, &paths
}

// nextVer: نسخة أحدث من اللي شغالة، عشان الاختبار يفضل صح مع كل إصدار جديد.
func nextVer() string {
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return version + ".1"
	}
	n, err := strconv.Atoi(parts[2])
	if err != nil {
		return version + ".1"
	}
	return parts[0] + "." + parts[1] + "." + strconv.Itoa(n+1)
}

func TestBackgroundCheckNotifiesWithoutDownloading(t *testing.T) {
	_, paths := t2Fixture(t, nextVer())
	dir := dataDirPath()
	n, err := checkUpdateOnce(time.Now())
	if err != nil {
		t.Fatalf("الفحص فشل: %v", err)
	}
	if n.Version != nextVer() {
		t.Fatalf("الإشعار بإصدار غلط: %q", n.Version)
	}
	if len(*paths) != 1 || (*paths)[0] != "/m.json?" {
		t.Fatalf("الفحص طلب حاجات تانية غير المانيفست: %v", *paths)
	}
	p := filepath.Join(dir, "update-notice.json")
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal("مفيش إشعار محفوظ")
	}
	requirePrivateFile(t, fi, "ملف الإشعار")
	got, ok := readNotice()
	if !ok || got.Version != nextVer() {
		t.Fatalf("الإشعار المحفوظ غلط: %+v", got)
	}
}

// مفيش إشعار لما المانيفست مش أحدث، ومفيش أي ملف بيتكتب.
func TestNoNoticeWhenNotNewer(t *testing.T) {
	t2Fixture(t, "1.3.1")
	dir := dataDirPath()
	if _, err := checkUpdateOnce(time.Now()); err == nil {
		t.Fatal("مانيفست مش أحدث المفروض يترفض")
	}
	if _, err := os.Stat(filepath.Join(dir, "update-notice.json")); err == nil {
		t.Fatal("اتكتب إشعار رغم إن مفيش نسخة أحدث")
	}
}

// الفحص بيحترم قائمة المضيفين: عنوان تحديث لمضيف غريب مبيتبعتش أصلًا.
func TestBackgroundCheckRespectsHostAllowlist(t *testing.T) {
	withDataDir(t)
	oldCfg := appCfg
	appCfg.UpdateManifest = "https://evil.example/m.json"
	t.Cleanup(func() { appCfg = oldCfg })
	if _, err := checkUpdateOnce(time.Now()); err == nil {
		t.Fatal("الفحص قبل عنوان تحديث من مضيف غريب")
	}
}

// نقطة الإشعار بترجع قراءة بس، وبتحسب «أحدث» مقارنة بالنسخة الشغالة.
func TestNoticeEndpoint(t *testing.T) {
	withDataDir(t)
	if err := writeNotice(updateNotice{Version: nextVer(), At: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerUpdateNotice(mux)
	code, body := guardedGet(t, mux, "/api/update/notice")
	if code != 200 {
		t.Fatalf("كود الرد %d", code)
	}
	var j map[string]any
	if err := json.Unmarshal(body, &j); err != nil {
		t.Fatalf("رد مش JSON: %v", err)
	}
	if j["newer"] != true || j["version"] != nextVer() {
		t.Fatalf("الرد غلط: %s", string(body))
	}
}
