//go:build !windows

package main

func probeInstall() (map[string]any, string) {
	return nil, "فحص الجهاز يعمل على ويندوز فقط"
}

func netCategory() ([]string, error) { return nil, nil }
