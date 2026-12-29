package main

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

// قناة أنيس (1.3.1): موضوعين على ntfy — واحد للأوامر (بنقراه) وواحد للنتايج
// (بنكتب فيه ملخص وبصمة بس). كل أمر لازم يكون موقّع بمفتاح التحديث نفسه، وعمره
// أقصاه ١٠ دقايق، والأوامر المسموحة قايمة مقفولة.
// ntfyBase: عنوان ntfy. متغيّر (مش ثابت) عشان الاختبارات تحط سيرفر وهمي مكانه.
var ntfyBase = "https://ntfy.sh"

const (
	// 1.3.8: مفيش موضوع ثابت ولا مفتاح ثابت في الكود.
	// الموضوع = بادئة + رمز عشوائي (٨ بايت) بيتولّد على الجهاز ويظهر على شاشته.
	// المفتاح العام بييجي من المانيفست الموقّع بـk1، والخاص عند أنيس في الخزنة بس.
	chanInPrefix  = "ltb-c-"
	chanOutPrefix = "ltb-r-"
	chanSuffixLen = 8
	// 1.4.19: 10 دقايق كانت قصيرة — المستخدم بيبص على الشاشة ويرجع يلاقي الأمر مات.
	cmdMaxAge    = 13 * time.Hour
	cmdClockSkew = 2 * time.Minute
	channelPoll  = 15 * time.Second
	channelHTTP  = 15 * time.Second
)

var reCmdID = regexp.MustCompile(`^[a-f0-9]{16,64}$`)

// reVer: شكل رقم النسخة في الأمر (1.4.91) — الشكل بيتفحص، والمطابقة الحرفية لأ.
var reVer = regexp.MustCompile(`^\d{1,3}\.\d{1,3}\.\d{1,3}$`)

// الأوامر المسموحة — مفيش غيرها. كلها قراءة ما عدا restart.
// 1.3.8: patch و config اتشالوا خالص لأنهم بيكتبوا ملف على القرص.
var allowedCmds = map[string]string{
	"ping":          "تأكيد أن القناة تعمل",
	"scan":          "فحص كامل للجهاز",
	"scan-detail":   "تفاصيل آخر فحص: أسماء القياسات التي فشلت ونوع الفشل، دون أي مسار أو اسم برنامج",
	"log":           "عدّاد أنواع أحداث السجل، دون أي نص",
	"diag":          "تشخيص كامل",
	"restart":       "إعادة تشغيل البرنامج",
	"detail":        "تفاصيل آخر فحص: أرقام مقيسة وفئات ثابتة، دون أي نص حر أو مسار أو اسم برنامج",
	"speed-list":    "قائمة بنود تسريع الجهاز الصادرة من الجهاز نفسه (قراءة فقط)",
	"clean-list":    "قائمة بنود التنظيف بالحجم والحالة (قراءة فقط)",
	"clean-last":    "نتيجة آخر تنفيذ تنظيف: أرقام وأسباب الفشل بالعربي، دون أي مسار (قراءة فقط)",
	"clean-skips":   "قايمة الملفات اللي ما اتمسحتش في آخر تنفيذ تنظيف: اسم الملف وحجمه وسببه، الأكبر الأول، بصفحات (قراءة فقط، اسم الملف فقط بلا مسار)",
	"recycle-probe": "فحص سلة المحذوفات: عدّ الملفات القابلة للمسح والمرفوضة وسبب كل رفض، دون أي مسار (قراءة فقط)",
	"space-top":     "أكبر المجلدات على قرص النظام بأحجامها (قراءة فقط، أسماء مجلدات فقط بلا مسارات)",
	"space":         "قياس المساحة الكامل في رد واحد: الفاضي على قرص النظام، خطة التفضية ببنودها وأحجامها، أكبر المجلدات، وسلة المحذوفات — قراءة فقط، JSON بالقيم",
	// 1.4.81: خطوات التفضية الكبيرة — قايمة قراءة، وتنفيذ بكارت موافقة.
	"reclaim-list":    "خطوات تفضية المساحة الكبيرة: الإسبات وMSOCache وملف الترحيل — الحجم المقاس وحالة كل خطوة (قراءة فقط)",
	"reclaim-verify":  "تحقق إعدادات ملف الترحيل: ond/onc/regd/regc من ويندوز والريجستري (قراءة فقط)",
	"ssu-diag":        "تشخيص كود 50: نسخة SSU المثبتة، المطلوب للحزمة، وهل يوجد SSU معلّق (قراءة فقط)",
	"reclaim-apply":   "تنفيذ خطوة تفضية واحدة بمعرّفها. بيقف على موافقة المستخدم على الشاشة، وبيرجّع المساحة قبل/بعد",
	"facts":           "أرقام الجهاز المطلقة: الرام كلها وفاضيها، كل قرص بحجمه وفاضيه، وعدد بنود بدء التشغيل (قراءة فقط، أرقام فقط بلا أي اسم برنامج)",
	"repair-list":     "قايمة بنود الإصلاح بحالتها (قراءة فقط، بأسماء البنود فقط)",
	"repair-apply":    "تنفيذ بند إصلاح واحد بمعرّفه من القايمة، مع تسجيل التراجع. بيقف على موافقة المستخدم على الشاشة",
	"iso-start":       "بدء تنزيل نسخة ويندوز الرسمية من مايكروسوفت على المكان اللي المستخدم حدده (D: افتراضيًا). بيقف على موافقة المستخدم",
	"iso-progress":    "تقدّم تنزيل نسخة ويندوز: النسبة والسرعة والمتبقي (قراءة فقط)",
	"selftest":        "آخر نتيجة فحص ذاتي على الجهاز (قراءة فقط)",
	"channel-state":   "حالة اتصال القناة من الجهاز نفسه (قراءة فقط)",
	"install-advice":  "قراءة جهازك لتسطيب ويندوز: النسخة، المعالج، TPM، Secure Boot، نوع القرص، المساحة (قراءة فقط)",
	"backup-start":    "نسخة احتياطية للمجلدات الشخصية في مكان يحدده المستخدم، بتحقق بالبصمة. بتكتب ملفات جديدة ومابتمسحش حاجة. بيقف على موافقة المستخدم على الشاشة",
	"backup-progress": "نتيجة آخر نسخة احتياطية: عدد الملفات والحجم وهل اتحققت (قراءة فقط، من غير أي مسار)",
	"lcu-start":       "تنزيل آخر تحديث تجميعي لويندوز 10 من كتالوج مايكروسوفت، التحقق من توقيعه، وتثبيته. بيقف على موافقة المستخدم على الشاشة، ومابيعملش ريستارت",
	"lcu-progress":    "حالة تحديث ويندوز: النسبة والحجم والمرحلة (قراءة فقط)",
	// 1.4.41: نقطة استعادة قبل أي تغيير، وتشخيص سبب رفض الحزمة — قراءة بس.
	"restore-enable":   "تفعيل حماية النظام على قرص النظام: قراءة سياسة المجموعة، Enable-ComputerRestore، وبعده vssadmin resize shadowstorage /maxsize=" + restoreMaxSizeEnv() + "% اللي بيحدد أقصى مساحة الظل بخمسة في المئة من حجم القرص، وتأكيد الأرقام من ويندوز. بيقف على موافقة المستخدم على الشاشة",
	"restore-point":    "نقطة استعادة نظام قبل أي تغيير. بتتعمل وتتأكد بالاسم والوقت. بيقف على موافقة المستخدم على الشاشة",
	"restore-progress": "حالة نقطة الاستعادة: اتعملت ولا لأ، واسمها ووقتها (قراءة فقط)",
	// 1.4.48: إصلاح مكوّنات ويندوز — خطوتين منفصلتين، كل واحدة بكارت موافقة.
	"dism-repair":          "إصلاح مكوّنات ويندوز: sfc /scannow (محلي) أو dism /online /cleanup-image /restorehealth (بيسحب من Windows Update ومحتاج نت). بيقف على موافقة المستخدم على الشاشة، ومابيعملش ريستارت",
	"dism-repair-progress": "حالة آخر خطوة إصلاح مكوّنات: المرحلة والكود والوقت (قراءة فقط)",
	// 1.4.51: مسار الإصلاح الذاتي كامل بضغطة واحدة — والتطبيق هو اللي بينفّذ.
	"repair-flow":          "إصلاح ذاتي بضغطة واحدة: نقطة استعادة (لو مفيش صالحة) ثم sfc /scannow ثم dism /online /cleanup-image /restorehealth، ويقف عند أول خطوة تفشل بسببها. مابيعملش ريستارت ومابيثبّتش تحديث",
	"repair-flow-progress": "حالة مسار الإصلاح الذاتي: الخطوة الحالية والنتايج وحالة شرط نقطة الاستعادة (قراءة فقط)",
	// 1.4.54: نتيجة آخر إصلاح/تحديث من السجل على القرص — قراءة بس.
	"repair-last": "نتيجة آخر إصلاح وآخر تحديث ويندوز من السجل المحفوظ: الخطوات والأكواد والحكم ووقت كل محاولة (قراءة فقط)",
	"update-diag": "تشخيص رفض تحديث ويندوز: كود ونص آخر محاولة، آخر Servicing Stack مثبت، وآخر أخطاء سجل ويندوز (قراءة فقط)",
	"speed-apply": "تنفيذ إيقاف/تشغيل بنود بدء تشغيل بمعرّفات صادرة من قائمة، وقابلة للتراجع",
	"clean-apply": "تنفيذ بنود تنظيف بمعرّفات صادرة من قائمة. الحذف نهائي، وبنود الحذف اللي مالهاش رجوع (زي سلة المحذوفات) ما بتتنفّذش من القناة",
	"clean-own":   "تنظيف المجلدات المقفولة جوه مجلد المؤقتات: أخذ ملكية ثم حذف نهائي — مش بيرجع — جوّه %TEMP% بس، مع تخطي أي حاجة اتعدّلت في آخر ساعة، ووقف كامل لو فيه تحديث شغال. بيقف على موافقة المستخدم على الشاشة",
	"update":      "تحديث ذاتي: قراءة المانيفست والتحقق منه وتنزيل النسخة الجديدة وتجهيز المساعد",
	// 1.4.32: لو اللوحة اتقفلت والبرنامج لسه شغال، أمر واحد يفتحها تاني على
	// الشاشة. مابيغيّرش حاجة على الجهاز — بيفتح نافذة بس.
	"panel": "فتح لوحة البرنامج على الشاشة (قراءة فقط، مابتغيّرش حاجة)",
}

// cmdTitles: الاسم العربي اللي بيظهر للمستخدم في تاب «التحكم من الهاتف».
// المعرّف التقني بيفضل ظاهر جنبه بخط صغير، لأنه هو اللي بيتكتب في واتساب.
var cmdTitles = map[string]string{
	"ping":                 "نبضة تأكيد",
	"scan":                 "فحص شامل",
	"scan-detail":          "تفاصيل آخر فحص",
	"log":                  "عدّاد أحداث السجل",
	"diag":                 "تشخيص كامل",
	"restart":              "إعادة تشغيل البرنامج",
	"detail":               "تفاصيل آخر فحص (أرقام)",
	"speed-list":           "قائمة بنود التسريع",
	"clean-list":           "قائمة بنود التنظيف",
	"clean-last":           "نتيجة آخر تنظيف",
	"clean-skips":          "قايمة الملفات المتخطاة",
	"recycle-probe":        "فحص سلة المحذوفات",
	"space-top":            "أكبر مجلدات القرص",
	"space":                "قياس المساحة الكامل",
	"reclaim-list":         "خطوات تفضية المساحة",
	"reclaim-verify":       "تحقق إعدادات ملف الترحيل",
	"ssu-diag":             "تشخيص كود 50",
	"reclaim-apply":        "تنفيذ خطوة تفضية",
	"facts":                "أرقام الجهاز",
	"repair-list":          "قايمة بنود الإصلاح",
	"repair-apply":         "تنفيذ بند إصلاح واحد",
	"iso-start":            "تنزيل نسخة ويندوز",
	"iso-progress":         "تقدّم تنزيل ويندوز",
	"selftest":             "الفحص الذاتي",
	"channel-state":        "حالة القناة",
	"install-advice":       "قراءة جهاز التسطيب",
	"backup-start":         "نسخة احتياطية",
	"backup-progress":      "نتيجة النسخة الاحتياطية",
	"lcu-start":            "تحديث ويندوز التجميعي",
	"lcu-progress":         "حالة تحديث ويندوز",
	"restore-enable":       "تفعيل حماية النظام",
	"restore-point":        "نقطة استعادة",
	"restore-progress":     "حالة نقطة الاستعادة",
	"dism-repair":          "إصلاح مكوّنات ويندوز",
	"dism-repair-progress": "حالة إصلاح المكوّنات",
	"repair-flow":          "إصلاح ذاتي بضغطة واحدة",
	"repair-flow-progress": "حالة الإصلاح الذاتي",
	"repair-last":          "نتيجة آخر إصلاح",
	"update-diag":          "تشخيص رفض التحديث",
	"speed-apply":          "تنفيذ بنود التسريع",
	"clean-apply":          "تنفيذ بنود التنظيف",
	"clean-own":            "تنظيف المجلدات المقفولة في المؤقتات",
	"update":               "تحديث البرنامج",
	"panel":                "فتح اللوحة",
}

// cmdTitle: الاسم العربي لأمر. أي أمر من غير اسم معروف بيرجع «أمر»، ومش بيرجع المعرّف الإنجليزي.
func cmdTitle(id string) string {
	if t := cmdTitles[id]; t != "" {
		return t
	}
	return "أمر"
}

// cmdItems: الأوامر بشكل جاهز للعرض — الاسم العربي الأول، والمعرّف التقني معاه،
// ونوع الأمر (قراءة ولا محتاج موافقة). مرتبة بالمعرّف.
func cmdItems() []map[string]any {
	ids := make([]string, 0, len(allowedCmds))
	for k := range allowedCmds {
		ids = append(ids, k)
	}
	sortStrings(ids)
	out := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, map[string]any{
			"id": id, "title": cmdTitle(id), "desc": allowedCmds[id], "ro": readOnly[id],
		})
	}
	return out
}

// readOnly: أوامر قراءة فقط، مابتغيّرش حاجة على الجهاز ولا على البرنامج.
// أي أمر تاني في allowedCmds لازم يمر على موافقة المستخدم على الشاشة قبل التنفيذ،
// ومفيش استثناء. الاختبارات: TestChannelCommandListsArePinned (القايمة مثبّتة
// بالاسم) و TestEveryChannelCommandIsClassified (أي أمر مسموح لازم يكون مصنّف
// في واحدة بس من القايمتين).
var readOnly = map[string]bool{
	"ping": true, "scan": true, "scan-detail": true, "log": true,
	"diag": true, "detail": true, "speed-list": true, "clean-list": true, "iso-progress": true,
	"clean-last": true, "clean-skips": true, "recycle-probe": true, "space-top": true,
	"facts": true, "repair-list": true, "selftest": true, "channel-state": true,
	"space": true,
	// 1.4.81: قايمة خطوات التفضية — قراءة بس (التنفيذ reclaim-apply بكارت).
	"reclaim-list":   true,
	"reclaim-verify": true, // 1.4.91: قراءة إعدادات ملف الترحيل
	"ssu-diag":       true, // 1.4.92: تشخيص كود 50 — قراءة بس
	"install-advice": true,
	// 1.4.26: نتيجة آخر نسخة احتياطية — قراءة من الحالة المحفوظة، مابتغيّرش حاجة.
	"backup-progress": true,
	// 1.4.28: حالة تحديث ويندوز — قراءة حالة بس.
	"lcu-progress": true,
	// 1.4.41: حالة نقطة الاستعادة وتشخيص رفض التحديث — قراءة بس.
	"restore-progress": true,
	// 1.4.48: حالة إصلاح المكوّنات — قراءة حالة بس.
	"dism-repair-progress": true,
	// 1.4.51: حالة مسار الإصلاح — قراءة حالة بس.
	"repair-flow-progress": true,
	// 1.4.54: نتيجة آخر إصلاح من السجل — قراءة بس.
	"repair-last": true,
	"update-diag": true,
	// 1.4.32: فتح اللوحة — مابيغيّرش حاجة على الجهاز، ومحتاجه بالظبط لما
	// اللوحة تقفل والبرنامج يفضل شغال.
	"panel": true,
}

