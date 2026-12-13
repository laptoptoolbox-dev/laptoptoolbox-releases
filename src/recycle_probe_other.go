//go:build !windows

package main

import "os"

// على غير ويندوز مفيش سلة محذوفات ولا SID — الفحص بيرجّع تقرير فاضي.
func openForDeleteWindows(string) error { return os.ErrInvalid }
func currentUserSID() string            { return "" }
