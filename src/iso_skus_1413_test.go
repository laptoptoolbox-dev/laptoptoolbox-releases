package main

// 1.4.13: رد مايكروسوفت بيرجع JSON متلفّف في علامات تنصيص ومهروب.
// من غير فك التغليف الـUnmarshal بيفشل، والقايمة كلها تبقى فاضية،
// والتنزيل مبيبدأش. الاختبار ده بيشتغل على نفس الشكل اللي الجهاز شافه.

import (
	"encoding/json"
	"testing"
)

func TestParseMSSkusUnwrapsQuotedJSON(t *testing.T) {
	inner := `{"ValidationContainer":{"Errors":[]},"Skus":[{"ID":"27122","Language":"Arabic","LocalizedProductDisplayName":"Windows 10"},{"ID":"27123","Language":"English (United States)","LocalizedProductDisplayName":"Windows 10"}]}`
	wrapped, _ := json.Marshal(inner) // نفس التلفيف: نص فيه JSON مهروب

	skus, why := parseMSSkus(wrapped)
	if why != "" {
		t.Fatalf("الرد المتلفّف اترفض: %s", why)
	}
	if len(skus) != 2 {
		t.Fatalf("عدد اللغات المقروءة غلط: %d", len(skus))
	}
	if skus[0].Language != "Arabic" || skus[0].ID != "27122" {
		t.Fatalf("أول لغة غلط: %+v", skus[0])
	}
	// ومنطق الاختيار لازم يلاقيها.
	if s, ok := pickSkuForLanguage(skus, "Arabic"); !ok || s.ID != "27122" {
		t.Fatalf("اختيار العربي فشل: %+v ok=%v", s, ok)
	}
}

// الرد العادي (من غير تلفيف) لازم يفضل شغال زي الأول.
func TestParseMSSkusPlainJSONStillWorks(t *testing.T) {
	plain := []byte(`{"ValidationContainer":{"Errors":[]},"Skus":[{"ID":"1","Language":"English (United States)","LocalizedProductDisplayName":"Windows 11"}]}`)
	skus, why := parseMSSkus(plain)
	if why != "" || len(skus) != 1 {
		t.Fatalf("الرد العادي اتكسر: why=%s len=%d", why, len(skus))
	}
}
