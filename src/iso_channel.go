package main

// 1.4.12: أوامر تنزيل نسخة ويندوز من القناة.
// iso-start بياخد نفس معاملات الشات: النسخة (10 أو 11)، اللغة، والمكان.
// المكان لازم يكون اختيار صريح (D:\)، والمساحة بتتفحص قبل التنزيل.
// iso-progress قراءة فقط: النسبة والحجم.

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// parseIsoArg: "win=10 lang=Arabic dest=D:\" — كل حاجة اختيارية ما عدا المكان
// لما المستخدم يحدده. أي مفتاح غير معروف = رفض، مفيش تخمين.
func parseIsoArg(arg string) (edition, lang, dest string, err error) {
	edition = "11"
	for _, part := range strings.Fields(arg) {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			return "", "", "", fmt.Errorf("جزء غير مفهوم في الأمر: %s", part)
		}
		switch strings.ToLower(k) {
		case "win", "edition":
			if v != "10" && v != "11" {
				return "", "", "", errors.New("النسخة لازم تكون 10 أو 11")
			}
			edition = v
		case "lang":
			lang = v
		case "dest":
			dest = v
		default:
			return "", "", "", fmt.Errorf("مفتاح غير معروف: %s", k)
		}
	}
	return edition, lang, dest, nil
}

func isoStartCmd(arg string, now time.Time) (map[string]any, error) {
	edition, lang, dest, err := parseIsoArg(arg)
	if err != nil {
		return nil, err
	}
	if st := isoSnapshot(); st.Active && !st.Done {
		return map[string]any{"ok": false, "why": "في تنزيل شغال دلوقتي — استنى يخلص"}, nil
	}
	page := msWin11Page
	ed := msWin11Edition
	if edition == "10" {
		page, ed = "https://www.microsoft.com/en-us/software-download/windows10ISO", msWin10Edition
	}
	links, why := msFetchLinks(ed, page, lang)
	if why != "" {
		return map[string]any{"ok": false, "why": why, "open_page": page}, nil
	}
	pick := links[0]
	for _, l := range links {
		if strings.EqualFold(l.Arch, "x64") {
			pick = l
			break
		}
	}
	out, why := isoStart(edition, pick, dest)
	if why != "" {
		return map[string]any{"ok": false, "why": why}, nil
	}
	logEv("iso-start-channel", map[string]any{"edition": edition, "lang": pick.Lang})
	return out, nil
}
