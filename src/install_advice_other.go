//go:build !windows

package main

// على غير ويندوز مفيش فحص جهاز حقيقي، فبنقول مش مقروء بدل ما نخترع أرقام.
func collectInstallAdvice() instAdvice {
	return buildAdvice(measurementsFrom(adviceSources{ProbeErr: "الفحص متاح على ويندوز بس"}))
}