// approvalCmds: أوامر بتغيّر حاجة — كلها بتمر على مسار الموافقة على الشاشة.
var approvalCmds = map[string]bool{
	"restart": true, "speed-apply": true, "clean-apply": true, "update": true, "iso-start": true,
	// 1.4.61: أخذ ملكية وحذف — موافقة على الشاشة إلزامية.
	"clean-own":    true,
	"repair-apply": true,
	// 1.4.81: خطوات التفضية الكبيرة — موافقة على الشاشة إلزامية.
	"reclaim-apply": true,
	// 1.4.26: النسخة الاحتياطية بتكتب ملفات — موافقة على الشاشة إلزامية.
	"backup-start": true,
	// 1.4.28: تثبيت تحديث ويندوز بيغيّر النظام — موافقة على الشاشة إلزامية.
	"lcu-start": true,
	// 1.4.41: نقطة الاستعادة بتغيّر حالة النظام — موافقة على الشاشة إلزامية.
	"restore-point": true,
	// 1.4.44: تفعيل حماية النظام بيغيّر إعداد في ويندوز — موافقة على الشاشة إلزامية.
	"restore-enable": true,
	// 1.4.48: إصلاح مكوّنات ويندوز بيغيّر ملفات النظام — موافقة على الشاشة إلزامية.
	"dism-repair": true,
	// 1.4.51: مسار الإصلاح بيغيّر ملفات النظام — موافقة على الشاشة إلزامية.
	"repair-flow": true,
}

// cmdNeedsApproval: كل أمر مش في readOnly محتاج موافقة، حتى لو محدش صنّفه.
func cmdNeedsApproval(cmd string) bool { return !readOnly[cmd] }

// mutating: مشتقة من readOnly — أي أمر مش قراءة. محفوظة باسمها عشان
// الاختبارات والقراء يلاقوا نفس الاسم، ومابتتكتبش بإيد لوحدها.
var mutating = func() map[string]bool {
	m := map[string]bool{}
	for k := range allowedCmds {
		if !readOnly[k] {
			m[k] = true
		}
	}
	return m
}()

var (
	pendMu    sync.Mutex
	pendings  = map[string]*command{}
	pendHash  = map[string]string{}
	pendOrder []string
)

// clearPending: القفل بيلغي كل اللي مستني موافقة — مفيش أمر قديم يتنفّذ بعد الفتح.
func clearPending() int {
	pendMu.Lock()
	defer pendMu.Unlock()
	n := len(pendings)
	pendings = map[string]*command{}
	pendHash = map[string]string{}
	pendOrder = nil
	return n
}

// آخر أمر منتهي من غير تنفيذ — بيتعرض في اللوحة بدل ما يختفي.
var (
	expiredMu   sync.Mutex
	expiredCmd  string
	expiredWhen string
)

func noteExpiredCmd(cmd, when string) {
	expiredMu.Lock()
	expiredCmd, expiredWhen = cmd, when
	expiredMu.Unlock()
}

// expiredNote: (اسم الأمر، وقته) لآخر أمر منتهي من غير تنفيذ.
func expiredNote() (string, string) {
	expiredMu.Lock()
	defer expiredMu.Unlock()
	return expiredCmd, expiredWhen
}

// expiredLine: سطر عربي واضح.
func expiredLine() string {
	cmd, when := expiredNote()
	if cmd == "" {
		return ""
	}
	at := when
	if t, err := time.Parse(time.RFC3339, when); err == nil {
		at = t.Local().Format("2006-01-02 15:04")
	}
	return "آخر أمر منتهي من غير تنفيذ: " + cmdTitle(cmd) + " (" + at + ") — منتهي، مش منفّذ. لو لسه مطلوب، ابعته تاني."
}

// pendingCount (1.4.53): عدد الأوامر المستنية موافقة على الشاشة، بعد تنضيف المنتهي.
func pendingCount() int {
	pendMu.Lock()
	defer pendMu.Unlock()
	purgeExpiredPendingLocked(time.Now())
	return len(pendings)
}

func queueApproval(c *command) {
	pendMu.Lock()
	defer pendMu.Unlock()
	purgeExpiredPendingLocked(time.Now())
	pendings[c.ID] = c
	pendHash[c.ID] = cmdHash(c)
	pendOrder = append(pendOrder, c.ID)
	// 1.3.57: أمر مستني موافقة واللوحة مقفولة = مفيش أي حاجة على الشاشة.
	// بنفتح اللوحة بنفسنا على الأمر المستني بدل ما يفضل مستني في صمت.
	go notifyPendingCommand()
	if len(pendOrder) > 50 {
		delete(pendings, pendOrder[0])
		delete(pendHash, pendOrder[0])
		pendOrder = pendOrder[1:]
	}
}

// notifyPendingCommand (1.3.57): أمر محتاج موافقة، واللوحة مش مفتوحة، فمفيش
// أي إشارة على الشاشة. بنفتح اللوحة على الأمر المستني. لو اللوحة مفتوحة
// (نبضها حديث) مفيش أي حاجة بنعملها، ومابنفتحش أكتر من مرة كل ٥ دقايق.
var (
	pendingNotifyMu   sync.Mutex
	pendingNotifyLast time.Time
)

func notifyPendingCommand() {
	if lp := lastPing.Load(); lp > 0 && time.Since(time.Unix(0, lp)) < 20*time.Second {
		return
	}
	pendingNotifyMu.Lock()
	if !pendingNotifyLast.IsZero() && time.Since(pendingNotifyLast) < 5*time.Minute {
		pendingNotifyMu.Unlock()
		return
	}
	pendingNotifyLast = time.Now()
	pendingNotifyMu.Unlock()
	port := panelPort
	if port <= 0 {
		return
	}
	ok := openPanel(fmt.Sprintf("http://127.0.0.1:%d/t/%s", port, newTicket()))
	logEv("pending-notify", map[string]any{"opened": ok})
}

// purgeExpiredPendingLocked: أي أمر معلّق عدّى وقته بيتشال من القايمة.
// من غير ده الأمر بيفضل معروض للمستخدم بعد ما توقيعه بقى منتهي.
func purgeExpiredPendingLocked(now time.Time) int {
	n := 0
	keep := pendOrder[:0]
	for _, id := range pendOrder {
		c := pendings[id]
		if c == nil {
			delete(pendHash, id)
			continue
		}
		exp, err := time.Parse(time.RFC3339, c.Expires)
		if err != nil || !now.Before(exp) {
			// 1.4.53: الأمر المنتهي مايختفيش في صمت — بيتسجل «منتهي، مش منفّذ»
			// وبيظهر في اللوحة. مفيش تنفيذ صامت ومفيش إخفاء.
			if c != nil && c.Cmd != "" {
				noteExpiredCmd(c.Cmd, c.Expires)
				logEv("cmd-expired", map[string]any{"cmd": c.Cmd, "id": id, "at": c.Expires})
			}
			delete(pendings, id)
			delete(pendHash, id)
			n++
			continue
		}
		keep = append(keep, id)
	}
	pendOrder = keep
	return n
}

// purgeExpiredPending: نفس الحاجة من بره القفل.
func purgeExpiredPending(now time.Time) int {
	pendMu.Lock()
	defer pendMu.Unlock()
	return purgeExpiredPendingLocked(now)
}

// pendingHashOf: البصمة اللي الموافقة لازم تكون مربوطة بيها.
func pendingHashOf(id string) string {
	pendMu.Lock()
	defer pendMu.Unlock()
	return pendHash[id]
}

func takePending(id string) *command {
	pendMu.Lock()
	defer pendMu.Unlock()
	c := pendings[id]
	delete(pendings, id)
	return c
}

// pendingItemNames: أسماء البنود اللي الأمر هيمسّها، من المعرّفات الصادرة على الجهاز نفسه.
// ده للعرض على شاشته بس؛ الاسم مابيطلعش على القناة.
func pendingItemNames(c *command) []string {
	ids, err := parseApplyIDs(c.Arg, reApplyID)
	if err != nil || len(ids) == 0 {
		return []string{"(بدون بنود محددة)"}
	}
	now := time.Now()
	out := []string{}
	for _, id := range ids {
		t, ok := issueGet(id, now)
		if !ok {
			out = append(out, "بند غير معروف أو انتهت صلاحيته ("+id+")")
			continue
		}
		out = append(out, t.Label)
	}
	return out
}

// pendingPreview: البنود بالاسم اللي هيتمسّها، وكارت الموافقة بيعرض ده.
func pendingPreview(c *command) string {
	switch c.Cmd {
	case "restart":
		return "إعادة تشغيل البرنامج. أي عمل جارٍ سيتوقف لحظة."
	case "speed-apply":
		return "بنود بدء التشغيل: " + strings.Join(pendingItemNames(c), "، ")
	case "clean-apply":
		return "حذف نهائي ومش بيرجع: " + strings.Join(pendingItemNames(c), "، ")
	case "clean-own":
		return "تنظيف المجلدات المقفولة في مجلد المؤقتات: أخذ ملكية ثم حذف، جوّه %TEMP% بس، وبلا أي حاجة اتعدّلت في آخر ساعة"
	case "update":
		return "تحديث البرنامج: قراءة المانيفست والتحقق من توقيعه، وتنزيل النسخة الجديدة، وتجهيز المساعد."
	case "backup-start":
		return "نسخة احتياطية للمجلدات الشخصية (سطح المكتب، المستندات، الصور، الفيديو، الموسيقى، التنزيلات) في مكان تحدده أنت. بتحمي من خطر الترقية."
	case "lcu-start":
		return "تنزيل آخر تحديث تجميعي لويندوز 10 (KB" + lcuKBArg(c.Arg) + ") من كتالوج مايكروسوفت، والتحقق من توقيعه، وتثبيته. التنزيل حوالي ١ جيجا، والتثبيت ممكن ياخد نص ساعة."
	case "restore-point":
		return "نقطة استعادة نظام قبل أي تغيير. البرنامج بيتأكد إنها اتعملت فعلًا وبيرجّع اسمها ووقتها. مابيغيّرش أي إعداد، وممكن تاخد دقيقة."
	case "repair-flow":
		return "إصلاح ذاتي بضغطة واحدة: نقطة استعادة نظام (لو مفيش نقطة صالحة في تشغيل الويندوز الحالي)، وبعدها فحص وإصلاح ملفات النظام sfc /scannow، وبعدها إصلاح مخزن المكوّنات dism /online /cleanup-image /restorehealth اللي بيسحب من Windows Update فمحتاج نت. المدة المتوقعة من نص ساعة لساعة ونص، ومفيش ريستارت تلقائي، ومفيش تحديث ويندوز بيتثبّت في المسار ده. ولو أي خطوة فشلت بيقف ويقول اسمها وسببها."
	case "dism-repair":
		if step, err := dismRepairArg(c.Arg); err == nil && step == dismStepSFC {
			return "فحص وإصلاح ملفات نظام ويندوز (sfc /scannow). بياخد ١٠–٢٠ دقيقة، مابيحتاجش نت، ومابيعملش ريستارت. مابيمسحش أي ملف من ملفاتك."
		}
		return "إصلاح مخزن مكوّنات ويندوز (dism /online /cleanup-image /restorehealth). بيسحب ملفات الإصلاح من Windows Update، فمحتاج اتصال بالإنترنت، وبياخد ١٥–٤٠ دقيقة. مابيعملش ريستارت، ومابيمسحش أي ملف من ملفاتك."
	case "reclaim-apply":
		a, ok := reclaimFind(c.Arg)
		if !ok {
			return "خطوة تفضية غير معروفة."
		}
		size := "الحجم مش مقاس"
		if b, m, _ := reclaimMeasure(a.ID); m {
			size = "الحجم " + fmtB(float64(b))
		}
		return a.Name + " — " + size + ". " + a.Warn
	case "restore-enable":
		return "تفعيل حماية النظام على القرص C عشان نقدر نعمل نقطة استعادة: Enable-ComputerRestore، وبعده vssadmin resize shadowstorage /for=C: /on=C: /maxsize=" + restoreMaxSizeEnv() + "% اللي بيحدد أقصى مساحة الظل ٥٪ من حجم القرص. مابيمسحش أي ملف."
	}
	return c.Cmd
}

// pendingContent: المحتوى الكامل اللي هيتنفّذ بالحرف — مش ملخص.
func pendingContent(c *command) string {
	switch c.Cmd {
	case "restart":
		return "إعادة تشغيل البرنامج (الأمر: restart)"
	case "speed-apply":
		return "هتتغيّر حالة البنود دي في بدء التشغيل (إيقاف/تشغيل): " + strings.Join(pendingItemNames(c), "، ") + ". والتغيير قابل للتراجع من تاب «تسريع الجهاز»."
	case "clean-apply":
		return "هتتحذف ملفات البنود دي نهائيًا من القرص: " + strings.Join(pendingItemNames(c), "، ") + ". الحذف نهائي ومش بيرجع للسلة، ومفيش استرجاع من البرنامج."
	case "update":
		return "تحديث البرنامج (الأمر: update): تحقق من توقيع المانيفست، تنزيل النسخة، تجهيز المساعد."
	case "backup-start":
		return "نسخة احتياطية على: " + backupDestArg(c.Arg) + " (الأمر: backup-start). النسخ بيكتب ملفات في مجلد جديد باسم فيه الوقت، ومابيمسحش ومابيغيّرش أي ملف موجود."
	case "lcu-start":
		return "هيتنزّل تحديث مايكروسوفت الرسمي KB" + lcuKBArg(c.Arg) + " (حوالي ١ جيجا)، وهيتحقق من توقيعه (لازم توقيع مايكروسوفت صالح). " +
			"التثبيت محتاج البرنامج يشتغل بصلاحية مدير: لو مش مرفوع، الأمر هيقولك ودوس «ارفع الصلاحية» وأعد الأمر، والملف اللي اتنزّل هيتستخدم من غير تنزيل تاني. " +
			"التثبيت مابيعملش ريستارت تلقائي، والريستارت قرارك. وبعد نجاح التثبيت البرنامج بيمسح ملف التحديث اللي نزّله هو — مابيمسحش أي ملف بتاعك."
	case "restore-point":
		return "هتتعمل نقطة استعادة نظام باسم فيه نسخة البرنامج والوقت (الأمر: restore-point)، وبعدها البرنامج بيقرا النقاط من ويندوز ويتأكد إن النقطة دي موجودة فعلًا. " +
			"لو حماية النظام مقفولة أو ويندوز رفض، البرنامج بيقول السبب بالعربي ومبيعملش أي خطوة تانية. مفيش أي إعداد في ويندوز بيتغيّر."
	case "repair-flow":
		return "هيتنفّذ الإصلاح كامل جوه البرنامج بالترتيب: (١) نقطة استعادة لو مفيش نقطة صالحة في تشغيل الويندوز الحالي، (٢) sfc /scannow على ملفات النظام، (٣) dism /online /cleanup-image /restorehealth لمخزن المكوّنات — والخطوة (٣) بتسحب ملفات الإصلاح من Windows Update فمحتاج اتصال بالإنترنت، والبرنامج بيتأكد من النت قبل ما يبدأها. المدة المتوقعة من نص ساعة لساعة ونص على القرص ده. مفيش ريستارت تلقائي، ومفيش أي ملف من ملفاتك بيتمسح، ومفيش تحديث ويندوز بيتثبّت هنا. لو خطوة فشلت، المسار بيقف ويقول اسمها وسببها بالعربي، ومابيكمّلش."
	case "reclaim-apply":
		a, ok := reclaimFind(c.Arg)
		if !ok {
			return "خطوة تفضية غير معروفة (الأمر: reclaim-apply)"
		}
		line := "هيتنفّذ: " + a.Name + ". " + a.Warn
		if a.WritesD {
			line += " وده البند الوحيد اللي بيكتب على D."
		} else {
			line += " ومفيش أي كتابة على D."
		}
		if a.NeedsReboot {
			line += " التغيير مابياخدش مفعول غير بعد ريستارت."
		}
		line += " وبعد التنفيذ البرنامج بيرجّع المساحة قبل/بعد."
		return line
	case "dism-repair":
		if step, err := dismRepairArg(c.Arg); err == nil && step == dismStepSFC {
			return "هيتنفّذ sfc /scannow على ويندوز: بيفحص ملفات النظام ويصلّح التالف منها من النسخة المحلية على القرص. مابيحتاجش إنترنت، ومابيعملش ريستارت. " +
				"وممكن ياخد ١٠–٢٠ دقيقة، والنتيجة هتوصّل بالكود ونص نتيجته."
		}
		return "هيتنفّذ dism /online /cleanup-image /restorehealth: بيصلّح مخزن مكوّنات ويندوز، وبيسحب ملفات الإصلاح من Windows Update — يعني محتاج اتصال بالإنترنت. " +
			"البرنامج بيتأكد من النت الأول وبيقف قبل ما يبدأ لو مفيش اتصال. المدة المتوقعة ١٥–٤٠ دقيقة، ومفيش ريستارت تلقائي، ومفيش أي ملف من ملفاتك بيتمسح."
	case "restore-enable":
		return "هيتقري الأول سياسة المجموعة (DisableSR و DisableConfig) — لو الحماية مقفولة بسياسة، البرنامج بيقف ويقول القيم بالحرف من غير ما يلمس حاجة. " +
			"لو مفيش سياسة، بيحصل خطوتين: (١) Enable-ComputerRestore على القرص C، (٢) vssadmin resize shadowstorage /for=C: /on=C: /maxsize=" + restoreMaxSizeEnv() + "% اللي بيحدد أقصى مساحة الظل على C بخمسة في المئة من حجم القرص. " +
			"وبعدها البرنامج بيقرا الأقصى والمخصص من ويندوز نفسه ويتأكد إن الأقصى أكبر من صفر. " +
			"مابيمسحش أي ملف، ومابيغيّرش أي إعداد تاني غير الاتنين دول."
	}
	return c.Cmd
}

