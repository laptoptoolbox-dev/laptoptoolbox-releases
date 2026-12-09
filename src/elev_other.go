//go:build !windows

package main

func isElevated() bool { return osGeteuid() == 0 }

// elevationReport: حالة الصلاحية + هل نعرفها أصلًا. الفشل = «مش عارف» بسبب،
// مش false ساكت — لأن false معناها «اتأكدنا إنه مش مرفوع».
func elevationReport() (bool, bool, string) { return osGeteuid() == 0, true, "" }
