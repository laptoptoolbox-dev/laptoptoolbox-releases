package main

// 1.3.58: المحرك المحلي — تشغيل موديل مفتوح على جهاز المستخدم نفسه.
//
// الفكرة: البرنامج ده تطبيق ويندوز أصلي، فمفيش أصل صفحة ولا CORS ولا حجب من
// المتصفح: هو بيتكلم مع 127.0.0.1 بعميل HTTP عادي. اللي بيعمل هنا:
//  ١) بيدوّر على سيرفر شغال (LM Studio 1234، Ollama 11434، llama.cpp 8080).
//  ٢) بيعرض الموديلات اللي السيرفر ده بيقدمها، والمستخدم يختار.
//  ٣) بيشغّل الدردشة SSE من نفس الـendpoint المتوافق مع OpenAI.
//  ٤) لو مفيش سيرفر شغال، بيقولها في جملة واحدة عربية ومعاها الخطوة الجاية.
//  ٥) بيرشّح حجم موديل من الرام والمساحة الفاضية على الجهاز، مش بسؤال للمستخدم.
//
// القاعدة الحاكمة: قراءة فقط. مفيش أي حاجة بتشغّل سيرفر أو بتوقفه أو بتنزّل
// موديل. السيرفرات اللي بيدوّر عليها لازم يكون المستخدم شغّلها بنفسه.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// aiServers: القايمة الثابتة. المستخدم بيختار مفتاح من هنا، مش عنوان URL،
// فمفيش أي طريقة تخلّي البرنامج يبعت طلب لعنوان من برّه.
var aiServers = []struct {
	Key  string
	Name string
	Addr string
}{
	{"lmstudio", "LM Studio", "127.0.0.1:1234"},
	{"ollama", "Ollama", "127.0.0.1:11434"},
	{"llamacpp", "llama.cpp", "127.0.0.1:8080"},
}

const aiProbeTimeout = 1500 * time.Millisecond

// aiBase: عنوان السيرفر من المفتاح، أو خطأ عربي لو المفتاح مش معروف.
func aiBase(key string) (string, string, error) {
	for _, s := range aiServers {
		if s.Key == key {
			return "http://" + s.Addr, s.Name, nil
		}
	}
	return "", "", errors.New("سيرفر غير معروف — اختار واحد من القايمة")
}

