//go:build !windows

package main

// 1.4.28: على غير ويندوز مفيش توقيع Authenticode ولا dism — بنقولها صريحة
// بدل ما ندّعي إننا تحققنا أو ثبّتنا.

import "errors"

type msuInstallResult struct {
	Installed   bool
	Reboot      bool
	Why         string
	DismOut     string
	ProbeCode   int
	InstallCode int
	SafePath    string
}

func verifyMSUSignature(path string) (bool, error) {
	return false, errors.New("التحقق من توقيع تحديث ويندوز بيتم على ويندوز بس")
}

func installMSU(path, wantSHA string) (msuInstallResult, error) {
	return msuInstallResult{}, errors.New("تثبيت تحديث ويندوز بيتم على ويندوز بس")
}
