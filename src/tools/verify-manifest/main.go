package main

// أداة تحقق مستقلة عن البرنامج: بتتحقق من توقيع المانيفست الحي بالمفتاح العام
// المثبت في كود البرنامج (مش بكود البرنامج نفسه)، وبتتحقق من بصمة الملف المنزّل.
// الاستخدام:
//   go run ./tools/verify-manifest -manifest m.b64 -exe LaptopToolbox.exe -source ../../update.go

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Manifest struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Issued  string `json:"issued"`
	Expires string `json:"expires"`
	Notes   string `json:"notes,omitempty"`
	ChanPub string `json:"chan_pub,omitempty"`
	ResPub  string `json:"res_pub,omitempty"`
	Sig     string `json:"sig"`
}

func canonical(m *Manifest) string {
	var b strings.Builder
	w := func(k, v string) {
		b.WriteString(k)
		b.WriteString(":")
		b.WriteString(strconv.Itoa(len(v)))
		b.WriteString(":")
		b.WriteString(v)
		b.WriteString("\n")
	}
	if m.ChanPub != "" || m.ResPub != "" {
		b.WriteString("ltb-update-v4\n")
		w("version", m.Version)
		w("url", m.URL)
		w("sha256", strings.ToLower(m.SHA256))
		w("size", strconv.FormatInt(m.Size, 10))
		w("issued", m.Issued)
		w("expires", m.Expires)
		w("notes", m.Notes)
		w("chan_pub", m.ChanPub)
		w("res_pub", m.ResPub)
		return b.String()
	}
	b.WriteString("ltb-update-v3\n")
	w("version", m.Version)
	w("url", m.URL)
	w("sha256", strings.ToLower(m.SHA256))
	w("size", strconv.FormatInt(m.Size, 10))
	w("issued", m.Issued)
	w("expires", m.Expires)
	w("notes", m.Notes)
	return b.String()
}

func fail(format string, a ...any) {
	fmt.Printf("VERIFY_FAIL: "+format+"\n", a...)
	os.Exit(1)
}

func main() {
	manPath := flag.String("manifest", "", "ملف المانيفست base64 زي ما بينزل من الشبكة")
	exePath := flag.String("exe", "", "الملف المنزّل اللي بيتحقق منه (اختياري)")
	srcPath := flag.String("source", "update.go", "ملف update.go عشان ناخد منه المفتاح العام المشحون")
	flag.Parse()
	if *manPath == "" || *srcPath == "" {
		fail("لازم -manifest و -source")
	}

	src, err := os.ReadFile(*srcPath)
	if err != nil {
		fail("مش قادر أقرا %s: %v", *srcPath, err)
	}
	mm := regexp.MustCompile(`var updatePubKey = "([^"]+)"`).FindSubmatch(src)
	if len(mm) != 2 {
		fail("مش لاقي updatePubKey في %s", *srcPath)
	}
	pubRaw, err := base64.StdEncoding.DecodeString(string(mm[1]))
	if err != nil || len(pubRaw) != ed25519.PublicKeySize {
		fail("المفتاح العام المشحون تالف")
	}

	raw, err := os.ReadFile(*manPath)
	if err != nil {
		fail("مش قادر أقرا المانيفست: %v", err)
	}
	dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		fail("المانيفست مش base64 سليم: %v", err)
	}
	var m Manifest
	if err := json.Unmarshal(dec, &m); err != nil {
		fail("المانيفست مش JSON سليم: %v", err)
	}
	sig, err := base64.StdEncoding.DecodeString(m.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		fail("التوقيع تالف")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubRaw), []byte(canonical(&m)), sig) {
		fail("توقيع المانيفست مش مطابق للمفتاح المشحون في البرنامج")
	}
	fmt.Printf("VERIFY_OK: التوقيع مطابق للمفتاح المشحون — الإصدار %s، الحجم %d\n", m.Version, m.Size)

	// نفس حدود البرنامج على الصلاحية: مانيفست منتهي أو بتاريخ مستقبلي أو
	// مدة أطول من ٣٠ يوم كان هيعدي هنا والبرنامج يرفضه — وده تضليل.
	issued, err := time.Parse(time.RFC3339, strings.TrimSpace(m.Issued))
	if err != nil {
		fail("تاريخ إصدار المانيفست غير صالح")
	}
	exp, err := time.Parse(time.RFC3339, strings.TrimSpace(m.Expires))
	if err != nil {
		fail("تاريخ انتهاء المانيفست غير صالح")
	}
	now := time.Now().UTC()
	if !now.Before(exp) {
		fail("المانيفست منتهي الصلاحية (%s)", m.Expires)
	}
	if exp.Sub(issued) > 30*24*time.Hour {
		fail("مدة صلاحية المانيفست أطول من ٣٠ يوم")
	}
	if issued.After(now.Add(time.Hour)) {
		fail("تاريخ إصدار المانيفست في المستقبل")
	}
	fmt.Printf("VERIFY_OK: الصلاحية سارية (إصدار %s، انتهاء %s)\n", m.Issued, m.Expires)

	if *exePath != "" {
		f, err := os.Open(*exePath)
		if err != nil {
			fail("مش قادر أفتح الملف المنزّل: %v", err)
		}
		defer f.Close()
		h := sha256.New()
		n, err := io.Copy(h, f)
		if err != nil {
			fail("مش قادر أقرا الملف المنزّل: %v", err)
		}
		got := hex.EncodeToString(h.Sum(nil))
		if n != m.Size {
			fail("حجم الملف المنزّل %d مش زي المانيفست %d", n, m.Size)
		}
		if got != strings.ToLower(m.SHA256) {
			fail("بصمة الملف المنزّل مش زي المانيفست")
		}
		fmt.Printf("VERIFY_OK: الملف المنزّل مطابق للبصمة والحجم (%d بايت)\n", n)
	}
}