// pendingItems: بنود الأمر المعلّق كقائمة، عشان كارت الموافقة يعرضهم في جدول
// واحد بدل سطر أسماء. الحجم مش هنا — قياسه بياخد وقت، والكارت بيقيسه لما يتفتح.
func pendingItems(c *command) []map[string]any {
	ids, err := parseApplyIDs(c.Arg, reApplyID)
	if err != nil || len(ids) == 0 {
		return nil
	}
	now := time.Now()
	out := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		t, ok := issueGet(id, now)
		if !ok {
			continue
		}
		it := map[string]any{"id": id, "name": t.Label, "kind": t.Kind}
		if t.Kind == "clean" {
			if ci, ok := findItem(t.Key); ok {
				// اللي مالهاش رجوع بتتعرض في الكارت لوحدها، ومابتتدخلش في «نفّذ المحدد».
				it["irreversible"] = ci.Strong || ci.Special == "recycle"
				it["admin"] = ci.Admin
				it["note"] = ci.Note
			}
		}
		out = append(out, it)
	}
	return out
}

// batchCmd: أوامر بتتنفّذ على مجموعة بنود، فكارت الموافقة بيعرضهم في جدول واحد.
func batchCmd(cmd string) bool { return cmd == "clean-apply" || cmd == "speed-apply" }

// chosenSubset: البنود اللي المستخدم سابها مختارة في كارت الموافقة.
// القاعدة الأمنية: مجموعة جزئية من بنود الأمر المعلّق نفسه، وكل بند لسه صادر
// وصالح، ومفيش بند مالوش رجوع — ده بيتطلب بموافقة لوحده.
func chosenSubset(c *command, want []string, now time.Time) (string, string) {
	if !batchCmd(c.Cmd) {
		return "", "الاستبعاد بيتعمل على أوامر التنفيذ بس"
	}
	orig, err := parseApplyIDs(c.Arg, reApplyID)
	if err != nil || len(orig) == 0 {
		return "", "الأمر المعلّق مفيش فيه بنود"
	}
	inSet := make(map[string]bool, len(orig))
	for _, id := range orig {
		inSet[id] = true
	}
	chosen := make([]string, 0, len(want))
	seen := map[string]bool{}
	for _, id := range want {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if !inSet[id] {
			return "", "بند مش من ضمن الأمر المعلّق — الأمر كله اترفض ومفيش أي تنفيذ"
		}
		t, ok := issueGet(id, now)
		if !ok {
			return "", "بند انتهت صلاحيته — الأمر كله اترفض ومفيش أي تنفيذ"
		}
		if t.Kind == "clean" {
			if ci, ok := findItem(t.Key); ok && (ci.Strong || ci.Special == "recycle") {
				return "", "بند مالهوش رجوع لازم موافقة لوحده: " + ci.Name
			}
		}
		chosen = append(chosen, id)
	}
	if len(chosen) == 0 {
		return "", "مفيش بند مختار"
	}
	return strings.Join(chosen, ","), ""
}

// pendingGet: قراءة أمر معلّق من غير ما يتشال من القايمة (للعرض والقياس).
func pendingGet(id string) *command {
	pendMu.Lock()
	defer pendMu.Unlock()
	purgeExpiredPendingLocked(time.Now())
	return pendings[id]
}

func chanPendingList() []map[string]any {
	pendMu.Lock()
	defer pendMu.Unlock()
	purgeExpiredPendingLocked(time.Now())
	out := []map[string]any{}
	for _, id := range pendOrder {
		c := pendings[id]
		if c == nil {
			continue
		}
		row := map[string]any{
			"id": c.ID, "cmd": c.Cmd, "arg": c.Arg, "title": cmdTitle(c.Cmd),
			"hash":    pendHash[id],
			"expires": c.Expires,
			"preview": pendingPreview(c),
			"content": pendingContent(c),
		}
		// 1.4.6: أوامر المجموعة بتيجي ببنودها، عشان كارت واحد يعرضهم كلهم
		// بمربع اختيار لكل بند بدل ما المستخدم يلف على شاشات.
		if batchCmd(c.Cmd) {
			row["batch"] = true
			row["items"] = pendingItems(c)
		}
		out = append(out, row)
	}
	return out
}

