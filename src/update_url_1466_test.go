package main

// 1.4.66: عنوان المانيفست لازم https، والاستثناء الوحيد http على loopback
// لما LTB_UPDATE_ALLOW_HTTP=1 (للاختبار الآلي بس).

import "testing"

func TestUpdateURLAllowed(t *testing.T) {
	cases := []struct {
		url  string
		env  string
		want bool
	}{
		{"https://raw.githubusercontent.com/x/y/main/manifest.json", "", true},
		{"http://127.0.0.1:8080/manifest.json", "", false},
		{"http://127.0.0.1:8080/manifest.json", "1", true},
		{"http://localhost:8080/m.json", "1", true},
		{"http://10.0.0.5:8080/m.json", "1", false},
		{"http://evil.example/m.json", "1", false},
		{"ftp://127.0.0.1/m.json", "1", false},
	}
	for _, c := range cases {
		if c.env != "" {
			t.Setenv("LTB_UPDATE_ALLOW_HTTP", c.env)
		}
		if got := updateURLAllowed(c.url); got != c.want {
			t.Fatalf("updateURLAllowed(%q) مع env=%q رجّعت %v بدل %v", c.url, c.env, got, c.want)
		}
	}
}
