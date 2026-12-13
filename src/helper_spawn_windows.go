//go:build windows

package main

// فتح الجلسة المرفوعة على ويندوز: طلب رفع واحد عبر UAC، والجلسة نفسها هي
// اللي بتشتغل بصلاحية عالية. اللوحة مابتترفعش.

import (
	"errors"
	"os"
)

func init() {
	helperSpawnHook = func(single bool) error {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		args := []string{helperFlag}
		if single {
			args = append(args, helperSingleFlag)
		}
		att, h := relaunchElevatedDetailed(exe, args)
		closeChildHandle(h)
		logEv("helper-spawn", map[string]any{"started": att.Started, "shellErr": att.ShellErr, "pid": att.Pid})
		if !att.Started {
			return errors.New(elevationMessage(att))
		}
		return nil
	}
}
