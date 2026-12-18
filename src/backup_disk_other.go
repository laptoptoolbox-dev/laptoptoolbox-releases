//go:build !windows

package main

// samePhysicalDisk: على غير ويندوز مفيش قياس للقرص الفيزيائي، فبنقول «مش مقروء»
// بدل ما نخمّن. التحذير وقتها بيبقى العام (النسخة مش بتحمي من عطل الهارد).

func samePhysicalDisk(a, b string) (bool, bool) { return false, false }
