package main

// 1.4.17: مايكروسوفت بترفض نداء الـconnector من غير كوكيز جلسة من صفحة التنزيل.
// الاختبار ده بيثبت إن الطلب بيمشي على نفس الكليينت اللي حمّل الصفحة، فالكوكي
// بيتبعت معاه — من غير أي شبكة حقيقية.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMSGETSendsSessionCookieFromPage(t *testing.T) {
	var pageHits, connHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			pageHits++
			http.SetCookie(w, &http.Cookie{Name: "MC1", Value: "abc123", Path: "/"})
			w.Write([]byte("<html>ok</html>"))
		case "/connector":
			connHits++
			c, err := r.Cookie("MC1")
			if err != nil || c.Value != "abc123" {
				w.WriteHeader(http.StatusForbidden)
				w.Write([]byte(`{"ValidationContainer":{"Errors":[{"Key":"ErrorSettings.SentinelReject"}]}}`))
				return
			}
			w.Write([]byte(`{"Skus":[{"Id":"17433","Language":"Arabic"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	body, code, err := msGET(srv.URL+"/connector", srv.URL+"/page")
	if err != nil {
		t.Fatalf("نداء مايكروسوفت فشل: %v", err)
	}
	if code != 200 {
		t.Fatalf("الكود %d — الكوكي مش وصل، والطلب هيترفض عند مايكروسوفت", code)
	}
	if !strings.Contains(string(body), "Arabic") {
		t.Fatalf("الرد مش فيه لغات: %q", string(body))
	}
	if pageHits != 1 || connHits != 1 {
		t.Fatalf("عدد النداءات غير متوقع: صفحة %d، connector %d", pageHits, connHits)
	}
}

func TestMSReasonNamesTheRealCause(t *testing.T) {
	body := []byte(`{"ValidationContainer":{"Errors":[{"Key":"ErrorSettings.SentinelReject","Value":"Sentinel"}]}}`)
	why := msReason(body)
	if !strings.Contains(why, "مايكروسوفت") {
		t.Fatalf("السبب مش واضح: %q", why)
	}
	// 1.4.17: ممنوع نقول «جرّب التنزيل من جهازك» — إحنا أصلًا على جهازه.
	if strings.Contains(why, "من جهازك") {
		t.Fatalf("رسالة مضلّلة: %q", why)
	}
}