type command struct {
	ID      string `json:"id"`
	Cmd     string `json:"cmd"`
	Arg     string `json:"arg,omitempty"`
	Data    string `json:"data,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Dev     string `json:"dev,omitempty"`
	Ver     string `json:"ver"`
	Issued  string `json:"issued"`
	Expires string `json:"expires"`
	Sig     string `json:"sig"`
}

// cmdHash: بصمة الأمر كامل — الموافقة بتتربط بالبصمة دي، ومفيش تنفيذ لو اتغيّرت.
func cmdHash(c *command) string {
	sum := sha256.Sum256([]byte(c.canonical()))
	return hex.EncodeToString(sum[:])
}

func constEq(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// deviceID: معرّف ثابت للجهاز ده — الأمر بيتوجّه لجهاز واحد بالاسم.
var (
	devOnce sync.Once
	devID   string
)

func deviceID() string {
	devOnce.Do(func() {
		p := filepath.Join(dataDirPath(), "device-id.txt")
		if b, err := os.ReadFile(p); err == nil {
			if v := strings.TrimSpace(string(b)); len(v) >= 16 {
				devID = v
				return
			}
		}
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err != nil {
			devID = ""
			return
		}
		devID = hex.EncodeToString(buf)
		_ = os.WriteFile(p, []byte(devID), 0o600)
	})
	return devID
}

func (c *command) canonical() string {
	var b strings.Builder
	w := func(k, v string) {
		b.WriteString(k)
		b.WriteString(":")
		b.WriteString(strconv.Itoa(len(v)))
		b.WriteString(":")
		b.WriteString(v)
		b.WriteString("\n")
	}
	b.WriteString("ltb-cmd-v1\n")
	w("id", c.ID)
	w("cmd", c.Cmd)
	w("arg", c.Arg)
	w("data", c.Data)
	w("sha256", strings.ToLower(c.SHA256))
	w("size", strconv.FormatInt(c.Size, 10))
	w("dev", c.Dev)
	w("ver", c.Ver)
	w("issued", c.Issued)
	w("expires", c.Expires)
	return b.String()
}

// verifyCommand: كل شرط لازم يعدّي، وأي رفض بيتسجل.
func verifyCommand(c *command, now time.Time) error {
	if c == nil {
		return errors.New("أمر فاضي")
	}
	if !reCmdID.MatchString(c.ID) {
		return errors.New("معرّف أمر غير صالح")
	}
	if _, ok := allowedCmds[c.Cmd]; !ok {
		return fmt.Errorf("أمر غير مسموح: %q", c.Cmd)
	}
	// 1.4.91: ممنوع مطابقة النسخة بالحرف. كانت بتخلي أي أمر جاي من نسخة
	// مختلفة يترفض في صمت (ده اللي عمل سكوت الليلة كلها). الأمان مش هنا:
	// التوقيع + معرّف الجهاز + الانتهاء + منع التكرار هما اللي بيحميّوا.
	if !reVer.MatchString(strings.TrimSpace(c.Ver)) {
		return errors.New("نسخة الأمر غير صالحة")
	}
	// أ٣ (مراجعة أنيسة): معرّف الجهاز إلزامي في كل أمر، مش أوامر التغيير بس.
	// قبل كده أمر قراءة موقّع واحد كان بيمشي على أي جهاز لمدة ١٠ دقايق.
	if c.Dev == "" {
		if cmdNeedsApproval(c.Cmd) {
			return errors.New("أمر تغيير دون معرّف الجهاز، مرفوض")
		}
		return errors.New("أمر دون معرّف الجهاز، مرفوض")
	}
	if !constEq(c.Dev, deviceID()) {
		return errors.New("الأمر موجّه لجهاز آخر")
	}
	iss, err1 := time.Parse(time.RFC3339, c.Issued)
	exp, err2 := time.Parse(time.RFC3339, c.Expires)
	if err1 != nil || err2 != nil {
		return errors.New("وقت الأمر غير صالح")
	}
	if exp.Sub(iss) > cmdMaxAge || exp.Sub(iss) < 0 {
		return errors.New("عمر الأمر أطول من المسموح")
	}
	if now.After(exp) {
		// 1.4.53: رسالة صريحة بدل الرفض الغامض — الأمر بيعدّي وقته والبرنامج مقفول.
		return errors.New("الأمر ده عدّى وقته قبل ما البرنامج يفتح — ابعته تاني")
	}
	if now.Before(iss.Add(-cmdClockSkew)) {
		return errors.New("الأمر من المستقبل")
	}
	sig, err := base64.StdEncoding.DecodeString(c.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("توقيع الأمر تالف")
	}
	pubB64, perr := chanPubKey()
	if perr != nil || pubB64 == "" {
		return errors.New("مفتاح القناة غير مضبوط على الجهاز")
	}
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("المفتاح العام تالف")
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), []byte(c.canonical()), sig) {
		return errors.New("توقيع الأمر غير مطابق")
	}
	return nil
}

// ---- حالة القناة ----

var (
	chanMu        sync.Mutex
	chanSeen      = map[string]bool{}
	chanSeenOrder []string
	chanLastID    string
	chanLastErr   string
	chanLastAt    time.Time
	chanStop      chan struct{}
	chanDone      chan struct{}
)

var cfgMu sync.Mutex

// channelEnabled: القناة مقفولة افتراضيًا، والفتح بقرار المستخدم من الواجهة بس.
// 1.4.19: القناة مفتوحة إلا لو المستخدم قفلها بنفسه.
func channelEnabled() bool {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	return !appCfg.ChannelOff
}

func setChannelOn(on bool) {
	cfgMu.Lock()
	appCfg.ChannelOff = !on
	appCfg.ChannelOn = nil
	cfgMu.Unlock()
	saveConfig()
}

// channelBootLog: سطر واحد عند كل إقلاع يقول حالة القناة — بدل التخمين.
func channelBootLog() {
	on := channelEnabled()
	hasID := chanTopic() != ""
	logEv("channel-boot", map[string]any{"on": on, "topic": hasID, "ver": version})
}

// afterUpdatePath: علامة إن النسخة دي قامت بعد تحديث (1.4.90).
func afterUpdatePath() string { return filepath.Join(dataDirPath(), "after-update.txt") }

// writeAfterUpdateMarker: بتتكتب بعد تثبيت ناجح، وبتتمسح أول نبضة ناجحة.
func writeAfterUpdateMarker(v string) {
	if strings.TrimSpace(v) == "" {
		return
	}
	_ = os.MkdirAll(dataDirPath(), 0o700)
	_ = os.WriteFile(afterUpdatePath(), []byte(strings.TrimSpace(v)), 0o600)
}

// afterUpdateVersion: النسخة اللي جيت بعدها، أو فاضي.
func afterUpdateVersion() string {
	b, err := os.ReadFile(afterUpdatePath())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// clearAfterUpdateMarker: أول نبضة ناجحة بعد التحديث بتقفل العلامة وتسجّل السطر.
func clearAfterUpdateMarker() {
	v := afterUpdateVersion()
	if v == "" {
		return
	}
	_ = os.Remove(afterUpdatePath())
	logEv("channel-after-update", map[string]any{"ver": v, "now": version})
}

func seenPath() string   { return filepath.Join(dataDirPath(), "channel-seen.json") }
func cursorPath() string { return filepath.Join(dataDirPath(), "channel-cursor.txt") }

func loadChannelState() {
	chanMu.Lock()
	defer chanMu.Unlock()
	if b, err := os.ReadFile(seenPath()); err == nil {
		var ids []string
		if json.Unmarshal(b, &ids) == nil {
			for _, id := range ids {
				chanSeen[id] = true
			}
			chanSeenOrder = ids
		}
	}
	if b, err := os.ReadFile(cursorPath()); err == nil {
		chanLastID = strings.TrimSpace(string(b))
	}
}

func rememberSeen(id string) {
	chanMu.Lock()
	defer chanMu.Unlock()
	chanSeen[id] = true
	// الترتيب محفوظ: الأقدم بيتشال الأول، مش عشوائي من الـmap.
	chanSeenOrder = append(chanSeenOrder, id)
	for len(chanSeenOrder) > 500 {
		old := chanSeenOrder[0]
		chanSeenOrder = chanSeenOrder[1:]
		delete(chanSeen, old)
	}
	if b, err := json.Marshal(chanSeenOrder); err == nil {
		_ = os.WriteFile(seenPath(), b, 0o600)
	}
}

// markSeenIfNew: الفحص والتسجيل في نفس القفل. قبل كده كانوا قفلين منفصلين،
// فحلقتين سحب كانوا ممكن ينفّذوا نفس الأمر مرتين.
func markSeenIfNew(id string) bool {
	chanMu.Lock()
	defer chanMu.Unlock()
	if chanSeen[id] {
		return false
	}
	chanSeen[id] = true
	chanSeenOrder = append(chanSeenOrder, id)
	for len(chanSeenOrder) > 500 {
		old := chanSeenOrder[0]
		chanSeenOrder = chanSeenOrder[1:]
		delete(chanSeen, old)
	}
	if b, err := json.Marshal(chanSeenOrder); err == nil {
		_ = os.WriteFile(seenPath(), b, 0o600)
	}
	return true
}

// chanHeartbeat: بيقول للمراقبة إن الحلقة لسه شغالة وهي جوه أمر طويل،
// عشان الحارس مايعتبرهاش واقفة ويبدأ حلقة تانية.
// chanHeartbeatEvery: كل قد إيه الحلقة بتبعت نبضة وهي جوه أمر طويل.
var chanHeartbeatEvery = 5 * time.Second

func chanHeartbeat() {
	chanMu.Lock()
	chanLastAt = time.Now()
	chanMu.Unlock()
}

func isSeen(id string) bool {
	chanMu.Lock()
	defer chanMu.Unlock()
	return chanSeen[id]
}

func unfinishedCmdPath() string { return filepath.Join(dataDirPath(), "unfinished-cmd.txt") }

// markUnfinishedCmd / clearUnfinishedCmd: علامة على القرص إن أمرًا بدأ وماخلصش.
func markUnfinishedCmd(id string) {
	if strings.TrimSpace(id) == "" {
		return
	}
	_ = os.WriteFile(unfinishedCmdPath(), []byte(id), 0o600)
}

func clearUnfinishedCmd() { _ = os.Remove(unfinishedCmdPath()) }

// noteUnfinishedCmd: بيتنادى عند التشغيل — لو فيه أمر ماخلصش، بيتسجل مرة واحدة.
func noteUnfinishedCmd() {
	b, err := os.ReadFile(unfinishedCmdPath())
	if err != nil {
		return
	}
	id := strings.TrimSpace(string(b))
	logEv("cmd-unfinished", map[string]any{"msg": "أمر على القناة بدأ وماخلصش قبل قفل البرنامج، ومحتاج مراجعة.", "id": id})
	clearUnfinishedCmd()
}

func setCursor(id string) {
	chanMu.Lock()
	defer chanMu.Unlock()
	chanLastID = id
	_ = os.WriteFile(cursorPath(), []byte(id), 0o600)
}

func channelState() (bool, string, string, bool) {
	chanMu.Lock()
	last := ""
	if !chanLastAt.IsZero() {
		last = chanLastAt.Format(time.RFC3339)
	}
	chanMu.Unlock()
	return channelEnabled(), last, chanLastErr, channelStale(time.Now())
}

// channelStateLine (1.4.23): سطر حالة القناة محسوب محليًا من آخر نبضة
// وآخر خطأ. ده مش رأي السيرفر إن الرسالة وصلت — ده حال الجهاز نفسه.
// lcuElapsedNote: مؤشر انتظار — الوقت اللي عدّ من بداية التحديث.
// المراحل اللي مالهاش نسبة (التحقق والتثبيت) بتاخد وقت، والوقت هو الدليل إنها شغالة.
func lcuElapsedNote(sum map[string]any) string {
	v := 0
	switch x := sum["elapsed"].(type) {
	case int:
		v = x
	case float64:
		v = int(x)
	}
	if v <= 0 {
		return ""
	}
	return " — عدّى " + strconv.Itoa(v) + " ثانية"
}

func channelStateLine(now time.Time) string {
	on, last, lastErr, _ := channelState()
	if !on {
		return "القناة: مقفولة بطلبك"
	}
	// 1.4.90: الحالة تقول الناقص بالنص، مش «مفتوحة» وهي مش قادرة تسمع.
	if chanTopic() == "" {
		return "القناة: مفتوحة بطلبك بس رمز الموضوع مش موجود — الحارس بيولّده"
	}
	if chanPubKeyMissing() {
		return "القناة: مفتوحة بطلبك بس مفتاح التحقق مش موجود — محتاجة مفتاح من المانيفست"
	}
	if v := afterUpdateVersion(); v != "" && last == "" {
		return "القناة: بعد التحديث لـ" + v + " — لسه مفيش نبضة ناجحة، ولسه بتجرّب"
	}
	if last == "" {
		if lastErr != "" {
			return "القناة: مفتوحة، وحالة الاتصال غير معروفة — آخر محاولة فشلت: " + firstN(lastErr, 120)
		}
		return "القناة: مفتوحة، وحالة الاتصال غير معروفة — لسه مفيش نبضة ناجحة"
	}
	t, err := time.Parse(time.RFC3339, last)
	if err != nil {
		return "القناة: مفتوحة — وقت آخر نبضة مش مقروء"
	}
	d := now.Sub(t)
	if d < 0 {
		d = 0
	}
	// 1.4.23: لو آخر نبضة حديثة، السطر مابيذكرش أي فشل قديم خالص.
	// خطأ قديم معروض بعد ما الاتصال رجع = إشارة غلط.
	// المعيار هو قِدَم آخر نبضة ناجحة، مش وجود الحلقة: نبضة حديثة = متصلة،
	// ومفيش أي ذكر لفشل قديم.
	if d <= chanStaleAfter {
		return "القناة: مفتوحة — آخر نبضة ناجحة من " + humanSpan(d)
	}
	if lastErr != "" {
		return "القناة: مفتوحة بس مش متصلة — آخر محاولة فشلت: " + firstN(lastErr, 120)
	}
	return "القناة: مفتوحة بس مش متصلة — آخر نبضة من " + humanSpan(d)
}

// humanSpan: مدة بالعربي المفهوم: ثواني أو دقايق.
func humanSpan(d time.Duration) string {
	if d < time.Minute {
		return strconv.Itoa(int(d.Seconds())) + " ثانية"
	}
	if d < time.Hour {
		return strconv.Itoa(int(d.Minutes())) + " دقيقة"
	}
	return strconv.Itoa(int(d.Hours())) + " ساعة"
}

// chanStaleAfter: لو آخر فحص ناجح أقدم من كده، المراقبة بتعتبر متوقفة —
// والواجهة لازم تقول كده، مش «مفتوحة» وهي ميتة.
const chanStaleAfter = 60 * time.Second

// chanMaxPerPoll: أقصى عدد مغلفات بتتعالج في دورة سحب واحدة.
const chanMaxPerPoll = 50

var channelWatchdogEvery = 30 * time.Second

// channelStale: هل المراقبة متوقفة فعلًا؟ (الحلقة مش شغالة، أو آخر نجاح قديم)
func channelStale(now time.Time) bool {
	chanMu.Lock()
	last := chanLastAt
	running := chanStop != nil
	chanMu.Unlock()
	if !running {
		return true
	}
	ref := last
	if ref.IsZero() {
		ref = startedAt
	}
	return now.Sub(ref) > chanStaleAfter
}

// checkChannelWatchdog: لو القناة مفتوحة والمراقبة متوقفة، يعيد تشغيلها ويسجّل السبب.
func checkChannelWatchdog(now time.Time) bool {
	if !channelEnabled() {
		return false
	}
	// 1.4.90: السكوت مش بس «الحلقة واقفة». رمز موضوع أو مفتاح ناقص كان
	// بيخلّي startChannel يرجع بهدوء والحارس مايعملش حاجة — سكوت للأبد.
	if chanTopic() == "" || chanPubKeyMissing() {
		ensureChannelReady()
		if chanTopic() == "" || chanPubKeyMissing() {
			chanMu.Lock()
			chanLastErr = "القناة ناقصة: رمز الموضوع أو مفتاح التحقق مش موجود"
			chanMu.Unlock()
			logEv("channel-watchdog", map[string]any{"why": "رمز الموضوع أو المفتاح ناقص"})
			return false
		}
		logEv("channel-watchdog", map[string]any{"why": "اتصلح رمز الموضوع أو المفتاح"})
		stopChannel()
		startChannel()
		return true
	}
	chanMu.Lock()
	running := chanStop != nil
	chanMu.Unlock()
	if running && !channelStale(now) {
		return false
	}
	why := "حلقة المراقبة مش شغالة"
	if running {
		why = "آخر فحص ناجح أقدم من " + strconv.Itoa(int(chanStaleAfter/time.Second)) + " ثانية"
	}
	logEv("channel-watchdog", map[string]any{"why": why})
	stopChannel()
	startChannel()
	return true
}

// startChannelWatchdog: فحص دوري — عشان القناة ما تموتش في صمت أبدًا.
func startChannelWatchdog() {
	go func() {
		for {
			time.Sleep(channelWatchdogEvery)
			checkChannelWatchdog(time.Now())
		}
	}()
}

// channelClient: عميل HTTP للقناة — بيتبدل في الاختبارات.
var (
	clientMu      sync.Mutex
	channelClient = &http.Client{Timeout: channelHTTP}
)

func channelHTTPClient() *http.Client {
	clientMu.Lock()
	defer clientMu.Unlock()
	return channelClient
}

func setChannelClient(c *http.Client) {
	clientMu.Lock()
	channelClient = c
	clientMu.Unlock()
}

// startChannel: بتبدأ المراقبة لو القناة مفتوحة وعندها رمز موضوع ومفتاح عام.
// مفيش نت = فشل هادي، مفيش تعليق.
// commandChannelBuildEnabled: البناء ده فيه القناة. مقفولة افتراضيًا بفلاج المستخدم.
const commandChannelBuildEnabled = true

// ensureChannelReady (1.4.22): على جهاز جديد مفيش رمز موضوع ولا مفاتيح،
// فالقناة «مفتوحة افتراضيًا» كانت بتفشل في الصمت. هنا بنولّد الرمز ونجيب
// المفتاح العام قبل ما نبدأ السمع. لو النت مقطوع، الفشل بيتسجل ومفيش ادعاء.
func ensureChannelReady() {
	if !commandChannelBuildEnabled || !channelEnabled() {
		return
	}
	if chanTopic() == "" {
		sfx, err := newChanSuffix()
		if err != nil {
			logEv("channel-topic-fail", map[string]any{"why": firstN(err.Error(), 160)})
		} else {
			id := loadChanID()
			id.Suffix = sfx
			id.Created = time.Now().UTC().Format(time.RFC3339)
			if err := saveChanID(id); err != nil {
				logEv("channel-topic-save-fail", map[string]any{"why": firstN(err.Error(), 160)})
			} else {
				logEv("channel-topic-created", nil)
			}
		}
	}
	if pub, err := chanPubKey(); err != nil || pub == "" {
		if err := refreshChanKeysFn(); err != nil {
			logEv("channel-keys-fail", map[string]any{"why": firstN(err.Error(), 160)})
		} else {
			logEv("channel-keys-ok", nil)
		}
	}
}

func startChannel() {
	if !commandChannelBuildEnabled {
		return
	}
	if !channelEnabled() {
		return
	}
	if chanTopic() == "" {
		logEv("channel-start-fail", map[string]any{"why": "رمز الموضوع مش موجود"})
		return
	}
	if pub, err := chanPubKey(); err != nil || pub == "" {
		logEv("channel-start-fail", map[string]any{"why": "المفتاح العام للقناة مش موجود"})
		return
	}
	chanMu.Lock()
	if chanStop != nil {
		chanMu.Unlock()
		return
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	chanStop = stop
	chanDone = done
	chanMu.Unlock()
	go func() {
		defer close(done)
		for {
			if err := pollChannelOnce(time.Now()); err != nil {
				chanMu.Lock()
				chanLastErr = err.Error()
				chanMu.Unlock()
				logEv("channel-poll-fail", map[string]any{"why": firstN(err.Error(), 200)})
			}
			select {
			case <-stop:
				return
			case <-time.After(channelPoll):
			}
		}
	}()
}

func stopChannel() {
	chanMu.Lock()
	stop := chanStop
	done := chanDone
	chanStop = nil
	chanDone = nil
	chanMu.Unlock()
	if stop == nil {
		return
	}
	close(stop)
	// ننتظر خروج الجوروتين (بحد أقصى ٣ ثواني) عشان ما يفضلش بيقرا
	// مجلد البيانات بعد ما الاختبار يغيّره.
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
}

// pollChannelOnce: بتجيب الجديد من موضوع الأوامر وتنفّذ اللي يعدّي التحقق.
// أي فشل بيتسجل في حالة القناة وبيترجع — من غير ما يعلّق البرنامج.
func pollChannelOnce(now time.Time) error {
	err := pollChannelOnceInner(now)
	if err == nil {
		// 1.4.90: أول سحب ناجح بعد تحديث = القناة شغالة بعده، وبيتسجل بسطر.
		clearAfterUpdateMarker()
	}
	chanMu.Lock()
	if err != nil {
		chanLastErr = firstN(scrubOut(err.Error()), 160)
	} else {
		chanLastErr = ""
		chanLastAt = now
	}
	chanMu.Unlock()
	return err
}

func pollChannelOnceInner(now time.Time) error {
	if !commandChannelBuildEnabled {
		return nil
	}
	// فلاج القناة بيتراجع في أول كل دورة كمان، مش عند التشغيل بس.
	if !channelEnabled() {
		return nil
	}
	chanMu.Lock()
	cursor := chanLastID
	chanMu.Unlock()
	if cursor == "" {
		cursor = "30m"
	}
	u := ntfyBase + "/" + chanTopic() + "/json?poll=1&since=" + cursor
	resp, err := channelHTTPClient().Get(u)
	if err != nil {
		return fmt.Errorf("لا أستطيع الوصول إلى القناة: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("أرجعت القناة %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("لا أستطيع قراءة القناة: %v", err)
	}
	// حد ثابت لعدد المغلفات في الدورة الواحدة: السحب بيقرا لحد ١ ميجا، ومفيش
	// داعي نلف على كل سطر في نفس الدورة. الباقي بيتقرا في الدورة اللي بعدها
	// لأن الكورسور مابيتحركش غير للمغلفات اللي اتعالجت فعلًا.
	processed := 0
	capped := 0
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if processed >= chanMaxPerPoll {
			capped++
			continue
		}
		processed++
		var env struct {
			ID      string `json:"id"`
			Event   string `json:"event"`
			Message string `json:"message"`
		}
		if json.Unmarshal([]byte(line), &env) != nil {
			continue
		}
		if env.Event != "message" || strings.TrimSpace(env.Message) == "" {
			if env.ID != "" {
				setCursor(env.ID)
			}
			continue
		}
		// الكورسور مابيتحركش غير بعد ما النتيجة تتنشر: أمر يموت في النص
		// بيتلاقى تاني، ومحفوظ في علامة عشان يبان في السجل.
		markUnfinishedCmd(env.ID)
		handleChannelMessage(env.ID, env.Message, now)
		clearUnfinishedCmd()
		if env.ID != "" {
			setCursor(env.ID)
		}
	}
	if capped > 0 {
		logEv("channel-batch-capped", map[string]any{
			"msg":    fmt.Sprintf("دورة السحب فيها %d مغلفًا فوق الحد (%d في الدورة). الباقي هيتقرا في الدورة الجاية.", capped, chanMaxPerPoll),
			"capped": capped,
		})
	}
	return nil
}

// precheckApproval: تحقق مبكر من معرّفات أمر التنفيذ، قبل ما يتعرض على المستخدم.
func precheckApproval(c *command, now time.Time) string {
	switch c.Cmd {
	case "repair-apply":
		if !repairIDKnown(strings.TrimSpace(c.Arg)) {
			return "بند إصلاح غير معروف — اطلب قايمة البنود من repair-list الأول"
		}
	case "speed-apply", "clean-apply":
		ids, err := parseApplyIDs(c.Arg, reApplyID)
		if err != nil {
			return firstN(err.Error(), 160)
		}
		for _, id := range ids {
			if _, ok := issueGet(id, now); !ok {
				return "معرّف غير صادر من قائمة على هذا الجهاز أو انتهت صلاحيته"
			}
		}
	}
	return ""
}

func handleChannelMessage(envID, msg string, now time.Time) {
	if !commandChannelBuildEnabled {
		// أي رسالة من برّه بتتسجل كسطر محايد: مفيش نص، ومفيش أي شكل يشبه رسايلنا.
		logEv("external-msg-ignored", map[string]any{"reason": "channel-not-in-build"})
		return
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(msg))
	if err != nil {
		logEv("external-msg-rejected", map[string]any{"reason": "not-base64"})
		return
	}
	var c command
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		logEv("external-msg-rejected", map[string]any{"reason": "bad-json"})
		return
	}
	if err := verifyCommand(&c, now); err != nil {
		logEv("external-msg-rejected", map[string]any{"reason": "verify-failed"})
		noteChanReject(&c, err)
		return
	}
	if !markSeenIfNew(c.ID) {
		logEv("external-msg-rejected", map[string]any{"reason": "duplicate"})
		return
	}
	// فلاج القناة بيتراجع تاني هنا: لو المستخدم قفلها في نفس اللحظة، الأمر مبيتنفّذش.
	if !channelEnabled() {
		logEv("external-msg-rejected", map[string]any{"reason": "channel-off"})
		return
	}
	// أوامر التغيير مستنية موافقة المستخدم جوه البرنامج — مفيش تنفيذ غير بعدها.
	if cmdNeedsApproval(c.Cmd) {
		// بنرفض المعرّفات الغلط قبل ما ندخل الأمر قائمة الموافقة: مفيش داعي
		// يضيّع المستخدم ضغطة على أمر مش هينفع أصلًا.
		if why := precheckApproval(&c, now); why != "" {
			logEv("cmd-refused", map[string]any{"cmd": c.Cmd, "reason": "bad-arg"})
			publishResult(&c, map[string]any{"refused": why}, false, why)
			return
		}
		// 1.4.7: الصلاحية المؤقتة. لو المستخدم فتحها وباقي وقت، وكل بنود الأمر
		// مسموح تحت المفتاح، الأمر بيتنفّذ تلقائيًا وبيتسجل. أي حاجة تانية بتمشي على الموافقة.
		if auto, why := grantAllows(&c, now); auto {
			logEv("grant-run", map[string]any{"id": c.ID, "cmd": c.Cmd})
			sum, err, finished := runChannelCommand(&c)
			if !finished {
				publishResult(&c, map[string]any{"started": true, "cmd": c.Cmd, "auto": true}, true, "")
				return
			}
			ok := err == nil
			awhy := ""
			if err != nil {
				awhy = firstN(err.Error(), 200)
			}
			if sum == nil {
				sum = map[string]any{}
			}
			sum["auto"] = true
			logEv("cmd", map[string]any{"id": c.ID, "cmd": c.Cmd, "ok": ok, "why": awhy, "auto": true})
			publishResult(&c, sum, ok, awhy)
			return
		} else if why != "" {
			logEv("grant-skip", map[string]any{"id": c.ID, "cmd": c.Cmd})
			queueApproval(&c)
			logEv("cmd-pending", map[string]any{"id": c.ID, "cmd": c.Cmd})
			publishResult(&c, map[string]any{"pending": true, "auto_why": why}, true, "")
			return
		}
		queueApproval(&c)
		logEv("cmd-pending", map[string]any{"id": c.ID, "cmd": c.Cmd})
		publishResult(&c, map[string]any{"pending": true}, true, "")
		return
	}
	// 1.4.6: الأمر الطويل مبيوقفش سحب القناة. قبل كده أمر واحد بطيء كان
	// بيسدّ الطابور لحد ١٢٠ ثانية، وكل الأوامر اللي بعده بتستنى في صمت.
	sum, err, finished := runChannelCommand(&c)
	if !finished {
		logEv("cmd-bg-start", map[string]any{"id": c.ID, "cmd": c.Cmd})
		publishResult(&c, map[string]any{"started": true, "cmd": c.Cmd}, true, "")
		return
	}
	ok := err == nil
	why := ""
	if err != nil {
		why = firstN(err.Error(), 200)
	}
	logEv("cmd", map[string]any{"id": c.ID, "cmd": c.Cmd, "ok": ok, "why": why})
	publishResult(&c, sum, ok, why)
}

// noteChanReject (1.3.56): آخر أمر اترفض بيظهر في اللوحة بكلام واضح.
// قبل كده الأمر كان بيترفض في صمت: أنيس يشوف نشاط على القناة ومافيش أي رد،
// ومافيش أي حاجة على شاشته تقول ليه.
var (
	chanRejectMu   sync.Mutex
	chanLastReject map[string]any
)

func noteChanReject(c *command, err error) {
	if c == nil || err == nil {
		return
	}
	why := err.Error()
	// حالة النسخة ليها جملة صريحة: هي أكتر سبب بيحصل فعلًا.
	if c.Ver != "" && c.Ver != version {
		why = "الأمر جاي من نسخة " + c.Ver + " والبرنامج شغال " + version
	}
	chanRejectMu.Lock()
	chanLastReject = map[string]any{
		"at":   time.Now().UTC().Format(time.RFC3339),
		"why":  firstN(why, 200),
		"cmd":  c.Cmd,
		"ver":  c.Ver,
		"runs": version,
	}
	chanRejectMu.Unlock()
}

// chanRejectGet: آخر رفض مقروء للواجهة.
func chanRejectGet() map[string]any {
	chanRejectMu.Lock()
	defer chanRejectMu.Unlock()
	if chanLastReject == nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range chanLastReject {
		out[k] = v
	}
	return out
}

var startedAt = time.Now()

// cmdExecMax: أقصى مدة لأي أمر على القناة. أمر بيتعلّق بيتساب وبيتبلّغ فشل،
// والسحب بيكمّل — قبل كده أمر واحد متعلّق كان بيوقف القناة كلها في صمت.
var cmdExecMax = 120 * time.Second

// cmdDeadline: التشخيص الكامل بياخد أكتر من المهلة العامة، وكان بيعدّيها
// ويرجع «فشل» من غير نتيجة. ليه مهلته الخاصة بدل ما يتساب.
func cmdDeadline(c *command) time.Duration {
	if c.Cmd == "diag" {
		return 300 * time.Second
	}
	return cmdExecMax
}

// opsRunCommand: مآخذ الاختبار.
var opsRunCommand = func(c *command) (map[string]any, error) { return runCommand(c) }

type cmdOutcome struct {
	sum map[string]any
	err error
}

// runCommandBounded: تنفيذ الأمر بمهلة، وأي panic جوه الأمر مبيوصلش للسحب.
func runCommandBounded(c *command, d time.Duration) (map[string]any, error) {
	ch := make(chan cmdOutcome, 1)
	done := make(chan struct{})
	// نبضة كل ٥ ثواني: المراقبة مابتحسبش الحلقة واقفة وهي بتنفّذ أمرًا طويلًا.
	go func() {
		t := time.NewTicker(chanHeartbeatEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				chanHeartbeat()
			}
		}
	}()
	defer close(done)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				// قبل كده الـpanic كان بيتبلع والنتيجة مابتتبعتش، فالأمر يستنى
				// المهلة كلها ويتبلّغ عنه «تعدّى المهلة» وهو غلط.
				ch <- cmdOutcome{nil, errors.New("الأمر اتوقف بسبب خطأ داخلي، واتساب من غير إكمال")}
			}
		}()
		s, e := opsRunCommand(c)
		ch <- cmdOutcome{s, e}
	}()
	select {
	case r := <-ch:
		return r.sum, r.err
	case <-time.After(d):
		// 1.4.55: السطر بيسجل اسم الأمر والمدة وآخر خطوة معروفة.
		logEv("cmd-timeout", map[string]any{"id": c.ID, "cmd": c.Cmd,
			"secs": int(d.Seconds()), "step": cmdStepText(c)})
		return nil, errors.New("الأمر تعدّى المهلة القصوى (" + itoa(int(d.Seconds())) +
			" ثانية) فاتساب، والقناة اتحررت. آخر خطوة: " + cmdStepText(c))
	}
}

// cmdStepText (1.4.55): آخر خطوة معروفة للأمر اللي اتعلّق — من حالة المهام
// اللي البرنامج بيسجلها أصلًا. مفيش اختراع: لو مفيش حالة، بنقول كده.
func cmdStepText(c *command) string {
	if c == nil {
		return "غير معروفة"
	}
	switch c.Cmd {
	case "repair-flow", "repair-flow-progress":
		if s := flowSnapshot(); s.Phase != "" {
			return "مسار الإصلاح: " + s.Phase + "/" + s.Step
		}
	case "lcu-start", "lcu-progress":
		if s := lcuSnapshot(); s.Phase != "" {
			return "تحديث ويندوز: " + s.Phase
		}
	case "dism-repair", "dism-repair-progress":
		if s := dismSnapshot(); s.Phase != "" {
			return "إصلاح المكوّنات: " + s.Phase
		}
	case "restore-point", "restore-progress":
		if s := restoreSnapshot(); s.Phase != "" {
			return "نقطة الاستعادة: " + s.Phase
		}
	case "install-advice":
		return "قراءة أجزاء جهاز التسطيب (٤ أجزاء متوازية)"
	case "diag":
		return "جمع قراءات التشخيص"
	}
	return "من غير خطوة مسجّلة"
}

// cmdFirstReply (1.4.6): قد إيه القناة بتستنى نتيجة الأمر قبل ما ترد «بدأ» وتكمّل
// في الخلفية. الأوامر السريعة (نبضة، آخر فحص) بتخلص قبله وبترد بنتيجتها زي الأول؛
// اللي بياخد وقت (تشخيص، قوايم، أرقام) بيرد فورًا والنتيجة بتوصل لوحدها.
var cmdFirstReply = 6 * time.Second

var (
	bgMu      sync.Mutex
	bgRunning string // اسم الأمر الشغال في الخلفية، فاضي يعني مفيش حاجة شغالة
)

// bgTake: أمر واحد بس في المرة. أمرين في نفس الوقت على نفس الملفات بيرجّعوا
// نتايج متضاربة.
func bgTake(title string) bool {
	bgMu.Lock()
	defer bgMu.Unlock()
	if bgRunning != "" {
		return false
	}
	bgRunning = title
	return true
}

func bgFree() {
	bgMu.Lock()
	bgRunning = ""
	bgMu.Unlock()
}

func bgTitle() string {
	bgMu.Lock()
	defer bgMu.Unlock()
	return bgRunning
}

// runChannelCommand: بينفّذ أمر القناة. finished=false معناها إن الأمر لسه شغال في
// الخلفية، والنتيجة بتتنشر لوحدها لما يخلص — والسحب بيكمّل في نفس الوقت.
func runChannelCommand(c *command) (sum map[string]any, err error, finished bool) {
	if !bgTake(cmdTitle(c.Cmd)) {
		return nil, errors.New("في أمر تاني شغال دلوقتي (" + bgTitle() + ")، فالأمر ده ما اتنفّذش. جرّب بعد ما يخلص."), true
	}
	done := make(chan cmdOutcome, 1)
	go func() {
		s, e := runCommandBounded(c, cmdDeadline(c))
		done <- cmdOutcome{s, e}
	}()
	select {
	case r := <-done:
		// 1.4.55: القناة بتتحرر أول ما النتيجة تبقى معروفة، قبل أي نشر —
		// النشر لو علّق كان بيخلي القناة محجوزة للأبد (حصل فعلًا 18 ديسمبر).
		bgFree()
		return r.sum, r.err, true
	case <-time.After(cmdFirstReply):
		go func() {
			r := <-done
			bgFree()
			ok := r.err == nil
			why := ""
			if r.err != nil {
				why = firstN(r.err.Error(), 200)
			}
			logEv("cmd", map[string]any{"id": c.ID, "cmd": c.Cmd, "ok": ok, "why": why, "bg": true})
			publishBounded(c, r.sum, r.err)
		}()
		return nil, nil, false
	}
}

// publishTimeout (1.4.55): النشر نفسه له سقف. لو علّق بيتسجل وبيتساب،
// والقناة بتفضل شغالة.
var publishTimeout = 20 * time.Second

func publishBounded(c *command, sum map[string]any, err error) {
	ok := err == nil
	why := ""
	if err != nil {
		why = firstN(err.Error(), 200)
	}
	done := make(chan struct{}, 1)
	go func() {
		publishResult(c, sum, ok, why)
		done <- struct{}{}
	}()
	select {
	case <-done:
	case <-time.After(publishTimeout):
		logEv("publish-timeout", map[string]any{"cmd": c.Cmd, "id": c.ID, "secs": int(publishTimeout.Seconds())})
	}
}

// scanFirstPartial: أقصى انتظار لأول نتيجة جزئية قبل ما نرد على طول.
// الفحص بيكمل بعده في الخلفية؛ الرد بيروح للمستخدم في أقرب وقت.
var scanFirstPartial = 20 * time.Second

// rawForRead (1.3.57): آخر فحص كامل، أو اللي خلص من الفحص الجاري لو لسه
// ما خلصش. بيرجع nil بس لما مفيش أي قياس واحد خلص.
func rawForRead() *Raw {
	mu.Lock()
	raw := lastRaw
	mu.Unlock()
	if raw != nil {
		return raw
	}
	// الفحص لازم يكون شغال فعلًا؛ لو مفيش فحص جاري، الإجابة الصح «مفيش فحص».
	scanMu.Lock()
	running := len(scanRunning) > 0
	scanMu.Unlock()
	if !running {
		return nil
	}
	praw, missing := scanPartial()
	if len(missing) >= len(rawProbeKeys) && len(praw.Mem.Data) == 0 && len(praw.Disks.Data) == 0 {
		return nil
	}
	return praw
}

// scanSum: أعداد الفحص. partial معناه إن فيه قياسات لسه ما خلصتش، وmissing عدّها.
func scanSum(rep *Report, missing int, partial bool) map[string]any {
	high, mid := 0, 0
	for _, it := range rep.Items {
		switch it.Sev {
		case "high":
			high++
		case "mid":
			mid++
		}
	}
	sum := map[string]any{
		"issues": len(rep.Items), "high": high, "mid": mid,
		"missing": missing + len(rep.Missing),
		"cats":    scanCatDigest(rep.Items),
	}
	if partial {
		sum["partial"] = true
	}
	return sum
}

// runDiagText: نفس تقرير التشخيص بالظبط، نص واحد.
func runDiagText() (string, bool) {
	rep := runDiag()
	t := diagText(rep)
	lastDiagText.Store(t)
	return t, strings.TrimSpace(rep.Summary) != ""
}

// lcuSpaceNote: تحذير المساحة — بيطلع مع أي رد عن تحديث ويندوز، عشان المستخدم
// يشوف الرقمين مش بس يتسجلوا. فاضي لو المساحة كافية.
func lcuSpaceNote(sum map[string]any) string {
	if sum == nil {
		return ""
	}
	if note, _ := sum["spaceNote"].(string); note != "" {
		return " — " + note
	}
	return ""
}

// runCommand: تنفيذ الأوامر المسموحة بس، وكل حاجة جوه مجلد البرنامج.
func runCommand(c *command) (map[string]any, error) {
	// 1.4.57: قفل على المورد نفسه. أمرين على نفس المورد = التاني بيترفض باسم المورد.
	if err := resClaimFor(c.Cmd, c.ID); err != nil {
		logEv("resource-busy", map[string]any{"cmd": c.Cmd, "why": firstN(err.Error(), 120)})
		return nil, err
	}
	defer resRelease(c.Cmd, c.ID)
	switch c.Cmd {
	case "ping":
		return map[string]any{"version": version, "up": int(time.Since(startedAt).Seconds()),
			"elevated": elevBool(), "elevKnown": elevKnown(), "pid": os.Getpid()}, nil
	case "panel":
		// تكت جديد كل مرة: الرابط القديم بيتحرق بعد أول استخدام.
		url := fmt.Sprintf("http://127.0.0.1:%d/t/%s", panelPort, newTicket())
		if !openPanel(url) {
			return map[string]any{"opened": false, "port": panelPort}, nil
		}
		return map[string]any{"opened": true, "port": panelPort}, nil
	case "scan":
		select {
		case scanGate <- struct{}{}:
			// فحص جديد: بنرد بأول نتيجة جزئية في خلال scanFirstPartial، والفحص
			// بيكمل في الخلفية ويحط lastRep/lastRaw لما يخلص.
			done := make(chan *Report, 1)
			go func() {
				defer func() { <-scanGate }()
				defer func() {
					if r := recover(); r != nil {
						logEv("scan-panic", map[string]any{"err": firstN(fmt.Sprint(r), 120)})
					}
				}()
				raw := collect()
				rep := analyze(raw)
				mu.Lock()
				lastRep, lastRaw = rep, raw
				mu.Unlock()
				done <- rep
			}()
			select {
			case rep := <-done:
				return scanSum(rep, 0, false), nil
			case <-time.After(scanFirstPartial):
				praw, missing := scanPartial()
				return scanSum(analyze(praw), len(missing), true), nil
			}
		default:
			// فحص شغال: بنرجّع اللي خلص منه لحد دلوقتي، مش رفض.
			praw, missing := scanPartial()
			return scanSum(analyze(praw), len(missing), true), nil
		}
	case "scan-detail":
		// قراءة بس: مفيش فحص جديد، ومفيش أي تفصيلة شخصية — أسماء من جدول ثابت ونوع فشل.
		raw := rawForRead()
		if raw == nil {
			return nil, errors.New("لا يوجد فحص حديث على الجهاز، شغّل فحصًا أولًا")
		}
		return scanDetail(raw), nil
	case "recycle-probe":
		rep := recycleProbe(recycleRoots(), currentUserSID(), openForDeleteWindows)
		return probePayload(rep), nil
	case "space-top":
		return topFoldersPayload(), nil
	case "space":
		// 1.4.79: قياس كامل في رد واحد — قراءة بس.
		r := buildSpaceCmdReply()
		return map[string]any{"reply": r}, nil
	case "reclaim-list":
		items := []reclaimAction{}
		for _, a := range reclaimActionsList() {
			b, m, why := reclaimMeasure(a.ID)
			a.Bytes, a.Measured, a.MeasureWhy = b, m, why
			a.Done = m && b == 0
			items = append(items, a)
		}
		return map[string]any{"items": items, "drive": sysDriveLetter()}, nil
	case "reclaim-verify":
		// 1.4.91: سطر التحقق نفسه متاح عن بُعد — قراءة بس.
		v, verr := pagefileSettingsProbe()
		if verr != nil {
			return nil, verr
		}
		verdict := "منقول"
		if e := pagefileVerdict(v); e != nil {
			verdict = "مش منقول: " + e.Error()
		}
		return map[string]any{"settings": v, "verdict": verdict, "drive": sysDriveLetter()}, nil
	case "ssu-diag":
		// 1.4.92: قراءة بس — نسخة الـSSU، الحد الأدنى، وهل هناك SSU معلّق.
		r := buildSSUDiag()
		return map[string]any{"report": r, "text": ssuDiagText(r), "stored": ssuDiagStored()}, nil
	case "reclaim-apply":
		res := reclaimRunOne(c.Arg)
		return map[string]any{"result": res}, nil
	case "facts":
		// 1.4.6: أرقام مطلقة مقيسة دلوقتي — رام وأقراص وبدء تشغيل.
		return factsPayload(time.Now())
	case "repair-list":
		return repairListPayload(), nil
	case "repair-apply":
		return repairApplyPayload(c.Arg)
	case "clean-last":
		if r, ok := readCleanLast(); ok {
			return map[string]any{"ok": r.OK, "item": r.Item, "freed": r.Freed, "deleted": r.Deleted,
				"failed": r.Failed, "fails_n": r.Fails, "reasons": r.Reasons, "at": r.At, "batch": r.Batch}, nil
		}
		return map[string]any{"ok": true, "none": true}, nil
	case "clean-skips":
		return cleanSkipsPayload(c.Arg)
	case "log":
		// نتايج بس: عدّاد أنواع الأحداث. مفيش نص حر ولا مسار ولا اسم برنامج.
		n := 40
		if v, err := strconv.Atoi(c.Arg); err == nil && v > 0 && v <= 200 {
			n = v
		}
		counts := map[string]int{}
		for _, l := range tailLog(n) {
			var m struct {
				Ev string `json:"ev"`
			}
			if json.Unmarshal([]byte(l), &m) == nil && m.Ev != "" {
				counts[m.Ev]++
			}
		}
		return map[string]any{"lines": n, "events": counts}, nil
	case "diag":
		txt, ok := runDiagText()
		return map[string]any{"ok": ok, "chars": len(txt)}, nil
	case "detail":
		mu.Lock()
		raw, rep := lastRaw, lastRep
		mu.Unlock()
		// 1.3.57: أول فحص بعد تشغيل البرنامج بياخد دقايق، وكانت الأوامر دي
		// بترد «مفيش فحص» واللوحة في نفس اللحظة بتعرض نتيجة جزئية. دلوقتي
		// بنقرا الجزئي بدل ما ننكر وجوده.
		if raw == nil {
			raw = rawForRead()
			rep = nil
		}
		if raw == nil {
			return nil, errors.New("لا يوجد فحص حديث على الجهاز، شغّل فحصًا أولًا")
		}
		if rep == nil {
			rep = analyze(raw)
		}
		return detailPayload(raw, rep), nil
	case "speed-list":
		return speedListPayload(time.Now())
	case "clean-list":
		return cleanListPayload(time.Now()), nil
	case "selftest":
		line, at := getLastSelftest()
		return map[string]any{"ok": line != "", "line": line, "at": at}, nil
	case "install-advice":
		// 1.4.56: أول ما أرقام الأقراص تتقرا بتتنشر لوحدها — مش بنستنى
		// باقي الأجزاء (البرامج، TPM، الوندوز) لو واحدة منهم علّقت.
		d, why := probeInstall(func(part map[string]any) {
			part["line"] = installAdviceLine(part, "")
			publishResult(c, part, true, "")
		})
		out := map[string]any{"ok": why == "", "probe": d}
		if why != "" {
			out["why"] = why
		}
		out["line"] = installAdviceLine(d, why)
		return out, nil
	case "backup-start":
		return backupStartCmd(c.Arg, time.Now())
	case "backup-progress":
		return backupProgressPayload(), nil
	case "lcu-start":
		return lcuStartCmd(c, time.Now())
	case "lcu-progress":
		return lcuProgressPayload(), nil
	case "restore-enable":
		return restoreEnableCmd(c, time.Now())
	case "restore-point":
		return restorePointCmd(c, time.Now())
	case "restore-progress":
		return restoreProgressPayload(), nil
	case "repair-flow":
		return repairFlowCmd(c, time.Now())
	case "repair-flow-progress":
		return flowProgressPayload(), nil
	case "repair-last":
		line, found := repairLastLine(readLogEvents(0))
		return map[string]any{"ok": true, "line": line, "found": found}, nil
	case "dism-repair":
		return dismRepairCmd(c, time.Now())
	case "dism-repair-progress":
		return dismProgressPayload(), nil
	case "update-diag":
		return wudiagPayload(), nil
	case "channel-state":
		on, last, lastErr, stale := channelState()
		return map[string]any{"ok": true, "on": on, "last": last, "lastErr": lastErr, "stale": stale,
			"expired": expiredLine(), "line": channelStateLine(time.Now())}, nil
	case "iso-progress":
		st := isoSnapshot()
		pct := 0
		if st.Total > 0 {
			pct = int(st.Got * 100 / st.Total)
		}
		return map[string]any{
			"ok": true, "percent": pct, "downloaded": st.Got, "total": st.Total,
			"done": st.Done, "active": st.Active, "why": st.Err, "path": st.Path, "sha256": st.SHA256,
		}, nil
	case "iso-start":
		return isoStartCmd(c.Arg, time.Now())
	case "speed-apply":
		return speedApply(c.Arg, time.Now())
	case "clean-apply":
		return cleanApply(c.Arg, time.Now())
	case "clean-own":
		return tempOwnClean(time.Now())
	case "update":
		return channelUpdate()
	case "restart":
		if err := restartSelf(); err != nil {
			return nil, err
		}
		return map[string]any{"restarting": true}, nil
	}
	return nil, errors.New("أمر غير معروف")
}

var (
	reUnixPath = regexp.MustCompile(`(?:/home/|/Users/|/var/|/tmp/|/opt/|/etc/)[^\s"']*`)
)

// scrubOut: أي مسار ملف بيتشال بالكامل قبل ما أي حاجة تطلع بره الجهاز.
//
// 1.4.54 (مراجعة QA): التعبير النمطي القديم كان بيقطع عند أول مسافة، فـ
// "C:\\Program Files\\..." و"C:\\Users\\Ahmed Ali\\..." كانوا بيسرّبوا باقي
// المسار واسم المستخدم، والمسارات UNC (\\server\\share\\...) مكانتش متغطّاة
// خالص. الحل: ماسح صغير بيلقط المسار كامل لحد آخر حد فعلي.
func scrubOut(s string) string {
	s = scrubPaths(s)
	s = reUnixPath.ReplaceAllString(s, "«مسار»")
	return redact(s)
}

// scrubPaths: بيستبدل أي مسار ويندوز (بحرف قرص أو UNC) بـ«مسار»، بمسافات
// وبأسماء مستخدمين فيها مسافة.
func scrubPaths(s string) string {
	b := []byte(s)
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		if n := winPathAt(b, i); n > 0 {
			out = append(out, []byte("«مسار»")...)
			i += n
			continue
		}
		out = append(out, b[i])
		i++
	}
	return string(out)
}

