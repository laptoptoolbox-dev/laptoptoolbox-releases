package main

import "testing"

// اختبار انحدار للـrace اللي فشّل CI #8/#9/#10 على ويندوز:
// logEv() بيقرا مجلد البيانات من جوروتين القناة في نفس وقت ما حد بيغيّره.
// من غير القفل على مجلد البيانات الاختبار ده بيمسك race تحت -race.
func TestLogEvWhileDataDirChanges(t *testing.T) {
	old := dataDirPath()
	t.Cleanup(func() { setDataDir(old) })
	setDataDir(t.TempDir())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 40; i++ {
			logEv("race-probe", map[string]any{"i": i})
		}
	}()
	for i := 0; i < 40; i++ {
		setDataDir(t.TempDir())
	}
	<-done
}
