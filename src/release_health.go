package main

// 1.3.41: قراءة Microsoft Release Health للمقارنة — قراءة بس.
//
// قاعدة: مفيش إصدار ويندوز مكتوب في الكود. بنقرا الجدول الرسمي وقت التشغيل،
// وبنقارن نسخة الجهاز بالصف بتاعها. لو القراءة فشلت بنقول «مش مقروء» ومش
// بنخمّن ولا بنقول «إنت محدّث».
//
// ملاحظة مهمة اتأكدنا منها من الجدول الحقيقي: البناء الأكبر مش معناه الأحدث.
// فيه إصدار مخصص لأجهزة جديدة بناءه أعلى من الإصدار العام، ومش بيتعرض كترقية
// للأجهزة الموجودة. عشان كده «الأحدث» = أحدث تاريخ إتاحة في قناة GA، مش أكبر بناء.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const releaseHealthURL = "https://learn.microsoft.com/en-us/windows/release-health/windows11-release-information"

// rhRow: صف واحد من جدول «Windows 11 current versions by servicing option».
type rhRow struct {
	Version     string `json:"version"`      // مثال الشكل: رقم إصدار زي 99H9
	Servicing   string `json:"servicing"`    // General Availability Channel
	Available   string `json:"available"`    // 2026-09-29
	EndHomePro  string `json:"end_home_pro"` // تاريخ أو نص «End of updates»
	LatestBuild int    `json:"latest_build"` // الجزء الأول من «بناء.مراجعة»
	LatestRev   int    `json:"latest_rev"`   // 10248
}

// Serviced: لسه بتاخد تحديثات أمنية لنسخ Home/Pro.
func (r rhRow) Serviced() bool {
	return regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(r.EndHomePro)
}

var (
	reTr  = regexp.MustCompile(`(?s)<tr[^>]*>(.*?)</tr>`)
	reTd  = regexp.MustCompile(`(?s)<td[^>]*>(.*?)</td>`)
	reTag = regexp.MustCompile(`(?s)<[^>]*>`)
)

func cellText(s string) string {
	s = reTag.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	s = strings.ReplaceAll(s, "&amp;", "&")
	return strings.Join(strings.Fields(s), " ")
}

// parseReleaseHealth: بيطلّع صفوف قناة GA من صفحة Release Health. أي حاجة
// مش مفهومة بتتجاهل، ومفيش قيمة بتتخترع.
func parseReleaseHealth(html string) []rhRow {
	var out []rhRow
	for _, m := range reTr.FindAllStringSubmatch(html, -1) {
		cells := reTd.FindAllStringSubmatch(m[1], -1)
		if len(cells) < 8 {
			continue // صف الهيدر أو صف مش من الجدول
		}
		ver := cellText(cells[0][1])
		if f := strings.Fields(ver); len(f) > 0 {
			ver = f[0] // الخلية ممكن تبقى «الإصدار + رقم حاشية» ← بناخد أول كلمة
		}
		serv := cellText(cells[1][1])
		if ver == "" || !strings.Contains(strings.ToLower(serv), "general availability") {
			continue
		}
		r := rhRow{Version: ver, Servicing: serv, Available: cellText(cells[2][1]), EndHomePro: cellText(cells[3][1])}
		build := cellText(cells[len(cells)-1][1])
		if parts := strings.SplitN(build, ".", 2); len(parts) == 2 {
			r.LatestBuild = atoiSafe(parts[0])
			r.LatestRev = atoiSafe(parts[1])
		} else {
			r.LatestBuild = atoiSafe(build)
		}
		if r.LatestBuild <= 0 {
			continue
		}
		out = append(out, r)
	}
	return out
}

func atoiSafe(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// newestGA: أحدث إصدار منشور في قناة GA — بأحدث تاريخ إتاحة، مش بأكبر بناء.
func newestGA(rows []rhRow) (rhRow, bool) {
	var best rhRow
	found := false
	for _, r := range rows {
		if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(r.Available) {
			continue
		}
		if !found || r.Available > best.Available {
			best, found = r, true
		}
	}
	return best, found
}

// rowForVersion: صف نسخة الجهاز نفسها.
func rowForVersion(rows []rhRow, version string) (rhRow, bool) {
	v := strings.TrimSpace(version)
	for _, r := range rows {
		if strings.EqualFold(r.Version, v) {
			return r, true
		}
	}
	return rhRow{}, false
}

// rhSummary: اللي بيتحفظ في الكاش وبيتعرض.
type rhSummary struct {
	FetchedAt time.Time `json:"fetched_at"`
	Source    string    `json:"source"`
	Rows      []rhRow   `json:"rows"`
}

// fetchReleaseHealth: سحب الصفحة الرسمية. أي فشل بيرجع خطأ، ومفيش صفوف مخترعة.
func fetchReleaseHealth(client *http.Client) (rhSummary, error) {
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	req, err := http.NewRequest("GET", releaseHealthURL, nil)
	if err != nil {
		return rhSummary{}, err
	}
	req.Header.Set("User-Agent", "LaptopToolbox")
	resp, err := client.Do(req)
	if err != nil {
		return rhSummary{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return rhSummary{}, errors.New("release health: status " + resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return rhSummary{}, err
	}
	rows := parseReleaseHealth(string(body))
	if len(rows) == 0 {
		return rhSummary{}, errors.New("release health: مفيش صفوف مقروءة")
	}
	return rhSummary{FetchedAt: time.Now(), Source: releaseHealthURL, Rows: rows}, nil
}

// loadReleaseHealth: الكاش ٢٤ ساعة، وبعده سحب جديد. لو السحب فشل والكاش
// موجود، بنرجّع الكاش مع إنه قديم (واللي بيعرض بيقول تاريخه).
func loadReleaseHealth(dataDir string, client *http.Client, maxAge time.Duration) (rhSummary, bool, error) {
	path := filepath.Join(dataDir, "release-health.json")
	var cached rhSummary
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &cached) == nil && len(cached.Rows) > 0 {
			if time.Since(cached.FetchedAt) < maxAge {
				return cached, false, nil
			}
		}
	}
	fresh, err := fetchReleaseHealth(client)
	if err != nil {
		if len(cached.Rows) > 0 {
			return cached, true, err
		}
		return rhSummary{}, false, err
	}
	if b, mErr := json.Marshal(fresh); mErr == nil {
		_ = os.MkdirAll(dataDir, 0o755)
		_ = os.WriteFile(path, b, 0o644)
	}
	return fresh, false, nil
}