// winPathAt: طول مسار ويندوز بيبدأ عند i، أو صفر لو مفيش مسار هنا.
func winPathAt(b []byte, i int) int {
	isDrive := i+2 < len(b) && isAlpha(b[i]) && b[i+1] == ':' && (b[i+2] == '\\' || b[i+2] == '/')
	isUNC := i+1 < len(b) && b[i] == '\\' && b[i+1] == '\\'
	if !isDrive && !isUNC {
		return 0
	}
	if isDrive && i+3 < len(b) && b[i+3] == ' ' {
		return 0
	}
	j := i + 3
	if !isDrive {
		j = i + 2
	}
	for j < len(b) {
		c := b[j]
		switch c {
		case '"', '\'', '\n', '\r', '\t', '<', '>', '|', '*', '?':
			return j - i
		case ':':
			if j+1 >= len(b) || b[j+1] == ' ' || b[j+1] == '\t' {
				return j - i
			}
		case ' ':
			if j+1 < len(b) && (b[j+1] == ' ' || b[j+1] == ',' || b[j+1] == ')' || b[j+1] == '·') {
				return j - i
			}
			// مسافة بعد اسم ملف بامتداد معروف = نهاية المسار، والباقي نص الرسالة.
			if endsWithFileExt(b[i:j]) {
				return j - i
			}
		}
		j++
	}
	return j - i
}

