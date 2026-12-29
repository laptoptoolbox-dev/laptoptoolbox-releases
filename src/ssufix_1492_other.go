//go:build !windows

package main

// 1.4.92: خارج ويندوز لا يوجد تثبيت تحديثات نظام، ولا تُقدَّم قدرة كاذبة:
// ssuFixDefault تبقى فارغة، والمسار يرد بأن الإصلاح غير متاح على هذه المنصة.
// القراءة والمقارنة والتفسير تعمل في كل مكان (ssufix_1492.go).

// ssuPendingSSUKB: خارج ويندوز لا يوجد وكيل Windows Update.
func ssuPendingSSUKB() (string, error) { return "", nil }
