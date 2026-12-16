//go:build !windows

package main

// 1.4.41: تشخيص تحديث ويندوز مالوش معنى على غير ويندوز.

func collectWUDiag() wuDiag {
	return wuDiag{Why: "التشخيص ده بيقرا من ويندوز بس"}
}