// endsWithFileExt: آخر جزء من المسار اسم ملف بامتداد معروف؟
func endsWithFileExt(p []byte) bool {
	low := strings.ToLower(string(p))
	for _, ext := range []string{".log", ".txt", ".json", ".exe", ".dll", ".sys", ".msu", ".cab",
		".msi", ".tmp", ".ini", ".xml", ".dat", ".etl", ".evtx", ".bin", ".ps1", ".bat", ".cmd", ".zip"} {
		if strings.HasSuffix(low, ext) {
			return true
		}
	}
	return false
}

func isAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// publishResult: ملخص وبصمة بس — ممنوع أي تفصيلة شخصية تطلع بره الجهاز.
// 1.3.8: الرسالة بتتشفّر بمفتاح X25519 العام بتاع أنيس (اللي في المانيفست)،
// فمفيش نص مكشوف على الموضوع.
func publishResult(c *command, sum map[string]any, ok bool, why string) {
	// 1.4.54 (قاعدة عامة): سبب النتيجة بيتنقّى قبل أي نشر.
	why = scrubOut(why)
	topic := chanOutTopic()
	if topic == "" {
		return
	}
	resPub, rerr := chanResPub()
	if rerr != nil || resPub == "" {
		return
	}
	// بصمة التفاصيل الكاملة (اللي بتفضل في السجل المحلي) — للتحقق مش للعرض
	full, _ := json.Marshal(map[string]any{"sum": sum, "why": why, "cmd": c.Cmd})
	h := sha256.Sum256(full)
	for _, out := range resultPages(c, sum, ok, why, hex.EncodeToString(h[:])[:16]) {
		b, _ := json.Marshal(out)
		sealed, serr := sealResult(resPub, b, c.ID, deviceID())
		if serr != nil {
			return
		}
		req, err := http.NewRequest("POST", ntfyBase+"/"+topic, strings.NewReader(string(sealed)))
		if err != nil {
			return
		}
		req.Header.Set("Title", "ltb")
		resp, err := channelHTTPClient().Do(req)
		if err == nil {
			resp.Body.Close()
		}
	}
}

// resultTextBudget: أقصى حجم للنص الأصلي في رسالة نتيجة واحدة.
// جسم الرسالة على النقل سقفه 4096 بايت (أكبر من كده بيتحول مرفق ومابيوصلش نص)،
// والرسالة بتتشفر وبتتكتب base64 اللي بيزوّد الثلث تقريبًا، فالنص الأصلي
// لازم يفضل تحته بمسافة أمان.
const resultTextBudget = 2900

// resultPages: أي نتيجة فيها بنود (قوائم السرعة والتنظيف ونتايج التنفيذ)
// بتتقسم صفحات، وكل صفحة بتقول رقمها وعدد الصفحات وكام بند باقي.
// لو مفيش بنود، صفحة واحدة زي الأول.
func resultPages(c *command, sum map[string]any, ok bool, why, h string) []map[string]any {
	base := map[string]any{
		"v":       version,
		"ts":      time.Now().UTC().Format(time.RFC3339),
		"id":      c.ID,
		"ok":      ok,
		"summary": summaryText(c, sum, ok, why),
		"h":       h,
	}
	items, _ := sum["items"].([]map[string]any)
	if len(items) == 0 {
		return []map[string]any{base}
	}
	groups := [][]map[string]any{}
	cur := []map[string]any{}
	for _, it := range items {
		next := make([]map[string]any, 0, len(cur)+1)
		next = append(next, cur...)
		next = append(next, it)
		if len(cur) > 0 && resultPageBytes(base, next, 1, 1, 0) > resultTextBudget {
			groups = append(groups, cur)
			cur = []map[string]any{it}
			continue
		}
		cur = next
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}
	out := make([]map[string]any, 0, len(groups))
	sent := 0
	for i, g := range groups {
		sent += len(g)
		page := map[string]any{}
		for k, v := range base {
			page[k] = v
		}
		page["page"] = i + 1
		page["pages"] = len(groups)
		page["left"] = len(items) - sent
		page["items"] = g
		if len(groups) > 1 {
			page["summary"] = fmt.Sprint(base["summary"]) + " — صفحة " + strconv.Itoa(i+1) + " من " + strconv.Itoa(len(groups)) + "، والباقي " + strconv.Itoa(len(items)-sent) + " بند"
		}
		out = append(out, page)
	}
	return out
}

func resultPageBytes(base map[string]any, items []map[string]any, page, pages, left int) int {
	m := map[string]any{}
	for k, v := range base {
		m[k] = v
	}
	m["page"], m["pages"], m["left"], m["items"] = page, pages, left, items
	b, err := json.Marshal(m)
	if err != nil {
		return 1 << 30
	}
	return len(b)
}

// summaryText: سطر واحد قصير للإنسان — مفيش مسار ولا اسم برنامج ولا تفصيلة شخصية.
// summaryText: نص النتيجة. بيلفّ النص الأساسي عشان يضيف علامة التنفيذ التلقائي.
func summaryText(c *command, sum map[string]any, ok bool, why string) string {
	s := summaryTextBase(c, sum, ok, why)
	if ok && sum != nil && sum["auto"] == true {
		s += " · اتنفّذ تلقائيًا تحت الصلاحية المؤقتة"
	}
	// 1.4.54 (مراجعة QA، قاعدة عامة): أي نص ناتج لأي أمر بيتنقّى هنا — مسار
	// ويندوز باسم مستخدم مايطلعش على القناة من أي مسار كود.
	return scrubOut(s)
}

