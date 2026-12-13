> **ملغي** — المستخدم اختار Tailscale. مفيش أي جزء من كلاودفلير في البناء. التصميم الجديد في DESIGN-1.3-tailscale.md

> نتيجة اختبار عملي قبل الإلغاء (للعلم): نفق trycloudflare فضل بنفس الرابط بعد قطع الاتصال ~٥٠ ثانية
> (curl رجع 502 أثناء القطع، وبعد الرجوع رجع نفس الرابط واشتغل). الرابط بيتغير لما العملية نفسها تتعاد.

# تصميم الوصول من خارج الشبكة (1.3) — مسودة اتبعتت للوالد ٨ ديسمبر ٢٠٢٦
(مفيش تنفيذ لحد ما ترجع ملاحظات أنيسة. المستخدم طلب إن طريقة التنفيذ تتراجع معاها الأول.)

## الخيار: Cloudflare Quick Tunnel (cloudflared)
- مفيش حساب/دومين/فلوس. الاتصال outbound من اللاب. مفيش بورت مفتوح ولا port forwarding.
- TLS صحيح من كلاودفلير → الموبايل مش هيشوف تحذير شهادة.
- WebSocket مدعوم (توثيق كلاودفلير: quick tunnels handle WebSocket upgrades).

## مصادر اتأكدت منها (٨ ديسمبر ٢٠٢٦)
- https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/do-more-with-tunnels/trycloudflare/
  «You do not need a Cloudflare account or domain». القيود: مفيش ضمان استمرارية، ٢٠٠ طلب
  متزامن، مفيش SSE، الرابط بيتغير كل مرة النفق يتفتح، و«للاختبار والتطوير».
  --allowed-mail (PIN على الإيميل) متاح ويحتاج cloudflared >= 2026.9.2.
- آخر إصدار: cloudflared 2026.12.0 (2026-12-03). cloudflared-windows-amd64.exe =
  55,584,112 بايت. https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.exe
  (مفيش ملف checksums في الـrelease؛ التحقق = Authenticode signature من Cloudflare.)
- https://developers.cloudflare.com/sandbox/sdk/guides/websocket-connections/ (quick tunnels + WS)
- https://localhost.run/docs/ — بديل بدون حساب وبدون تنزيل (SSH -R)، محتاج ssh.exe.

## الشكل التقني
- مستمع HTTP محلي على 127.0.0.1:0 — نفس الـhandler ونفس الصفحة والـWS.
- cloudflared كعملية ابن: https://<random>.trycloudflare.com → 127.0.0.1:<port>.
- نفس الكود ٨ أرقام/الكوكي/جلسة واحدة/٢٠ دقيقة/قفل فوري.
- عنوان العميل من CF-Connecting-IP، ويتصدّق بس لو الطلب جاي من النفق (CF-Ray + اتصال من loopback).
- الوضع المحلي مستقل وممكن يشتغل معاه.

## الواجهة
حالة (مقفول/بيتصل/شغال) + الرابط + نسخ + «اقفل الاتصال الخارجي». إعادة اتصال تلقائية بنفس
الرابط طول ما العملية شغالة. قفل مع قفل البرنامج. اقتراح: قفل تلقائي بعد ١٠ دقايق بدون جلسة.

## قرارات مفتوحة (مستنية الوالد/أنيسة)
١) الاعتماد على خدمة مجانية بدون ضمان ومكتوب إنها للاختبار؟
٢) --allowed-mail كطبقة زيادة ولا اختياري؟
٣) النفق يتقفل مع آخر جلسة ولا يفضل لحد ما المستخدم يقفله؟

## الاختبارات المخططة
٤٣ فحص الحالية + الوضع الخارجي (صفحة الدخول من الرابط العام، الكود، كادرات WS،
CF-Connecting-IP، القفل بيفرّق بين عنوانين)، قطع نت ورجوع، الزر بيقفل النفق فعلًا،
ومفيش بورت مفتوح على الشبكة.
