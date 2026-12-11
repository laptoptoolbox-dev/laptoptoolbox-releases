package main

// 1.3.39 — حارس على الكود الميت اللي اتشال.
// البصمات بقت جوه الـexe في 1.3.38، وطبقة الـindex.json على القرص بقت كود
// ميت جوه الـexe. اتشالت خالص في 1.3.39، والاختبار ده بيسقط لو رجعت.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeadScriptIndexCodeStaysGone(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	dead := []string{
		"func revertScript(",
		"func loadScriptIndex(",
		"func saveScriptIndex(",
		"func scriptsIndexPath(",
		"func scriptsDir(",
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, e := os.ReadFile(f)
		if e != nil {
			t.Fatal(e)
		}
		src := string(b)
		for _, d := range dead {
			if strings.Contains(src, d) {
				t.Fatalf("%s لسه فيه كود ميت: %s", f, d)
			}
		}
		if strings.Contains(src, `"index.json"`) {
			t.Fatalf("%s لسه بيقرا أو بيكتب index.json على القرص", f)
		}
	}
}