func summaryTextBase(c *command, sum map[string]any, ok bool, why string) string {
	if sum != nil && sum["pending"] == true {
		s := "الأمر بانتظار موافقة المستخدم على الجهاز، ولم يُنفَّذ بعد"
		if w, ok := sum["auto_why"].(string); ok && w != "" {
			s += " — " + w
		}
		return s
	}
	if sum != nil && sum["rejected"] == true {
		return "رفض المستخدم الأمر، ولم يحدث أي تغيير"
	}
	if sum != nil && sum["started"] == true {
		return "بدأ التنفيذ على الجهاز، والنتيجة هتوصل لوحدها لما يخلص"
	}
	if !ok {
		if why != "" {
			return "فشل: " + firstN(scrubOut(why), 160)
		}
		return "فشل دون تفاصيل"
	}
	n := func(k string) int {
		if sum == nil {
			return 0
		}
		switch v := sum[k].(type) {
		case int:
			return v
		case int64:
			// 1.4.15: الردود اللي بتتبني جوه البرنامج بتحط int64 مش float64.
			return int(v)
		case float64:
			return int(v)
		}
		return 0
	}
	switch c.Cmd {
	case "restore-point":
		// 1.4.46: اسم النقطة ووقتها ورقم تسلسلها كانوا بيفضلوا على الشاشة بس،
		// والقناة كانت تقول «نُفِّذ الأمر» من غير أي دليل.
		name, _ := sum["name"].(string)
		when, _ := sum["when"].(string)
		if when == "" {
			return restoreLine()
		}
		line := "نقطة الاستعادة اتعملت: " + name + " — " + when
		if seq := n("seq"); seq > 0 {
			line += " (تسلسل " + strconv.Itoa(seq) + ")"
		}
		return line
	case "restore-progress":
		if l, ok := sum["line"].(string); ok && l != "" {
			return l
		}
		return restoreLine()
	case "repair-flow":
		if steps, ok := sum["steps"].([]flowStepResult); ok && len(steps) > 0 {
			return "الإصلاح خلص: " + flowStepsLine(steps)
		}
		return flowLine()
	case "repair-flow-progress":
		if l, ok := sum["line"].(string); ok && l != "" {
			return l
		}
		return flowLine()
	case "repair-last":
		if l, ok := sum["line"].(string); ok && l != "" {
			return l
		}
		line, _ := repairLastLine(readLogEvents(0))
		return line
	case "dism-repair":
		step, _ := sum["step"].(string)
		line := "خلص: " + dismStepTitle(step) + " (كود " + strconv.Itoa(n("code")) + ")"
		if out, ok := sum["out"].(string); ok && out != "" {
			line += " · " + firstN(out, 160)
		}
		return line
	case "dism-repair-progress":
		if l, ok := sum["line"].(string); ok && l != "" {
			return l
		}
		return dismLine()
	case "restore-enable":
		if en, ok := sum["enabled"].(bool); ok && en {
			return "حماية النظام اتفعّلت على القرص C: مخصص " + strconv.Itoa(n("allocMB")) +
				" ميجابايت، والأقصى " + strconv.Itoa(n("maxMB")) + " ميجابايت"
		}
		return restoreEnableLine()
	case "update-diag":
		// 1.4.44: الأرقام المهمة في سطر الملخص نفسه، عشان التشخيص يوصل في القناة
		// بدل ما يفضل على الشاشة بس.
		parts := []string{}
		if v, ok := sum["failCode"].(int); ok {
			parts = append(parts, "كود dism "+strconv.Itoa(v))
		}
		if t, ok := sum["failText"].(string); ok && t != "" {
			parts = append(parts, "النص: "+firstN(t, 1200))
		}
		if t, ok := sum["failAt"].(string); ok && t != "" {
			parts = append(parts, "الوقت: "+t)
		}
		if v, ok := sum["ssu"].(string); ok && v != "" {
			line := "آخر SSU: " + v
			if w, ok := sum["ssuWhen"].(string); ok && w != "" {
				line += " (" + w + ")"
			}
			parts = append(parts, line)
		} else {
			parts = append(parts, "آخر SSU: مش مقروء")
		}
		if p, ok := sum["packages"].(int); ok {
			parts = append(parts, "حزم: "+strconv.Itoa(p))
		}
		if cb, ok := sum["cbs"].([]string); ok && len(cb) > 0 {
			parts = append(parts, "CBS: "+firstN(cb[len(cb)-1], 140))
		}
		if len(parts) == 0 {
			return "تشخيص رفض التحديث اتنفّذ — التفاصيل على شاشة البرنامج"
		}
		return "تشخيص رفض التحديث · " + strings.Join(parts, " · ")
	case "panel":
		if sum != nil && sum["opened"] == true {
			return "اللوحة اتفتحت على الشاشة (البورت " + strconv.Itoa(n("port")) + ")"
		}
		return "مش قادر أفتح نافذة المتصفح. البرنامج شغال، واللوحة على http://127.0.0.1:" + strconv.Itoa(n("port"))
	case "ping":
		s := "القناة تعمل، النسخة " + version
		if sum != nil {
			if known, ok := sum["elevKnown"].(bool); ok && !known {
				s += "، الصلاحية: مش قادر أقراها"
			} else if el, ok := sum["elevated"].(bool); ok {
				if el {
					s += "، الصلاحية: مسؤول"
				} else {
					s += "، الصلاحية: مش مسؤول"
				}
			}
			if pid := n("pid"); pid > 0 {
				s += "، العملية " + strconv.Itoa(pid)
			}
		}
		return s
	case "scan":
		partial := sum != nil && sum["partial"] == true
		head := "فحص كامل: "
		if partial {
			head = "فحص جزئي لحد الآن: "
		}
		s := head + strconv.Itoa(n("issues")) + " ملاحظة، " + strconv.Itoa(n("high")) + " مهمة، " + strconv.Itoa(n("missing")) + " قياس غير مكتمل"
		if sum != nil {
			if cats, ok := sum["cats"].(string); ok && cats != "" {
				s += ". الفئات: " + cats
			}
		}
		return s
	case "scan-detail":
		if sum != nil {
			if s, ok := sum["line"].(string); ok && s != "" {
				return s
			}
		}
		return "تفاصيل آخر فحص غير متاحة"
	case "recycle-probe":
		rep := recycleProbe(recycleRoots(), currentUserSID(), openForDeleteWindows)
		return rep.Summary
	case "reclaim-list":
		items, _ := sum["items"].([]reclaimAction)
		if len(items) == 0 {
			return "خطوات التفضية غير متاحة"
		}
		parts := []string{}
		for _, it := range items {
			s := it.ID + "="
			if it.Measured {
				s += fmtB(float64(it.Bytes))
			} else {
				s += "مش مقاس"
			}
			if it.NeedsReboot {
				s += " (بعد ريستارت)"
			}
			parts = append(parts, s)
		}
		return "خطوات التفضية على " + fmt.Sprint(sum["drive"]) + ": " + strings.Join(parts, " · ")
	case "reclaim-apply":
		r, _ := sum["result"].(reclaimResult)
		line := r.Name + ": "
		if r.OK {
			line += "تم"
		} else {
			line += "فشل — " + r.Why
		}
		line += " · قبل " + fmtB(float64(r.Before)) + " · بعد " + fmtB(float64(r.After))
		if r.FreedOK {
			line += " · اتفرّج " + fmtB(float64(r.Freed))
		}
		line += " · فاضي " + sysDriveLetter() + " من " + fmtB(float64(r.FreeBefore)) + " لـ" + fmtB(float64(r.FreeAfter))
		if r.NeedsReboot {
			line += " · محتاج ريستارت"
		}
		return line
	case "space":
		if r, ok := sum["reply"].(spaceCmdReply); ok {
			return spaceCmdText(r)
		}
		return "قياس المساحة غير متاح"
	case "space-top":
		items, _ := sum["items"].([]map[string]any)
		if len(items) == 0 {
			return "مقدرتش أقرا مجلدات القرص"
		}
		parts := []string{}
		for i, it := range items {
			if i >= 3 {
				break
			}
			b, _ := it["bytes"].(int64)
			parts = append(parts, fmt.Sprint(it["name"])+" "+fmtB(float64(b)))
		}
		fr, _ := sum["free"].(int64)
		tt, _ := sum["total"].(int64)
		return "أكبر المجلدات: " + strings.Join(parts, "، ") + " — والفاضي " + fmtB(float64(fr)) + " من " + fmtB(float64(tt))
	case "clean-last":
		if r, ok := readCleanLast(); ok {
			if len(r.Batch) > 0 {
				okN, freedMB := 0, int64(0)
				names := []string{}
				for _, b := range r.Batch {
					if b.OK {
						okN++
						freedMB += b.Freed / (1024 * 1024)
					}
					names = append(names, b.Name)
				}
				return fmt.Sprintf("آخر تنفيذ: دفعة تنظيف من %d بند (%s)، نجح %d، تحرّر %d ميجابايت",
					len(r.Batch), strings.Join(names, "، "), okN, freedMB)
			}
			// 1.4.57: الرقم اللي يهم: اتمسح كام، واتخطى كام وليه — بأسباب عربية.
			line := fmt.Sprintf("آخر تنفيذ %s: تحرّر %s، اتمسح %d ملف، واتخطى %d", r.Item, humanBytes(r.Freed), r.Deleted, r.Failed)
			if len(r.Reasons) > 0 {
				keys := make([]string, 0, len(r.Reasons))
				for k := range r.Reasons {
					keys = append(keys, k)
				}
				sortStrings(keys)
				parts := make([]string, 0, len(keys))
				for _, k := range keys {
					parts = append(parts, k+" ("+strconv.Itoa(r.Reasons[k])+")")
				}
				line += ". أسباب التخطي: " + strings.Join(parts, " · ")
			}
			return line
		}
		return "مفيش تنفيذ تنظيف مسجّل"
	case "log":
		// 1.3.57: العدّاد نفسه بيطلع في الرد، مش سطر واحد يقول «قُرئ».
		// أسماء الأحداث من قاموس ثابت ومفيش أي نص حر.
		head := "سجل: " + strconv.Itoa(n("lines")) + " سطر قُرئ"
		if evs, ok := sum["events"].(map[string]int); ok && len(evs) > 0 {
			keys := make([]string, 0, len(evs))
			for k := range evs {
				keys = append(keys, k)
			}
			sortStrings(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				parts = append(parts, k+" "+strconv.Itoa(evs[k]))
			}
			head += ". الأنواع: " + strings.Join(parts, "، ")
		}
		return head
	case "diag":
		return "قُرئ تقرير التشخيص على الجهاز"
	case "patch":
		return "طُبِّق باتش على سكريبت القياس «" + c.Arg + "»"
	case "config":
		return "تغيّر عنوان التحديث في الإعدادات"
	case "restart":
		return "البرنامج يعيد التشغيل"
	case "detail":
		return detailLine(sum)
	case "speed-list":
		return "قائمة السرعة: " + strconv.Itoa(n("n")) + " بند بدء تشغيل، منها " + strconv.Itoa(n("applies")) + " قابل للتعديل"
	case "facts":
		if s, ok := sum["line"].(string); ok && s != "" {
			return "أرقام الجهاز: " + s
		}
		return "قُرئت أرقام الجهاز"
	case "clean-list":
		return "قائمة التنظيف: " + strconv.Itoa(n("n")) + " بند، منها " + strconv.Itoa(n("applies")) + " قابل للتنفيذ، والفاضي " + strconv.Itoa(n("free_mb")) + " ميجابايت"
	case "clean-own":
		line := "تنظيف المجلدات المقفولة: " + strconv.Itoa(n("n")) + " مجلد، اتمسح " + strconv.Itoa(n("deleted")) +
			"، وفشل " + strconv.Itoa(n("failed"))
		// 1.4.61 (ملاحظة الجودة): «تحرّر 0» وهو مش مقاس = كدب. الرقم بيتقال
		// بس لو فيه قياس، وغير كده بنقول فيه كام مجلد مش مقاس.
		if _, ok := sum["freed_mb"]; ok {
			line += "، وتحرّر " + strconv.Itoa(n("freed_mb")) + " ميجابايت"
		}
		if u := n("unmeasured"); u > 0 {
			line += "، وفيه " + strconv.Itoa(u) + " مجلد مش مقاس"
		}
		return line + "، والفاضي " + strconv.Itoa(n("free_before_mb")) + " ← " + strconv.Itoa(n("free_after_mb")) + " ميجابايت"
	case "clean-skips":
		line := "الملفات اللي ما اتمسحتش: " + strconv.Itoa(n("n"))
		// 1.4.60 (رفض الجودة): «إجمالي 0 ميجابايت» وهو مش مقاس = كدب.
		if _, ok := sum["total_mb"]; ok {
			line += "، إجمالي " + strconv.Itoa(n("total_mb")) + " ميجابايت"
		}
		if u := n("unmeasured"); u > 0 {
			line += "، وفيه " + strconv.Itoa(u) + " ملف مش مقاس"
		}
		line += " — صفحة " + strconv.Itoa(n("page")) + " من " + strconv.Itoa(n("pages"))
		if why, _ := sum["why"].(string); why != "" {
			line += " · " + why
		}
		return line
	case "repair-list":
		return "بنود الإصلاح: " + strconv.Itoa(n("n")) + " بند، منها " + strconv.Itoa(n("applied")) + " مطبّق"
	case "repair-apply":
		if sum != nil {
			if t, ok := sum["title"].(string); ok && t != "" {
				return "بند الإصلاح «" + t + "» اتنفّذ، والتراجع متسجّل"
			}
		}
		return "بند الإصلاح اتنفّذ"
	case "install-advice":
		if sum != nil && sum["partial"] == true {
			if line, _ := sum["line"].(string); line != "" {
				return "قراءة الأقراص (لسه بتكمل): " + line
			}
			return "قراءة الأقراص (لسه بتكمل)"
		}
		d, why := probeInstall(nil)
		return installAdviceLine(d, why)
	case "backup-start":
		if why, _ := sum["why"].(string); why != "" {
			return "النسخة الاحتياطية ماخلصتش: " + why
		}
		line := strconv.Itoa(n("files")) + " ملف، " + humanBytes(int64(n("bytes")))
		if ok, _ := sum["verified"].(bool); ok {
			return "النسخة الاحتياطية خلصت واتحقت بالبصمة: " + line
		}
		return "النسخة الاحتياطية خلصت بس التحقق ماخلصش: " + line
	case "backup-progress":
		if running, _ := sum["running"].(bool); running {
			return "فيه نسخة احتياطية شغالة دلوقتي"
		}
		if done, _ := sum["done"].(bool); !done {
			return "مفيش نسخة احتياطية مسجّلة على الجهاز"
		}
		if why, _ := sum["why"].(string); why != "" {
			return "آخر نسخة احتياطية ماخلصتش: " + why
		}
		line := strconv.Itoa(n("files")) + " ملف، " + humanBytes(int64(n("bytes")))
		if ok, _ := sum["verified"].(bool); ok {
			return "آخر نسخة احتياطية متحققة بالبصمة: " + line
		}
		return "آخر نسخة احتياطية ماخلصتش بنجاح: " + line
	case "lcu-start":
		if why, _ := sum["why"].(string); why != "" {
			return "تحديث ويندوز ماخلصش: " + why
		}
		kbv, _ := sum["kb"].(string)
		line := "تحديث ويندوز KB" + kbv + " اتنزّل واتحقق من توقيعه"
		if inst, _ := sum["installed"].(bool); inst {
			if rb, _ := sum["reboot"].(bool); rb {
				return line + " واتثبّت — محتاج إعادة تشغيل"
			}
			return line + " واتثبّت"
		}
		return line + "، بس التثبيت ماخلصش" + lcuSpaceNote(sum)
	case "lcu-progress":
		phase, _ := sum["phase"].(string)
		whyv, _ := sum["why"].(string)
		switch phase {
		case "download":
			return "تنزيل تحديث ويندوز شغال: " + strconv.Itoa(n("pct")) + "% — " + humanBytes(int64(n("got"))) + " من " + humanBytes(int64(n("total"))) + lcuSpaceNote(sum)
		case "verify":
			return "التنزيل خلص، وبيتحقق من توقيع التحديث" + lcuElapsedNote(sum) + lcuSpaceNote(sum)
		case "install":
			return "التحديث اتحقق من توقيعه، والتثبيت شغال دلوقتي" + lcuElapsedNote(sum) + lcuSpaceNote(sum)
		case "done":
			if inst, _ := sum["installed"].(bool); inst {
				if rb, _ := sum["reboot"].(bool); rb {
					return "التحديث اتثبّت — محتاج إعادة تشغيل"
				}
				return "التحديث اتثبّت"
			}
			return "التحديث ماخلصش: " + whyv + lcuSpaceNote(sum)
		case "failed":
			return "التحديث فشل: " + whyv + lcuSpaceNote(sum)
		}
		return "مفيش تحديث ويندوز شغال دلوقتي"
	case "channel-state":
		return channelStateLine(time.Now())
	case "selftest":
		line, at := getLastSelftest()
		if line == "" {
			return "لسه ماعملش فحص ذاتي على الجهاز"
		}
		if at != "" {
			return "الفحص الذاتي (" + at + "): " + line
		}
		return "الفحص الذاتي: " + line
	case "iso-progress":
		// 1.4.15: السطر اللي بيروح لأنيس كان بيقول «نُفِّذ الأمر» من غير رقم.
		pct := n("percent")
		total := int64(n("total"))
		got := int64(n("downloaded"))
		if why, _ := sum["why"].(string); why != "" {
			return "التنزيل واقف: " + why
		}
		if done, _ := sum["done"].(bool); done {
			if total > 0 {
				return "التنزيل خلص: 100% (" + humanBytes(total) + ")"
			}
			return "التنزيل خلص"
		}
		if active, _ := sum["active"].(bool); !active {
			return "مفيش تنزيل شغال دلوقتي"
		}
		if total > 0 {
			return "التنزيل شغال: " + strconv.Itoa(pct) + "% — " + humanBytes(got) + " من " + humanBytes(total)
		}
		return "التنزيل شغال، والحجم لسه مش مقروء"
	case "iso-start":
		if why, _ := sum["why"].(string); why != "" {
			return "مايبدأش التنزيل: " + why
		}
		if page, _ := sum["open_page"].(string); page != "" {
			return "مايكروسوفت مارجّعتش روابط التنزيل، والصفحة اتفتحت"
		}
		return "بدأ التنزيل"
	case "speed-apply", "clean-apply":
		return applyLine(c.Cmd, sum)
	case "update":
		if sum != nil {
			if v, ok := sum["to"].(string); ok && v != "" {
				return "التحديث: نُزِّل وتُحقّق من توقيعه وبصمته، والبرنامج هيفتح على النسخة " + v
			}
		}
		return "التحديث جاهز"
	}
	return "نُفِّذ الأمر"
}

