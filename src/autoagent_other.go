//go:build !windows

package main

// على غير ويندوز: مفيش قراءة لحالة الجهاز، فالمساعد المستقل مابيشتغلش تلقائيًا.
// بنقول ده بصراحة بدل ما نخمّن إن الجهاز سايب.

func idleSeconds() int { return 0 }

func onACPower() (bool, int, bool) { return false, 0, false }
