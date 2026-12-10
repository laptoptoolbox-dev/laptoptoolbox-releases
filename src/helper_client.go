package main

// عميل الجلسة في اللوحة: بيفتح الجلسة المرفوعة، بيوقّع الأوامر ويبعتها،
// وبيقفلها. اللوحة نفسها مابتترفعش — كل اللي بيرتفع هو الجلسة.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// helperSpawnHook: بيتبدّل في الاختبار. الحقيقي بيرفع العملية عبر UAC.
var helperSpawnHook func(single bool) error

// helperStart: بيطلب الرفع وينتظر ملف الجلسة. لو المستخدم رفض UAC أو الجلسة
// ماقامتش في الوقت المحدد، بيرجع خطأ صريح — مفيش «شكلها شغالة».
func helperStart(single bool, wait time.Duration) (helperSessionInfo, error) {
	clearHelperInfo()
	if helperSpawnHook == nil {
		return helperSessionInfo{}, errors.New("مفيش وسيلة لبدء الجلسة على النظام ده")
	}
	if err := helperSpawnHook(single); err != nil {
		return helperSessionInfo{}, err
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if info, ok := readHelperInfo(); ok {
			if helperLive(info, time.Now()) {
				return info, nil
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return helperSessionInfo{}, errors.New("الجلسة المرفوعة ماقامتش في الوقت المتوقع (يمكنك تكون رفضت نافذة الصلاحيات)")
}

// helperLive: الجلسة مكتوبة على القرص ووقتها لسه مخلصش.
func helperLive(info helperSessionInfo, now time.Time) bool {
	if info.Port <= 0 || info.Token == "" {
		return false
	}
	if info.Started != "" {
		if ts, err := time.Parse(time.RFC3339, info.Started); err == nil && info.Idle > 0 {
			if now.Sub(ts) > time.Duration(info.Idle)*time.Second {
				return false
			}
		}
	}
	return true
}

// helperPost: طلب واحد للجلسة بالتوكن. بيرجّع جسم الرد أو خطأ صريح.
func helperPost(info helperSessionInfo, path string, body any, timeout time.Duration) (map[string]any, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest("POST", "http://127.0.0.1:"+strconv.Itoa(info.Port)+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-LTB-Token", info.Token)
	c := &http.Client{Timeout: timeout}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("مش قادر أوصل للجلسة المرفوعة: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("رد الجلسة مش مفهوم (%d)", resp.StatusCode)
	}
	// أي رد مش 200 = رفض، وبيتحول لخطأ عشان المستدعي مايفترضش نجاح.
	if resp.StatusCode != http.StatusOK {
		why, _ := out["why"].(string)
		if why == "" {
			why = "الجلسة رفضت الطلب (كود " + strconv.Itoa(resp.StatusCode) + ")"
		}
		return out, errors.New(why)
	}
	return out, nil
}

// helperRunItem: بيوقّع أمر تنفيذ بند ويبعته للجلسة.
func helperRunItem(info helperSessionInfo, key []byte, item string, now time.Time) (map[string]any, error) {
	nonce, err := newHelperNonce()
	if err != nil {
		return nil, err
	}
	cmd := signHelperCmd(key, item, now, nonce)
	return helperPost(info, "/run", cmd, 15*time.Second)
}

// helperRemoveThreat: بيوقّع أمر إزالة تهديد برقمه ويبعته للجلسة.
// رقم التهديد بيدخل في النص الموقّع، فلو اتغير بعد التوقيع الجلسة بترفضه.
func helperRemoveThreat(info helperSessionInfo, key []byte, threatID int64, now time.Time) (map[string]any, error) {
	if threatID <= 0 {
		return nil, errors.New("معرّف التهديد غلط، فمفيش أمر اتبعت")
	}
	nonce, err := newHelperNonce()
	if err != nil {
		return nil, err
	}
	cmd := signHelperCmd(key, helperThreatItem(threatID), now, nonce)
	// الإزالة الحقيقية بترجع تقرا سجل Defender تاني، فالمهلة أطول من بند تنظيف.
	return helperPost(info, "/run", cmd, 60*time.Second)
}

// helperAsk: حالة الجلسة (الوقت الفاضل وعدد البنود).
func helperAsk(info helperSessionInfo) (map[string]any, error) {
	return helperPost(info, "/state", nil, 5*time.Second)
}

// helperClose: قفل فوري للجلسة.
func helperClose(info helperSessionInfo) error {
	if _, err := helperPost(info, "/close", nil, 5*time.Second); err != nil {
		return err
	}
	return nil
}
