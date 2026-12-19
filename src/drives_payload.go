package main

// 1.4.56: تحويل قراءة الأقراص لحمولة القناة — دالة واحدة مشتركة عشان تتختبر
// على أي نظام، مش جوه كود ويندوز بس.

// drivesPayload: قايمة الأقراص + أرقام C لو موجود. hasC يعني إن C اتقري فعلًا،
// فأرقامه حقيقية مش مخترعة.
func drivesPayload(drives []diskInfo) (list []map[string]any, free, total int64, hasC bool) {
	list = make([]map[string]any, 0, len(drives))
	for _, d := range drives {
		list = append(list, map[string]any{
			"Letter": d.Letter, "Kind": d.Kind, "FS": d.FS, "Label": d.Label,
			"Total": d.Total, "Free": d.Free, "OK": d.OK,
		})
		if d.Letter == "C:" {
			free, total, hasC = d.Free, d.Total, true
		}
	}
	return list, free, total, hasC
}