func tailLog(n int) []string {
	b, err := os.ReadFile(filepath.Join(dataDirPath(), "app.log"))
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

// redactLines: نفس تنقية التشخيص — مفيش مسار مستخدم ولا اسم جهاز ولا IP ولا بريد.
func redactLines(in []string) []string {
	out := make([]string, 0, len(in))
	for _, l := range in {
		out = append(out, redact(l))
	}
	return out
}

// ---- endpoints للواجهة ----

func registerChannel(mux *http.ServeMux) {
	if !commandChannelBuildEnabled {
		// مقفولة من الكود: المسارات موجودة بالاسم لكن ما بتقرأ ولا بتنفّذ ولا بتبعت أي حاجة،
		// وبترد برد ثابت فيه مفيش أي بيانات. مش محتاجة تكتة لأن مفيش حاجة بتتسرّب.
		closed := func(w http.ResponseWriter, r *http.Request) {
			js(w, map[string]any{"closed": true, "ok": false, "why": "قناة الأوامر مش متاحة في النسخة دي"})
		}
		for _, path := range []string{"/api/channel", "/api/channel/pending", "/api/channel/decide", "/api/channel/toggle"} {
			mux.HandleFunc(path, closed)
		}
		return
	}
	mux.HandleFunc("/api/channel", guard(func(w http.ResponseWriter, r *http.Request) {
		on, last, lastErr, stale := channelState()
		cmds := []string{}
		for k, d := range allowedCmds {
			cmds = append(cmds, k+" — "+d)
		}
		sortStrings(cmds)
		id := loadChanID()
		js(w, map[string]any{"on": on, "last": last, "lastErr": lastErr, "stale": stale, "cmds": cmds, "dev": deviceID(),
			"reject":   chanRejectGet(),
			"cmdItems": cmdItems(),
			"topic":    chanTopic(), "hasPub": id.Pub != "", "hasResPub": id.ResPub != ""})
	}))
	mux.HandleFunc("/api/channel/pending", guard(func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"items": chanPendingList()})
	}))
	// أرقام الجهاز للواجهة: نفس قراءة أمر القناة بالظبط، قراءة بس.
	mux.HandleFunc("/api/facts", guard(func(w http.ResponseWriter, r *http.Request) {
		out, err := factsPayload(time.Now())
		if err != nil {
			js(w, map[string]any{"ok": false, "why": err.Error()})
			return
		}
		out["ok"] = true
		js(w, out)
	}))
	// أحجام بنود الأمر المعلّق: بتتقاس لما الكارت يتفتح، مش وقت وصول الأمر،
	// لأن قياس خمس بنود ممكن ياخد نص دقيقة ويقفل الطابور.
	mux.HandleFunc("/api/channel/pending-items", guard(func(w http.ResponseWriter, r *http.Request) {
		c := pendingGet(r.URL.Query().Get("id"))
		if c == nil || !batchCmd(c.Cmd) {
			js(w, map[string]any{"items": []any{}, "total": 0, "known": false})
			return
		}
		items, total, known := pendingSizes(c, time.Now())
		js(w, map[string]any{"items": items, "total": total, "known": known})
	}))
	mux.HandleFunc("/api/channel/decide", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			ID      string
			Hash    string
			Approve bool
			// IDs: البنود اللي المستخدم سابها مختارة (اختياري). فاضي = كل بنود الأمر.
			IDs []string
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in)
		purgeExpiredPending(time.Now())
		want := pendingHashOf(in.ID)
		if want == "" {
			// 1.4.17: الأمر مش موجود — انتهت صلاحيته أو البرنامج اتقفل وفتح
			// واتمسحت الأوامر المعلّقة. الرسالة القديمة كانت بتقول «بصمة غير
			// مطابقة» وده بيضلّل: مفيش بصمة تتصحّح أصلًا.
			js(w, map[string]any{"ok": false, "why": "الأمر ده انتهت صلاحيته أو البرنامج اتقفل وفتح، فاتشال. اطلب أمرًا جديدًا."})
			return
		}
		if !constEq(strings.ToLower(strings.TrimSpace(in.Hash)), want) {
			js(w, map[string]any{"ok": false, "why": "بصمة الأمر غير مطابقة للمعروض. ارفضه واطلب أمرًا جديدًا."})
			return
		}
		// فلاج القناة بيتراجع لحظة التنفيذ نفسها، والقفل بيلغي أي أمر معلّق.
		if !channelEnabled() {
			takePending(in.ID)
			js(w, map[string]any{"ok": false, "why": "القناة مغلقة."})
			return
		}
		c := takePending(in.ID)
		if c == nil {
			js(w, map[string]any{"ok": false, "why": "الأمر غير موجود أو انتهى وقته. اطلب أمرًا جديدًا."})
			return
		}
		// إعادة تحقق كاملة لحظة التنفيذ: التوقيع والعمر — مفيش TOCTOU بين المعاينة والتنفيذ.
		if err := verifyCommand(c, time.Now()); err != nil {
			logEv("external-msg-rejected", nil)
			js(w, map[string]any{"ok": false, "why": firstN(errWhy(err), 160)})
			return
		}
		if !in.Approve {
			logEv("cmd-rejected", map[string]any{"id": c.ID, "cmd": c.Cmd})
			publishResult(c, map[string]any{"rejected": true}, false, "رفض المستخدم الأمر")
			js(w, map[string]any{"ok": true, "rejected": true})
			return
		}
		// 1.4.6: لو المستخدم شال بنود من الكارت، التنفيذ بيمشي على المختار بس،
		// وبعد تحقق إنه مجموعة جزئية من الأمر المعلّق. التحقق من التوقيع فوق
		// كان على الأمر الأصلي، فالاستبعاد بينقص بس ومبيزيدش حاجة.
		if len(in.IDs) > 0 {
			arg, why := chosenSubset(c, in.IDs, time.Now())
			if why != "" {
				logEv("cmd-subset-refused", map[string]any{"id": c.ID, "cmd": c.Cmd})
				publishResult(c, map[string]any{"rejected": true}, false, why)
				js(w, map[string]any{"ok": false, "why": why})
				return
			}
			c.Arg = arg
		}
		sum, err := runCommand(c)
		ok := err == nil
		why := ""
		if err != nil {
			why = firstN(err.Error(), 200)
		}
		logEv("cmd", map[string]any{"id": c.ID, "cmd": c.Cmd, "ok": ok, "approved": true, "arg": c.Arg})
		publishResult(c, sum, ok, why)
		js(w, map[string]any{"ok": ok, "why": why})
	}))
	// الصلاحية المؤقتة للتنفيذ: قراءة الحالة، فتح بمدة، أو قفل فوري.
	mux.HandleFunc("/api/channel/grant", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			js(w, grantStatus(time.Now()))
			return
		}
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct {
			Hours int
			Off   bool
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&in)
		if in.Off {
			grantClose()
			js(w, map[string]any{"ok": true, "grant": grantStatus(time.Now())})
			return
		}
		h := in.Hours
		if h <= 0 {
			h = int(execGrantDefault.Hours())
		}
		if why := grantOpen(time.Duration(h)*time.Hour, time.Now()); why != "" {
			js(w, map[string]any{"ok": false, "why": why, "grant": grantStatus(time.Now())})
			return
		}
		js(w, map[string]any{"ok": true, "grant": grantStatus(time.Now())})
	}))
	// 1.4.61: مفتاح «نفّذ من غير ما تسألني» — قراءة الحالة وفتح/قفل.
	// الفتح من هنا بس، وبضغطة المستخدم على شاشته.
	mux.HandleFunc("/api/channel/autorun", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			js(w, autoRunStatus(time.Now()))
			return
		}
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct{ On bool }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&in)
		autoRunSet(in.On)
		js(w, map[string]any{"ok": true, "autorun": autoRunStatus(time.Now())})
	}))
	mux.HandleFunc("/api/channel/toggle", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		var in struct{ On bool }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&in)
		if !in.On {
			wasOn := channelEnabled()
			setChannelOn(false)
			stopChannel()
			n := clearPending()
			logEv("channel-off", map[string]any{"cancelled": n})
			js(w, map[string]any{"ok": true, "on": false})
			// 1.4.11: القناة اتقفلت. لو مفيش تاب مفتوح دلوقتي (نبضة قديمة)
			// يبقى مفيش سبب يخلّي البرنامج عايش — بيقفل زي أي إغلاق عادي.
			go func() {
				if !wasOn {
					return
				}
				// 1.4.19: لو مفيش تاب اتفتح أصلًا في الجلسة دي، مفيش سبب يخلّي
				// البرنامج يقفل نفسه — كان بيقفل في الاختبارات وأول تشغيل.
				if lastPing.Load() == 0 {
					return
				}
				if time.Since(time.Unix(0, lastPing.Load())) < panelIdleLimit {
					return
				}
				for i := 0; i < 1200 && scanBusy(); i++ {
					time.Sleep(500 * time.Millisecond)
				}
				logEv("app-exit-close", map[string]any{"why": "channel-closed"})
				rStop("channel-closed")
				os.Exit(0)
			}()
			return
		}
		if _, err := ensureChanSuffix(); err != nil {
			js(w, map[string]any{"ok": false, "why": "لا أستطيع توليد رمز القناة: " + firstN(errWhy(err), 120)})
			return
		}
		if err := refreshChanKeys(); err != nil {
			js(w, map[string]any{"ok": false, "why": firstN(errWhy(err), 200)})
			return
		}
		setChannelOn(true)
		startChannel()
		logEv("channel-on", nil)
		js(w, map[string]any{"ok": true, "on": true, "topic": chanTopic()})
	}))
	mux.HandleFunc("/api/channel/regentopic", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون POST")
			return
		}
		s, err := newChanSuffix()
		if err != nil {
			js(w, map[string]any{"ok": false, "why": "لا أستطيع توليد رمز جديد"})
			return
		}
		id := loadChanID()
		id.Suffix = s
		id.Created = time.Now().UTC().Format(time.RFC3339)
		if err := saveChanID(id); err != nil {
			js(w, map[string]any{"ok": false, "why": "لا أستطيع حفظ الرمز الجديد"})
			return
		}
		setCursor("")
		stopChannel()
		if channelEnabled() {
			startChannel()
		}
		logEv("channel-topic-reset", nil)
		js(w, map[string]any{"ok": true, "topic": chanTopic()})
	}))
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// ===== هوية القناة على الجهاز (1.3.8) =====
//
// مفيش أي سر توقيع على الجهاز: اللي بيتخزن هو رمز الموضوع العشوائي (٨ بايت)
// والمفتاح العام بتاع أنيس ومفتاح النتايج العام. المفتاح الخاص الوحيد اللي
// بيوقّع الأوامر عند أنيس في الخزنة، ومبيدخلش الجهاز ولا أي رسالة.

type chanIdentity struct {
	Suffix  string `json:"suffix"`
	Pub     string `json:"pub,omitempty"`
	ResPub  string `json:"resPub,omitempty"`
	Created string `json:"created,omitempty"`
	Updated string `json:"updated,omitempty"`
}

func chanIDPath() string { return filepath.Join(dataDirPath(), "channel-id.json") }

var chanIDMu sync.Mutex

// chanPubTest: للاختبارات بس — مفتاح عام مؤقت بدل اللي في المانيفست.
var chanPubTest string

func loadChanID() chanIdentity {
	chanIDMu.Lock()
	defer chanIDMu.Unlock()
	var c chanIdentity
	if b, err := os.ReadFile(chanIDPath()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func saveChanID(c chanIdentity) error {
	chanIDMu.Lock()
	defer chanIDMu.Unlock()
	c.Updated = time.Now().UTC().Format(time.RFC3339)
	if err := os.MkdirAll(dataDirPath(), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	tmp := chanIDPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, chanIDPath())
}

// newChanSuffix: ٨ بايت عشوائية = ١٣ حرف base32 صغير. مش مشتق من معرّف الجهاز.
func newChanSuffix() (string, error) {
	b := make([]byte, chanSuffixLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)), nil
}

func ensureChanSuffix() (string, error) {
	c := loadChanID()
	if c.Suffix != "" {
		return c.Suffix, nil
	}
	suf, err := newChanSuffix()
	if err != nil {
		return "", err
	}
	c.Suffix = suf
	c.Created = time.Now().UTC().Format(time.RFC3339)
	if err := saveChanID(c); err != nil {
		return "", err
	}
	return suf, nil
}

// deviceIDFn: نقطة استبدال للاختبار (1.4.90).
var deviceIDFn = deviceID

// chanSuffixNow (1.4.90): رمز الموضوع مشتق من معرّف الجهاز، مش عشوائي.
// السبب: الرمز العشوائي محدش يعرفه غير بشاشة المستخدم، فلو اتغيّر أو ضاع
// الجهاز بيسكت ومفيش طريقة أكتشفه. المشتق بيتحسب من برّه بمعرّف الجهاز.
func chanSuffixNow() string {
	if d := strings.TrimSpace(deviceIDFn()); d != "" {
		sum := sha256.Sum256([]byte("ltb-chan-v1|" + d))
		return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:8]))
	}
	// مفيش معرّف جهاز (نادر): نرجع للرمز المخزون بدل ما نسكت.
	return loadChanID().Suffix
}

func chanTopic() string {
	sfx := chanSuffixNow()
	if sfx == "" {
		return ""
	}
	return chanInPrefix + sfx
}

func chanOutTopic() string {
	sfx := chanSuffixNow()
	if sfx == "" {
		return ""
	}
	return chanOutPrefix + sfx
}

// refreshChanKeysFn: نقطة استبدال للاختبار (1.4.90) — السحب من المانيفست
// بيتحرّب من غير شبكة.
var refreshChanKeysFn = refreshChanKeys

// chanPubKeyMissing: هل مفتاح التحقق ناقص؟ (الحارس والواجهة بيستخدموه)
func chanPubKeyMissing() bool {
	pub, err := chanPubKey()
	return err != nil || strings.TrimSpace(pub) == ""
}

// chanPubKey: المفتاح العام اللي بيتحقق بيه من توقيع الأوامر.
func chanPubKey() (string, error) {
	if chanPubTest != "" {
		return chanPubTest, nil
	}
	c := loadChanID()
	if strings.TrimSpace(c.Pub) == "" {
		return "", errors.New("مفتاح القناة غير مضبوط على الجهاز")
	}
	return strings.TrimSpace(c.Pub), nil
}

func chanResPub() (string, error) {
	c := loadChanID()
	if strings.TrimSpace(c.ResPub) == "" {
		return "", errors.New("مفتاح نتائج القناة غير مضبوط")
	}
	return strings.TrimSpace(c.ResPub), nil
}

// refreshChanKeys: بيقرا المانيفست الموقّع بـk1 وياخد منه المفتاحين العامين.
// التحقق هنا توقيع + صلاحية بس: المانيفست مش لازم يكون أحدث من النسخة الشغالة.
func refreshChanKeys() error {
	u := updateManifestURL()
	if strings.TrimSpace(u) == "" {
		return errors.New("مفيش عنوان مانيفست مضبوط في البرنامج")
	}
	m, err := fetchManifest(u)
	if err != nil {
		return err
	}
	if err := verifySignature(m); err != nil {
		return err
	}
	exp, err := time.Parse(time.RFC3339, strings.TrimSpace(m.Expires))
	if err != nil || !time.Now().Before(exp) {
		return errors.New("المانيفست منتهي الصلاحية، فمش هاخد منه مفتاح القناة")
	}
	if strings.TrimSpace(m.ChanPub) == "" {
		return errors.New("المانيفست الموقّع مش فيه مفتاح قناة")
	}
	pb, err := base64.StdEncoding.DecodeString(strings.TrimSpace(m.ChanPub))
	if err != nil || len(pb) != ed25519.PublicKeySize {
		return errors.New("مفتاح القناة في المانيفست تالف")
	}
	c := loadChanID()
	c.Pub = strings.TrimSpace(m.ChanPub)
	if strings.TrimSpace(m.ResPub) != "" {
		rb, rerr := base64.StdEncoding.DecodeString(strings.TrimSpace(m.ResPub))
		if rerr != nil || len(rb) != 32 {
			return errors.New("مفتاح نتائج القناة في المانيفست تالف")
		}
		c.ResPub = strings.TrimSpace(m.ResPub)
	}
	return saveChanID(c)
}

const chanResDomain = "ltb-chan-res-v1"

// sealResult: بيشفّر نتيجة الأمر للمفتاح العام بتاع أنيس (X25519) بمفتاح مؤقت
// لكل رسالة، والربط الإضافي بيربطها بمعرّف الأمر والجهاز فمفيش نقل بين الأوامر.
func sealResult(resPubB64 string, plain []byte, cmdID, dev string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(resPubB64)
	if err != nil || len(raw) != 32 {
		return nil, errors.New("مفتاح النتائج تالف")
	}
	recipient, err := ecdh.X25519().NewPublicKey(raw)
	if err != nil {
		return nil, err
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := eph.ECDH(recipient)
	if err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, []byte(chanResDomain), []byte("res")), key); err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	aad := []byte(chanResDomain + "\n" + cmdID + "\n" + dev)
	sealed := aead.Seal(nonce, nonce, plain, aad)
	return json.Marshal(map[string]any{
		"v": 1,
		"e": base64.StdEncoding.EncodeToString(eph.PublicKey().Bytes()),
		"c": base64.StdEncoding.EncodeToString(sealed),
	})
}

// restartSelf: إعادة تشغيل البرنامج. متغيّر عشان الاختبارات تستبدله بدل ما تشغّل عملية حقيقية.
// newInstanceServing: هل فيه نسخة جديدة (غير اللي شغالة دلوقتي) بتسمع على البورت؟
var newInstanceServing = func(prevPid int) bool {
	in := readInstance()
	if in == nil || in.Port <= 0 || in.Pid == prevPid || !procAlive(in.Pid) {
		return false
	}
	d := net.Dialer{Timeout: 700 * time.Millisecond}
	conn, err := d.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", in.Port))
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// waitNewInstance: بنستنى النسخة الجديدة تبقى هي اللي بترد فعلاً قبل ما نقول إن
// إعادة التشغيل نجحت. لو ما ردّتش، فشل صريح — مش "restarting" كدبة.
func waitNewInstance(prevPid, tries int, pause func()) error {
	for i := 0; i < tries; i++ {
		if newInstanceServing(prevPid) {
			return nil
		}
		pause()
	}
	return errors.New("النسخة الجديدة ما ردّتش بعد إعادة التشغيل، والنسخة القديمة لسه شغالة — اقفل البرنامج وافتحه بإيدك")
}

// restartOps: خطوات إعادة التشغيل/الرفع، مفصولة عشان تتختبر بالترتيب الصح.
type restartOps struct {
	release func()
	remove  func()
	spawn   func() error
	acquire func()
	wait    func(prev int) error
}

// restartOrElevate: الترتيب اللي بيحل الحالة: نحرر القفل ونمسح ملف النسخة الأول،
// بعدها نفتح النسخة الجديدة، بعدها نستنى الجديدة ترد فعلاً، وبعدها نقفل.
// لو أي خطوة فشلت، بنرجع القفل ومابنخرجش.
func restartOrElevate(prev int, o restartOps) error {
	o.release()
	o.remove()
	if err := o.spawn(); err != nil {
		o.acquire()
		return err
	}
	if err := o.wait(prev); err != nil {
		o.acquire()
		return err
	}
	return nil
}

var restartSelf = func() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	prev := os.Getpid()
	err = restartOrElevate(prev, restartOps{
		release: releaseSingle,
		remove:  func() { os.Remove(instPath()) },
		spawn:   func() error { _, e := spawnDetached(exe); return e },
		acquire: func() { acquireSingle() },
		wait:    func(p int) error { return waitNewInstance(p, 50, func() { time.Sleep(500 * time.Millisecond) }) },
	})
	if err != nil {
		return err
	}
	go func() { time.Sleep(300 * time.Millisecond); os.Exit(0) }()
	return nil
}

// elevateSelf: نفس الترتيب لكن النسخة الجديدة مرفوعة بUAC.
func elevateSelf() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	prev := os.Getpid()
	start := time.Now()
	var att elevationAttempt
	var h uintptr
	logEv("elevate-attempt", map[string]any{"exe": exe, "argc": len(os.Args) - 1})
	err = restartOrElevate(prev, restartOps{
		release: releaseSingle,
		remove:  func() { os.Remove(instPath()) },
		spawn: func() error {
			att, h = relaunchElevatedDetailed(exe, os.Args[1:])
			// المسار الكامل ونتيجة النداء وكود الخطأ بيتسجلوا قبل أي حكم.
			logEv("elevate-shell", map[string]any{"exe": exe, "started": att.Started,
				"shellErr": att.ShellErr, "instApp": att.InstApp, "childPid": att.Pid})
			if !att.Started {
				return errors.New(elevationMessage(att))
			}
			return nil
		},
		acquire: func() { acquireSingle() },
		wait: func(p int) error {
			if err := waitNewInstance(p, 60, func() { time.Sleep(500 * time.Millisecond) }); err != nil {
				att.WaitedMs = int(time.Since(start).Milliseconds())
				att.Exited, att.ExitCode = childState(h)
				if att.Exited {
					att.LogEv, att.LogAr = elevationLogReason(start)
				}
				logEv("elevate-wait-failed", map[string]any{"childPid": att.Pid, "exited": att.Exited,
					"exitCode": att.ExitCode, "logEv": att.LogEv, "waitedMs": att.WaitedMs})
				return errors.New(elevationMessage(att))
			}
			return nil
		},
	})
	closeChildHandle(h)
	if err != nil {
		return err
	}
	go func() { time.Sleep(300 * time.Millisecond); os.Exit(0) }()
	return nil
}