// portOpen: هل فيه حاجة بتسمع على المنفذ؟ (TCP بس، من غير أي طلب)
func portOpen(addr string, d time.Duration) bool {
	c, err := net.DialTimeout("tcp", addr, d)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// aiProbe: بيدوّر على السيرفرات التلاتة بالتوازي، ١.٥ ثانية للمنفذ.
func aiProbe() ([]map[string]any, string) {
	type res struct {
		key string
		up  bool
	}
	ch := make(chan res, len(aiServers))
	for _, s := range aiServers {
		go func(key, addr string) { ch <- res{key, portOpen(addr, aiProbeTimeout)} }(s.Key, s.Addr)
	}
	up := map[string]bool{}
	for i := 0; i < len(aiServers); i++ {
		r := <-ch
		up[r.key] = r.up
	}
	out := []map[string]any{}
	first := ""
	for _, s := range aiServers {
		out = append(out, map[string]any{"key": s.Key, "name": s.Name, "addr": s.Addr, "up": up[s.Key]})
		if first == "" && up[s.Key] {
			first = s.Key
		}
	}
	return out, first
}

// aiHint (1.3.59): الجملة بتطلع بس لما مفيش سيرفر شغال فعلًا. قبل كده كانت
// بتطلع دايمًا حتى لو فيه سيرفر شغال، فالرد كان بيقول حاجتين متضادتين.
func aiHint(up string) string {
	if up != "" {
		return ""
	}
	return "مفيش سيرفر موديلات شغال على الجهاز دلوقتي. شغّل LM Studio (أو Ollama) الأول، وبعدها اضغط «دوّر تاني»."
}

// aiCORSNote: الحقيقة كاملة في سطرين: البرنامج مش محتاج CORS لأنه بيتكلم
// مع السيرفر بنفسه؛ ومتصفح (زي أي صفحة ويب) هو اللي بيحتاجها.
func aiCORSNote() string {
	return "البرنامج ده بيكلم السيرفر بنفسه من غير متصفح، فمش محتاج تفعيل CORS عشان يشتغل. لكن لو جرّبت نفس السيرفر من صفحة ويب: LM Studio لازم يتشغّل بـ--cors، وOllama لازم OLLAMA_ORIGINS، وده سبب إن الطلب ممكن يترفض هناك."
}

// aiRecTiers: أحجام تقريبية لموديل GGUF بضغط Q4، بالجيجابايت.
var aiRecTiers = []struct {
	Label string
	Need  float64 // جيجابايت رام للموديل + سياق
}{
	{"1B–3B (Q4، حوالي ١–٢ جيجا)", 2.2},
	{"7B–8B (Q4، حوالي ٤–٥ جيجا)", 4.5},
	{"13B–14B (Q4، حوالي ٨–٩ جيجا)", 8.5},
	{"30B+ (Q4، حوالي ١٩ جيجا وأكثر)", 19},
}

// aiRecommend: الحجم المناسب من الرام والمساحة الفاضية على الجهاز.
// بيدور على أكبر حجم بيسع في: ٦٠٪ من الرام الكلية، و٩٠٪ من الرام الفاضية،
// ونص المساحة الفاضية على القرص. لو ولا واحد بسع، بيقول أصغر حجم ومحذّر.
func aiRecommend(total, free int64, diskFree int64, ok bool) (string, string) {
	if !ok || total <= 0 {
		return aiRecTiers[0].Label, "مقدرتش أقرا ذاكرة الجهاز، فالأمان إنك تبدأ بأصغر موديل."
	}
	totalGB := float64(total) / (1024 * 1024 * 1024)
	freeGB := float64(free) / (1024 * 1024 * 1024)
	diskGB := float64(diskFree) / (1024 * 1024 * 1024)
	budget := totalGB * 0.60
	if f := freeGB * 0.90; f < budget {
		budget = f
	}
	if diskGB > 0 {
		if d := diskGB * 0.50; d < budget {
			budget = d
		}
	}
	chosen := aiRecTiers[0]
	for _, t := range aiRecTiers {
		if t.Need <= budget {
			chosen = t
		}
	}
	why := fmt.Sprintf("الرام عندك %.1f جيجا، الفاضي منها %.1f جيجا، وفاضي على القرص %.1f جيجا — فالحجم اللي بيسع بأمان هو %s.",
		totalGB, freeGB, diskGB, chosen.Label)
	if budget < aiRecTiers[0].Need {
		why = fmt.Sprintf("الرام عندك %.1f جيجا والفاضي %.1f جيجا بس، وفاضي على القرص %.1f جيجا — يعني حتى أصغر موديل هيكون ضيق. اقفل شوية برامج الأول، أو ابدأ بـ%s وقلّل السياق.",
			totalGB, freeGB, diskGB, chosen.Label)
	}
	return chosen.Label, why
}

// aiHTTP: عميل واحد، من غير مهلة إجمالية (الدردشة ستريمنج)، بمهلة في السياق.
var aiHTTP = &http.Client{Timeout: 0}

// aiBudgetGB (1.4.0): الميزانية الحقيقية للموديل على الجهاز ده، بنفس قاعدة
// الترشيح: ٦٠٪ من الرام الكلية، ٩٠٪ من الفاضية، ونص المساحة الفاضية.
func aiBudgetGB(total, free int64, diskFree int64, ok bool) float64 {
	if !ok || total <= 0 {
		return 0
	}
	b := float64(total) / (1024 * 1024 * 1024) * 0.60
	if f := float64(free) / (1024 * 1024 * 1024) * 0.90; f < b {
		b = f
	}
	if diskFree > 0 {
		if d := float64(diskFree) / (1024 * 1024 * 1024) * 0.50; d < b {
			b = d
		}
	}
	return b
}

// aiModelSizeB: حجم الموديل بالمليار من اسمه. الحقيقة إن السيرفر مش بيقول
// الحجم في /v1/models، فالرقم ده استنتاج من الاسم (زي 3b أو 7b أو 1.5b).
// عشان كده أي واجهة بتعرضه لازم تقول إنه تقدير من الاسم، مش رقم من السيرفر.
func aiModelSizeB(id string) (float64, bool) {
	low := strings.ToLower(id)
	best := 0.0
	found := false
	for i := 0; i < len(low); i++ {
		if low[i] < '0' || low[i] > '9' {
			continue
		}
		j := i
		dot := false
		for j < len(low) && ((low[j] >= '0' && low[j] <= '9') || (low[j] == '.' && !dot)) {
			if low[j] == '.' {
				dot = true
			}
			j++
		}
		if j < len(low) && low[j] == 'b' && (j+1 == len(low) || low[j+1] < 'a' || low[j+1] > 'z') {
			var v float64
			fmt.Sscanf(low[i:j], "%f", &v)
			if v >= 0.5 && v <= 1000 && v > best {
				best, found = v, true
			}
		}
		i = j
	}
	return best, found
}

// aiModelNeedGB: قد إيه الموديل بياخد من الرام تقريبًا (Q4 + سياق صغير).
func aiModelNeedGB(paramsB float64) float64 { return paramsB*0.75 + 0.8 }

// aiAnnotateModels: بيدي كل موديل حكم واضح: بيسع ولا لأ، وعلى أي أساس.
func aiAnnotateModels(models []map[string]any, budgetGB float64) ([]map[string]any, string) {
	fits := 0
	smallest := ""
	smallestB := 0.0
	for _, m := range models {
		id, _ := m["id"].(string)
		if b, ok := aiModelSizeB(id); ok {
			m["params_b"] = b
			m["est"] = true
			m["fits"] = aiModelNeedGB(b) <= budgetGB
			if m["fits"] == true {
				fits++
			}
			if smallest == "" || b < smallestB {
				smallest, smallestB = id, b
			}
		} else {
			m["est"] = false
			m["fits"] = false
			m["note"] = "الحجم مش معروف من الاسم"
		}
	}
	note := ""
	if len(models) > 0 && fits == 0 {
		note = "مفيش موديل محمّل بيسع في رامك الحالية. أصغر واحد عندك هو «" + smallest + "» وممكن يشتغل بس هيكون بطيء."
		if smallest == "" {
			note = "مفيش موديل محمّل بيسع في رامك الحالية، وأحجامهم مش معروفة من الأسماء."
		}
	}
	return models, note
}

// aiModels: الموديلات اللي السيرفر بيقدمها (المتوافق مع OpenAI: /v1/models).
func aiModels(key string) ([]map[string]any, error) {
	base, _, err := aiBase(key)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/v1/models", nil)
	resp, err := aiHTTP.Do(req)
	if err != nil {
		return nil, errors.New("مقدرتش أوصل للسيرفر — اتأكد إنه شغال وإن المنفذ مفتوح")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("السيرفر رد بكود %d على طلب الموديلات", resp.StatusCode)
	}
	var doc struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, errors.New("رد السيرفر مش بالشكل المتوقع — يمكن يكون ده مش سيرفر متوافق مع OpenAI")
	}
	out := []map[string]any{}
	for _, d := range doc.Data {
		if strings.TrimSpace(d.ID) != "" {
			out = append(out, map[string]any{"id": d.ID})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("السيرفر شغال بس مفيش موديل محمّل — حمّل موديل من جوه LM Studio وبعدين دوّر تاني")
	}
	return out, nil
}

// aiChat: بيبعت الدردشة للسيرفر ويعدّي الـSSE للواجهة زي ما هو.
// مفيش أي نص بيتخزن على الجهاز، ومفيش أي حاجة بتطلع بره 127.0.0.1.
func aiChat(w http.ResponseWriter, r *http.Request, in aiChatIn) {
	base, _, err := aiBase(in.Server)
	if err != nil {
		jerr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(in.Model) == "" {
		jerr(w, http.StatusBadRequest, "اختار موديل الأول")
		return
	}
	msgs := in.Messages
	if len(msgs) == 0 || len(msgs) > 40 {
		jerr(w, http.StatusBadRequest, "الرسالة فاضية أو طويلة أكتر من اللازم")
		return
	}
	body, _ := json.Marshal(map[string]any{
		"model":    in.Model,
		"messages": msgs,
		"stream":   true,
	})
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/v1/chat/completions", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := aiHTTP.Do(req)
	if err != nil {
		jerr(w, http.StatusBadGateway, "مقدرتش أوصل للسيرفر — اتأكد إنه شغال")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		jerr(w, http.StatusBadGateway, "السيرفر رفض الطلب ("+fmt.Sprint(resp.StatusCode)+"): "+firstN(strings.TrimSpace(string(b)), 200))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if _, err := io.WriteString(w, line+"\n"); err != nil {
			return
		}
		if fl != nil {
			fl.Flush()
		}
	}
}

// aiChatIn: اللي الواجهة بتبعته للدردشة.
type aiChatIn struct {
	Op       string `json:"op"`
	Server   string `json:"server"`
	Model    string `json:"model"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

// registerAI: مسار واحد لكل حاجة (حالة/موديلات/دردشة) — أقل سطح ممكن.
func registerAI(mux *http.ServeMux) {
	mux.HandleFunc("/api/ai", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			servers, up := aiProbe()
			total, free, memOK := memTotalFree()
			dfree, _, _ := freeBytes(systemDriveRoot())
			size, why := aiRecommend(total, free, dfree, memOK)
			js(w, map[string]any{
				"ok":       true,
				"servers":  servers,
				"up":       up,
				"hint":     aiHint(up),
				"cors":     aiCORSNote(),
				"rec":      map[string]any{"size": size, "why": why},
				"readonly": "البرنامج بيدوّر ويعرض ويكلم السيرفر بس. مش بيشغّل سيرفر ولا بيوقفه ولا بينزّل موديل — ده بضغطتك إنت من برّاه.",
			})
			return
		}
		if r.Method != "POST" {
			jerr(w, http.StatusMethodNotAllowed, "الطلب لازم يكون GET أو POST")
			return
		}
		var in aiChatIn
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		if err := dec.Decode(&in); err != nil {
			jerr(w, http.StatusBadRequest, "الطلب مش مقروء — ابعت العملية واسم السيرفر")
			return
		}
		switch in.Op {
		case "models":
			list, err := aiModels(in.Server)
			if err != nil {
				jerr(w, http.StatusBadGateway, err.Error())
				return
			}
			total, free, memOK := memTotalFree()
			dfree, _, _ := freeBytes(systemDriveRoot())
			budget := aiBudgetGB(total, free, dfree, memOK)
			list, note := aiAnnotateModels(list, budget)
			js(w, map[string]any{"ok": true, "models": list, "budget_gb": budget, "fit_note": note,
				"est_note": "الأحجام تقدير من اسم الموديل، لأن السيرفر مش بيقول الحجم في قايمة الموديلات."})
		case "chat":
			aiChat(w, r, in)
		default:
			jerr(w, http.StatusBadRequest, "عملية غير معروفة — المتاح: جلب الموديلات أو الدردشة")
		}
	}))
}

// systemDriveRoot: جذر قرص النظام، أو C:\ لو مش معروف.
func systemDriveRoot() string {
	sd := os.Getenv("SystemDrive")
	if sd == "" {
		sd = "C:"
	}
	return sd + `\`
}
