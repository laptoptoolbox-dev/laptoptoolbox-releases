'use strict';
(function () {
  const q = (s) => document.querySelector(s);
  const mk = (t, c, x) => { const e = document.createElement(t); if (c) e.className = c; if (x != null) e.textContent = x; return e; };
  const setT = (id, t) => { const e = q(id); if (e) e.textContent = t; };
  // 1.3.46: نفس القاعدة هنا — مفيش نص إنجليزي خام في أي رسالة.
  function errText(e) {
    if (!e) return 'سبب غير معروف.';
    if (typeof e === 'string') return /[\u0600-\u06FF]/.test(e) ? e : 'مشكلة غير متوقعة في اللوحة.';
    if (e.name === 'AbortError') return 'البرنامج ما ردّش في الوقت المحدد. جرّب تاني.';
    const m = String(e.message || '');
    if (/Failed to fetch|NetworkError|Load failed|fetch|JSON|Unexpected token|SyntaxError/i.test(m)) {
      return 'البرنامج نفسه مش شغال دلوقتي، فاللوحة مش قادرة تكلّمه. شغّل LaptopToolbox.exe من أيقونته، واللوحة دي هتوصل تاني لوحدها أول ما يرجع.';
    }
    if (/[\u0600-\u06FF]/.test(m)) return m;
    return 'مشكلة غير متوقعة في اللوحة. جرّب تحديث الصفحة، ولو اتكررت ابعت السجل من تبويب السجل.';
  }

  // ---------- شريط الأخطاء: أي مشكلة تبان بالنص الحقيقي على الشاشة ----------
  function banner(msg) {
    const b = q('#errbar');
    setT('#errtext', String(msg || 'مشكلة غير معروفة'));
    if (b) b.hidden = false;
  }
  const bc = q('#errclose');
  if (bc) bc.addEventListener('click', () => { const b = q('#errbar'); if (b) b.hidden = true; });
  window.addEventListener('error', (e) => banner('خطأ في الصفحة: ' + errText(e)));
  // 1.3.46: كل رفض غير متوقع بيعدي على نفس المحوّل، فمفيش نص إنجليزي خام.
  window.addEventListener('unhandledrejection', (e) => {
    banner('خطأ غير متوقع: ' + errText(e.reason));
  });

  async function api(url, body) {
    let r;
    try {
      r = await fetch(url, { method: body === undefined ? 'GET' : 'POST', body: body === undefined ? null : JSON.stringify(body) });
    } catch (e) {
      throw new Error('البرنامج نفسه مش شغال دلوقتي، فاللوحة مش قادرة تكلّمه. شغّل LaptopToolbox.exe من أيقونته، واللوحة دي هتوصل تاني لوحدها أول ما يرجع.');
    }
    const txt = await r.text();
    if (!r.ok) throw new Error('البرنامج رفض الطلب (' + r.status + ') من ' + url + '. جرّب تاني، ولو اتكرر ابعت السجل من تبويب السجل.');
    try { return JSON.parse(txt); } catch (e) { throw new Error('رد غير مفهوم من ' + url + '. جرّب تحديث الصفحة، ولو اتكرر ابعت السجل من تبويب السجل.'); }
  }
  const mb = (b) => (b / 1048576).toFixed(1) + ' ميجابايت';
  const gbT = (b) => (b / 1073741824).toFixed(1) + ' جيجابايت';

  // ---------- تبويب تسطيب ويندوز ----------
  function drawCheck(r) {
    const box = q('#instbox');
    if (!box) return;
    box.textContent = '';
    if (!r.ok) {
      box.appendChild(mk('div', 'bad', 'لم يكتمل الفحص: ' + (r.err || 'سبب غير معروف')));
      banner('فحص تثبيت ويندوز: ' + (r.err || 'سبب غير معروف'));
    }
    const d = r.data;
    if (d) {
      const L = [];
      L.push('النظام: ' + (d.Caption || '؟') + ' · بناء ' + (d.Build || '؟') + ' · ' + (d.Arch || '؟'));
      L.push('المعالج: ' + (d.Cpu || '؟') + (d.CpuCores ? ' (' + d.CpuCores + ' نواة)' : ''));
      L.push('الذاكرة: ' + (d.RAM ? gbT(d.RAM) : '؟'));
      L.push('المساحة الفارغة على C: ' + (d.Free ? gbT(d.Free) : '؟') + ' من ' + (d.Total ? gbT(d.Total) : '؟'));
      L.push('نظام الإقلاع: ' + (d.Firmware || 'غير معروف'));
      L.push('Secure Boot: ' + (d.SecureBoot === 1 ? 'مفعّل' : d.SecureBoot === 0 ? 'مغلق' : 'غير معروف'));
      L.push('TPM: ' + (d.Tpm ? d.Tpm : 'غير مقروء'));
      const usb = Array.isArray(d.Usb) ? d.Usb : [];
      L.push('فلاشات USB: ' + (usb.length ? usb.map((u) => (u.Model || 'فلاشة') + (u.Size ? ' (' + gbT(u.Size) + ')' : '')).join('، ') : 'لا توجد فلاشة موصولة'));
      const errs = Array.isArray(d._errs) ? d._errs : [];
      if (errs.length) {
        L.push('');
        L.push('أجزاء من الفحص لم تُرجع نتيجة (النتيجة ناقصة، وليست «سليمة»):');
        errs.forEach((e) => L.push('• ' + e));
      }
      box.textContent = L.join('\n');
    }
    const st = q('#inststeps');
    if (st) st.textContent = (r.steps || []).join('\n');
    drawIso(r.iso, r.downloads);
  }

  function drawIso(iso, dir) {
    const box = q('#isobox');
    if (!box) return;
    box.textContent = '';
    if (!iso || !iso.length) {
      box.appendChild(mk('div', '', 'لا يوجد ملف ISO في ' + (dir || 'مجلد التنزيلات') + '.'));
      return;
    }
    iso.forEach((f) => {
      const d = mk('div', 'it mid');
      d.appendChild(mk('b', '', f.name));
      d.appendChild(mk('p', '', gbT(f.bytes) + ' · ' + f.at));
      d.appendChild(mk('p', '', f.path));
      box.appendChild(d);
    });
  }

  // تقرير التوافق وترشيح النسخة: خمس سطور بس، والناقص بيتقال صريح.
  function drawAdvice(a) {
    const box = q('#advicebox');
    if (!box) return;
    box.textContent = '';
    const wrap = mk('div', '');
    (a.lines || []).forEach((t) => wrap.appendChild(mk('p', '', t)));
    if ((a.notices || []).length) {
      const n = mk('div', '');
      n.appendChild(mk('p', '', 'ملاحظات:'));
      a.notices.forEach((t) => n.appendChild(mk('p', '', '— ' + t)));
      wrap.appendChild(n);
    }
    box.appendChild(wrap);
  }
  const ba = q('#badvice');
  if (ba) ba.addEventListener('click', async () => {
    setT('#advicebox', 'بيقرا الجهاز و Release Health…');
    try { drawAdvice(await api('/api/install/advice', {})); }
    catch (e) { setT('#advicebox', errText(e)); banner(errText(e)); }
  });

  const bi = q('#binst');
  if (bi) bi.addEventListener('click', async () => {
    setT('#instbox', 'جارٍ فحص الجهاز… (تعمل الأجزاء بالتوازي، وقد تصل إلى دقيقتين إن كان الجهاز بطيئًا)');
    try { drawCheck(await api('/api/install/check', {})); } catch (e) { setT('#instbox', errText(e)); banner(errText(e)); }
  });
  const bs = q('#binststeps');
  if (bs) bs.addEventListener('click', () => { location.href = '/install-steps.txt'; });

  let poll = null;
  function drawDl(s) {
    const box = q('#dlbox');
    if (!box) return;
    if (s.err) { box.textContent = 'التنزيل فشل: ' + s.err; banner('تنزيل أداة مايكروسوفت: ' + s.err); return; }
    if (s.done) {
      box.textContent = 'تم التنزيل: ' + s.path + '\nالحجم: ' + mb(s.got) +
        (s.sig ? '\nالتوقيع الرقمي: ' + s.sig + (s.signer ? ' — ' + s.signer : '') : '') +
        '\nيمكنك تشغيلها من مجلد التنزيلات.';
      return;
    }
    if (s.active) {
      const pct = s.total > 0 ? Math.floor((s.got / s.total) * 100) : 0;
      box.textContent = 'جارٍ التنزيل… ' + mb(s.got) + (s.total > 0 ? ' من ' + mb(s.total) + ' (' + pct + '%)' : '');
      return;
    }
    box.textContent = 'لا يوجد تنزيل جارٍ.';
  }
  async function startDl(ver) {
    try {
      const r = await api('/api/install/tool', { Ver: ver });
      if (!r.ok) { banner(r.reason || 'لم يبدأ التنزيل'); return; }
      if (poll) clearInterval(poll);
      poll = setInterval(async () => {
        try {
          const s = await api('/api/install/toolstatus');
          drawDl(s);
          if (!s.active) { clearInterval(poll); poll = null; if (s.done) { const rr = await api('/api/install/iso'); drawIso(rr.iso, rr.downloads); } }
        } catch (e) { clearInterval(poll); poll = null; banner(errText(e)); }
      }, 800);
    } catch (e) { banner(errText(e)); }
  }
  const d11 = q('#bdl11'), d10 = q('#bdl10');
  if (d11) d11.addEventListener('click', () => startDl('11'));
  if (d10) d10.addEventListener('click', () => startDl('10'));
  const bp = q('#bpage');
  if (bp) bp.addEventListener('click', async () => {
    try { const r = await api('/api/install/openpage?ver=10', {}); setT('#dlbox', 'فُتحت صفحة مايكروسوفت الرسمية: ' + r.url); }
    catch (e) { banner(errText(e)); }
  });

  // ---------- تبويب التحكم من الموبايل ----------
  let rtimer = null;
  let remoteUrl = '';
  function copyText(t, okMsg) {
    if (!t) { banner('لا يوجد ما يُنسخ الآن، فعّل التحكم أولًا'); return; }
    if (navigator.clipboard) navigator.clipboard.writeText(t).then(() => banner(okMsg)).catch(() => banner('انسخ يدويًا: ' + t));
    else banner(t);
  }
  function el(tag, cls, txt) {
    const d = document.createElement(tag);
    if (cls) d.className = cls;
    if (txt !== undefined && txt !== null) d.textContent = String(txt);
    return d;
  }
  /* كل اسم جهاز جاي من Tailscale، فبيتحط كنص بس — مش HTML */
  function devRow(d, mode) {
    const row = el('div', 'dev ' + (d.online ? 'on' : 'off'));
    const m = el('div', 'm');
    m.appendChild(el('b', null, d.name || 'جهاز بدون اسم'));
    const meta = [d.os, d.online ? 'متصل الآن' : ('آخر ظهور ' + (d.seen || '—'))];
    if (!d.mine) meta.push('حساب Tailscale آخر');
    m.appendChild(el('span', null, meta.join(' · ')));
    row.appendChild(m);
    const b = el('div', 'b');
    b.appendChild(el('span', 'tag ' + (d.approved ? 'ok' : 'no'), d.approved ? 'معتمد' : 'غير معتمد'));
    if (d.mine && !d.approved) {
      const ok = el('button', 'btn sm', 'اعتمد');
      ok.addEventListener('click', () => approveDev(d.stable));
      b.appendChild(ok);
    }
    if (d.approved) {
      const fg = el('button', 'btn ghost sm', 'انسى');
      fg.addEventListener('click', () => forgetDev(d.stable, false));
      b.appendChild(fg);
    }
    row.appendChild(b);
    return row;
  }
  function drawDevices(s) {
    const box = q('#devbox');
    if (!box) return;
    box.hidden = s.mode !== 'tailnet';
    const list = q('#devlist');
    if (list) {
      list.textContent = '';
      const devs = (s.ts && s.ts.devices) || [];
      if (!devs.length) list.appendChild(el('div', 'note', 'لا تظهر أجهزة أخرى على الشبكة. سجّل الدخول إلى Tailscale على الهاتف بالحساب نفسه.'));
      devs.forEach((d) => list.appendChild(devRow(d, s.mode)));
    }
    const pw = q('#pendwrap');
    if (pw) {
      const p = (s.ts && s.ts.pending) || [];
      pw.textContent = '';
      if (p.length) {
        pw.hidden = false;
        pw.className = 'note warn';
        pw.appendChild(el('b', null, 'طلب دخول بانتظار موافقتك:'));
        p.forEach((x) => pw.appendChild(el('div', null, (x.name || 'جهاز') + ' · ' + x.os + ' · ' + x.at)));
        pw.appendChild(el('div', null, 'إن كان هذا جهازك فاضغط «اعتمد» بجانبه في القائمة أدناه. ولا اعتماد تلقائي.'));
      } else {
        pw.hidden = true;
      }
    }
    const aw = q('#alertwrap');
    if (aw) {
      const a = (s.ts && s.ts.alerts) || [];
      aw.textContent = '';
      if (a.length) {
        aw.hidden = false;
        aw.className = 'note bad';
        aw.appendChild(el('b', null, 'محاولات رُفضت:'));
        a.slice(-5).forEach((x) => {
          const why = x.code === 'other-account' ? 'على حساب Tailscale آخر'
            : x.code === 'not-on-tailnet' ? 'غير متصل بالشبكة'
              : x.code === 'not-approved' ? 'غير معتمد'
                : 'مرفوض';
          aw.appendChild(el('div', null, (x.name || 'جهاز') + ' · ' + x.os + ' · ' + why + ' · ' + x.at));
        });
      } else {
        aw.hidden = true;
      }
    }
  }
  function drawRemote(s) {
    const box = q('#rstatus');
    if (!box) return;
    const ext = s.mode === 'tailnet';
    if (!s.enabled) {
      box.textContent = ext
        ? 'التحكم من الخارج مغلق. ولا يمكن لأحد الاتصال بالحاسوب من أي مكان الآن.'
        : 'التحكم مغلق. ولا يمكن لأحد الاتصال بالحاسوب الآن.';
    } else if (s.active) {
      box.textContent = 'جلسة مفتوحة' + (s.devname ? ' من ' + s.devname : (s.client ? ' من ' + s.client : '')) + ' · باقي ' + Math.ceil((s.left || 0) / 60) + ' دقيقة · ' + (s.inputs || 0) + ' أمر';
    } else {
      box.textContent = 'التحكم مفعّل وبانتظار. الكود: ' + (s.used ? '(مستخدم، يتغير بعد الإغلاق)' : (s.code || '…'));
    }
    const idleBox = q('#ridle');
    if (idleBox && s.idleexit) {
      idleBox.textContent = s.idleexit.line || '';
    }
    const ka = q('#rkeepalive');
    if (ka && typeof s.keepalive === 'boolean') ka.checked = s.keepalive;
    const info = q('#rinfo');
    if (info) {
      if (s.enabled && s.port) {
        const where = ext ? 'من أي مكان (على شبكة Tailscale)' : 'على شبكة الواي فاي نفسها';
        info.textContent = 'افتح على الهاتف ' + where + ': ' + (s.url || '') +
          '\nالمدة: ' + s.minutes + ' دقيقة لكل جلسة. ويتغير الكود بعد كل جلسة.' +
          (ext ? '\nيلزم أن يكون الجهاز معتمدًا من القائمة أدناه.' : '\nإن لم يستطع الهاتف فتح الصفحة: فوافق على رسالة الـFirewall للشبكات الخاصة (Private).');
      } else {
        info.textContent = ext
          ? 'التحكم من الخارج مغلق الآن. وفور ضغط «فعّل التحكم» سيظهر عنوان Tailscale والمنفذ هنا.'
          : 'المنفذ على الشبكة مغلق الآن. وفور ضغط «فعّل التحكم» سيظهر العنوان والمنفذ هنا، وحينها سيطلب ويندوز إذن الـFirewall (وافق على الشبكات الخاصة فقط).';
      }
    }
    const wy = q('#rwhy');
    if (wy) {
      if (s.why) { wy.textContent = 'لماذا؟ ' + s.why; wy.hidden = false; } else { wy.hidden = true; wy.textContent = ''; }
    }
    const rb = q('#rmode-lan'), re2 = q('#rmode-tailnet');
    if (rb && document.activeElement !== rb) rb.checked = !ext;
    if (re2 && document.activeElement !== re2) re2.checked = ext;
    const tsb = q('#tsbox');
    if (tsb) {
      const t = s.ts || {};
      tsb.hidden = false;
      if (!t.bin) tsb.textContent = 'Tailscale غير مثبتة على الحاسوب. والوضع المحلي يعمل عاديًا. وللتحكم من الخارج: حمّل Tailscale من tailscale.com وسجّل الدخول.';
      else if (t.state === 'ready') tsb.textContent = 'Tailscale: متصل · عنوان الحاسوب ' + (t.selfip || '') + ' · الجهاز: ' + (t.selfname || '—');
      else tsb.textContent = 'Tailscale: ' + (t.why || 'غير جاهزة') ;
    }
    const tw = q('#tswarn');
    if (tw) {
      const w = (s.ts && s.ts.warn) || [];
      tw.textContent = '';
      if (w.length) { tw.hidden = false; tw.className = 'note warn'; w.forEach((x) => tw.appendChild(el('div', null, '⚠ ' + x))); }
      else tw.hidden = true;
    }
    drawDevices(s);
    const cf = q('#rcert');
    if (cf) cf.textContent = s.certfp || '—';
    const sf = q('#rshort');
    if (sf) sf.textContent = s.shortfp || '----';
    const qr = q('#rqr');
    if (qr) {
      if (s.enabled && s.port) { qr.hidden = false; const u = '/api/r/qr?v=' + s.port; if (qr.getAttribute('src') !== u) qr.setAttribute('src', u); }
      else { qr.hidden = true; qr.removeAttribute('src'); }
    }
    const kp = q('#rkeep');
    if (kp && document.activeElement !== kp) kp.checked = !!s.keepscrn;
    sessionActive = !!(s.enabled && s.active);
    const b = q('#renable');
    if (b) b.textContent = s.enabled ? 'أغلق التحكم (إلغاء التفعيل)' : 'فعّل التحكم';
    remoteUrl = (s.enabled && s.port) ? (s.url || '') : '';
  }
  async function approveDev(stable) {
    try {
      const r = await api('/api/r/approve', { Stable: stable });
      if (r.ok === false) { banner(r.reason || 'لم أستطع اعتماد الجهاز'); if (r.state) drawRemote(r.state); return; }
      banner('اعتُمد الجهاز. وسيستطيع الهاتف الدخول بالكود.');
      drawRemote(r.state);
    } catch (e) { banner(errText(e)); }
  }
  async function forgetDev(stable, all) {
    try {
      const r = await api('/api/r/forget', { Stable: stable, All: !!all });
      banner(all ? 'نُسيَت كل الأجهزة. يلزم الاعتماد من جديد.' : 'نُسيَ الجهاز ومُنع من الدخول.');
      drawRemote(r.state);
    } catch (e) { banner(errText(e)); }
  }
  ['rmode-lan', 'rmode-tailnet'].forEach((id) => {
    const r = q('#' + id);
    if (r) r.addEventListener('change', async () => {
      try {
        const mode = id === 'rmode-tailnet' ? 'tailnet' : 'lan';
        const st = await api('/api/r/mode', { Mode: mode });
        drawRemote(st);
        banner(mode === 'tailnet' ? 'الوضع الخارجي متاح الآن، اضغط «فعّل التحكم» حين تكون جاهزًا.' : 'عُدنا إلى الوضع المحلي.');
      } catch (e) { banner(errText(e)); }
    });
  });
  const rfa = q('#rforgetall');
  if (rfa) rfa.addEventListener('click', () => {
    // 1.4.20: مفيش دايالوج. أول دوسة تحذير على الزرار نفسه، وتاني دوسة تنفّذ.
    if (rfa.dataset.armed !== '1') {
      rfa.dataset.armed = '1';
      rfa.textContent = 'متأكد؟ دوس تاني — كل الأجهزة هتحتاج اقتران جديد';
      banner('هتفقد اعتماد كل الأجهزة المعتمدة. دوس تاني على نفس الزرار في ١٥ ثانية.');
      setTimeout(() => {
        if (rfa.dataset.armed === '1') {
          delete rfa.dataset.armed;
          rfa.textContent = 'انسَ كل الأجهزة (إعادة اقتران)';
        }
      }, 15000);
      return;
    }
    delete rfa.dataset.armed;
    rfa.textContent = 'انسَ كل الأجهزة (إعادة اقتران)';
    forgetDev('', true);
  });
  const rka = null; // 1.4.56: مفيش مفتاح خروج تلقائي — البرنامج مبيقفلش نفسه.
  if (rka) rka.addEventListener('change', async () => {
    try {
      const st = await api('/api/r/keepalive', { on: !!rka.checked });
      drawRemote(st);
      banner('البرنامج بيفضل شغال لحد ما تقفله إنت.');
    } catch (e) { banner(errText(e)); }
  });
  async function pullRemote() {
    try { drawRemote(await api('/api/r/state')); } catch (e) { /* البرنامج قافل */ }
  }
  const ro = q('#reopen');
  if (ro) ro.addEventListener('click', async () => {
    try { await api('/api/reopen', {}); banner('فُتحت اللوحة في نافذة جديدة.'); } catch (e) { banner(errText(e)); }
  });
  const re = q('#renable');
  if (re) re.addEventListener('click', async () => {
    try {
      const cur = await api('/api/r/state');
      const r = await api('/api/r/enable', { On: !cur.enabled });
      if (r.ok === false) { banner(r.reason || 'لم أستطع تفعيل التحكم'); if (r.state) drawRemote(r.state); return; }
      drawRemote(r.state);
    } catch (e) { banner(errText(e)); }
  });
  const rl = q('#rlock');
  if (rl) rl.addEventListener('click', async () => {
    try { drawRemote(await api('/api/r/lock', {})); } catch (e) { banner(errText(e)); }
  });
  const rc = q('#rcopy');
  if (rc) rc.addEventListener('click', () => copyText(remoteUrl, 'نُسخ العنوان'));
  const rcc = q('#rcopycode');
  if (rcc) rcc.addEventListener('click', async () => {
    try { const s = await api('/api/r/state'); copyText(s.code, 'نُسخ الكود'); } catch (e) { banner(errText(e)); }
  });
  const rk = q('#rkeep');
  if (rk) rk.addEventListener('change', async () => {
    try { drawRemote(await api('/api/r/keepscreen', { On: rk.checked })); } catch (e) { banner(errText(e)); }
  });
  rtimer = setInterval(pullRemote, 3000);

  // ---------- التقرير التلقائي (1.3.7) ----------
  // السيرفر مش بيرجّع موضوع ولا مفاتيح: الكود بس، ومرة واحدة قبل ما يتنسخ.
  let arOn = true, arCode = '', tgOn = false;
  async function arLoad() {
    try {
      const r = await api('/api/autoreport');
      arOn = !!r.enabled;
      const b = q('#baron');
      if (b) b.textContent = arOn ? 'إيقاف التقرير التلقائي' : 'أوافق وأشغّل التقرير التلقائي';
      const cons = q('#arconsent');
      if (cons) cons.hidden = arOn;
      const st = q('#arstate');
      if (st) {
        let line = r.broken
          ? 'ملف إعدادات التقرير تالف، فالتقرير مقفول. شغّله من جديد من هنا.'
          : (arOn ? 'التقرير شغال' : 'التقرير متوقف، ومفيش أي إرسال');
        if (!r.broken && arOn) line += ' · الموعد الجاي: ' + (r.nextAt || '—');
        if (r.at) line += ' · آخر إرسال: ' + r.at;
        if (r.serial) line += ' · رقم التقرير: ' + r.serial;
        st.textContent = line;
      }
      const cd = q('#arcode'), cb = q('#arcopy');
      if (cd && cb) {
        if (r.code) {
          arCode = r.code;
          cd.hidden = false;
          cb.hidden = false;
          cd.textContent = 'كود الاقتران: ' + r.code + ' — انسخه وابعته لأنيس مرة واحدة، وبعده يقدر يقرا التقارير. وبعد النسخ مش هيظهر تاني؛ ولو ضاع، اضغط «إعادة اقتران».';
        } else {
          cd.hidden = true;
          cb.hidden = true;
          arCode = '';
        }
      }
      const pre = q('#artext');
      if (pre && r.preview) { pre.hidden = false; pre.textContent = r.preview; }
      // تليجرام: الحالة بس. مفيش توكن بيرجع من السيرفر، فالحقل بيفضل فاضي.
      tgOn = !!r.tgOn;
      const tgs = q('#tgstate');
      if (tgs) {
        let l;
        if (!r.tgReady) {
          l = 'تليجرام: محتاج توكن بوت ومعرّف محادثة' + (r.tgWhy ? ' — ' + r.tgWhy : '');
        } else if (r.tgOn) {
          l = 'تليجرام: شغال · معرّف المحادثة ' + (r.tgChat || '—') + ' · التوكن محفوظ مشفّر';
        } else {
          l = 'تليجرام: مقفول · معرّف المحادثة ' + (r.tgChat || '—') + ' · التوكن محفوظ مشفّر';
        }
        if (r.lastChannel) l += ' · آخر تقرير: ' + (r.lastChannel === 'telegram' ? 'تليجرام' : 'ntfy');
        tgs.textContent = l;
      }
      const tgc = q('#tgchat');
      if (tgc && document.activeElement !== tgc) tgc.value = r.tgChat || '';
      const tgb = q('#tgon');
      if (tgb) tgb.textContent = tgOn ? 'إيقاف تليجرام' : 'تشغيل تليجرام';
    } catch (e) { /* اللوحة هتقول لو فيه مشكلة */ }
  }
  const baron = q('#baron');
  if (baron) baron.addEventListener('click', async () => {
    try { await api('/api/autoreport', { Enabled: !arOn }); await arLoad(); } catch (e) { banner(errText(e)); }
  });
  const arcopy = q('#arcopy');
  if (arcopy) arcopy.addEventListener('click', async () => {
    if (!arCode) return;
    copyText(arCode, 'نُسخ كود الاقتران');
    try { await api('/api/autoreport', { CodeShown: true }); await arLoad(); } catch (e) { banner(errText(e)); }
  });
// 1.4.20: تأكيد بدون أي دايالوج — دوسة تانية على نفس الزرار في 15 ثانية.
function twice(el, question) {
  if (el.dataset.armed === '1') {
    delete el.dataset.armed;
    el.textContent = el.dataset.label || el.textContent;
    return true;
  }
  el.dataset.label = el.textContent;
  el.dataset.armed = '1';
  el.textContent = 'متأكد؟ دوس تاني';
  banner(question + ' — دوس تاني على نفس الزرار في ١٥ ثانية.');
  setTimeout(() => {
    if (el.dataset.armed === '1') {
      delete el.dataset.armed;
      el.textContent = el.dataset.label || el.textContent;
    }
  }, 15000);
  return false;
}

  // ---------- 1.4.43: خروج كامل ----------
  const bquit = q('#bquit'), quitbox = q('#quitbox');
  if (bquit) bquit.addEventListener('click', async () => {
    if (!twice(bquit, 'البرنامج هيتقفل بالكامل — القناة واللوحة وأي نسخة في الخلفية.')) return;
    try {
      await api('/api/quit', {});
      if (quitbox) quitbox.textContent = 'البرنامج بيتقفل… تقدر تقفل الصفحة دي.';
    } catch (e) {
      if (quitbox) quitbox.textContent = errText(e) + ' — أو اقفله من التاسك مانجر: taskkill /F /IM LaptopToolbox.exe';
    }
  });

  // ---------- 1.4.41: نقطة استعادة وتشخيص رفض التحديث ----------
  const brp = q('#brp'), bwud = q('#bwud'), rpbox = q('#rpbox'), wudtext = q('#wudtext');
  async function rpLoad() {
    try {
      const r = await api('/api/restore');
      if (rpbox) rpbox.textContent = r.line || '';
      return r;
    } catch (e) { if (rpbox) rpbox.textContent = errText(e); return null; }
  }
  if (brp) brp.addEventListener('click', async () => {
    if (!twice(brp, 'هنعمل نقطة استعادة نظام قبل أي تغيير. العملية مابتغيّرش أي إعداد، بس ممكن تاخد دقيقة.')) return;
    try {
      const r = await api('/api/restore', {});
      if (rpbox) rpbox.textContent = r.started ? 'نقطة الاستعادة بتتعمل…' : (r.why || '');
      // بنسأل لحد ما تخلص — مفيش وعود، الحالة من البرنامج نفسه.
      for (let i = 0; i < 90; i++) {
        await new Promise((ok) => setTimeout(ok, 2000));
        const st = await rpLoad();
        if (!st || !st.running) break;
      }
      const fin = await rpLoad();
      if (fin && fin.phase === 'done') banner('نقطة الاستعادة اتعملت: ' + fin.name);
      else if (fin && fin.phase === 'failed') banner('نقطة الاستعادة فشلت: ' + (fin.why || ''));
    } catch (e) { banner(errText(e)); }
  });
  if (bwud) bwud.addEventListener('click', async () => {
    if (wudtext) { wudtext.hidden = false; wudtext.textContent = 'بيقرا…'; }
    try {
      const r = await api('/api/wudiag');
      if (wudtext) wudtext.textContent = r.text || r.why || '';
    } catch (e) { if (wudtext) wudtext.textContent = errText(e); }
  });
  if (rpbox) rpLoad();

  // ---------- 1.4.72: تحذير الـSSU وزرار «افتح Windows Update» ----------
  // بيظهر بس لو GET /api/ssu قال إن الجهاز محتاج تحديث — مش دايم.
  const ssuwarn = q('#ssuwarn'), ssurow = q('#ssurow'), bwuset = q('#bwuset');
  async function ssuLoad() {
    if (!ssuwarn || !ssurow) return;
    try {
      const r = await api('/api/ssu');
      const needs = !!(r && r.needsWindowsUpdate);
      ssuwarn.hidden = !needs;
      ssurow.hidden = !needs;
      if (needs) ssuwarn.textContent = r.why || 'جهازك محتاج تحديث Windows أول (SSU).';
      // 1.4.94: زرار الإصلاح مايظهرش إلا لو فيه فعل حقيقي.
      try {
        const pl = await api('/api/ssu/fix/plan');
        const can = !!(pl && pl.actionAvailable);
        if (bssufix) bssufix.hidden = !can;
      } catch (e) { if (bssufix) bssufix.hidden = true; }
    } catch (e) {
      ssuwarn.hidden = true;
      ssurow.hidden = true;
    }
  }
  window.ssuLoad = ssuLoad;
  // 1.4.92: زرار الإصلاح الذاتي. الضغطة نفسها هي الموافقة: البرنامج بعدها
  // ينزّل الـSSU الرسمي ويتحقق من توقيعه وبصمته ويثبّته ويعيد المحاولة.
  const bssufix = q('#bssufix'), ssufixout = q('#ssufixout');
  if (bssufix) bssufix.addEventListener('click', async () => {
    bssufix.disabled = true;
    if (ssufixout) ssufixout.textContent = 'جاري التنفيذ…';
    try {
      const r = await api('/api/ssu/fix?confirm=1', {});
      const txt = (r && r.text) || (r && r.why) || 'تمت المحاولة.';
      if (ssufixout) ssufixout.textContent = txt;
      banner(txt);
      if (r && r.ok) ssuLoad();
    } catch (e) {
      if (ssufixout) ssufixout.textContent = errText(e);
      banner(errText(e));
    } finally { bssufix.disabled = false; }
  });
  if (bwuset) bwuset.addEventListener('click', async () => {
    try {
      const r = await api('/api/windows/update-settings', {});
      if (r && r.ok === false) banner(r.why || 'مقدرتش أفتح Windows Update.');
    } catch (e) { banner(errText(e)); }
  });
  ssuLoad();
  // 1.4.93: كارت التحديث التجميعي — قراءة فقط، بلا أي تنزيل أو تثبيت.
  const lcucard = q('#lcucard'), blcucard = q('#blcucard');
  async function lcuCardLoad() {
    if (!lcucard) return;
    try {
      const r = await api('/api/lcu/card');
      const lines = (r && r.lines) || [];
      if (!lines.length) { lcucard.hidden = true; return; }
      lcucard.hidden = false;
      lcucard.textContent = '';
      // 1.4.94: الحكم أولًا بخط بارز، وبعده كل خطوة بلينك صفحتها الرسمية.
      const vd = document.createElement('div');
      vd.className = 'verdict';
      vd.style.fontWeight = '700';
      vd.textContent = (r && r.verdict) || lines[0] || '';
      lcucard.appendChild(vd);
      const steps = (r && r.steps) || [];
      steps.forEach((st) => {
        const d = document.createElement('div');
        const a = document.createElement('a');
        a.href = st.url; a.target = '_blank'; a.rel = 'noopener';
        a.textContent = 'KB' + st.kb;
        // 1.4.94: رقم الحزمة بيظهر مرة واحدة بس — كعنوان للينك في أول السطر.
        d.appendChild(a);
        d.appendChild(document.createTextNode(' — ' + st.title + ': ' + st.what));
        lcucard.appendChild(d);
      });
      lines.slice(steps.length ? 1 + steps.length : 1).forEach((t) => {
        const d = document.createElement('div');
        d.textContent = t;
        lcucard.appendChild(d);
      });
    } catch (e) { lcucard.hidden = true; }
  }
  if (blcucard) blcucard.addEventListener('click', lcuCardLoad);
  lcuCardLoad();
  // 1.4.73: الخطوة الجاية اللي البرنامج وصّى بيها — قرار بأرقام، مش تقدير.
  const nextbox = q('#nextstep');
  async function nextStepLoad() {
    if (!nextbox) return;
    try {
      const r = await api('/api/nextstep');
      if (r && r.title) {
        nextbox.hidden = false;
        nextbox.textContent = 'الخطوة الجاية: ' + r.title + ' — ' + (r.why || '');
      } else {
        nextbox.hidden = true;
      }
    } catch (e) { nextbox.hidden = true; }
  }
  window.nextStepLoad = nextStepLoad;
  nextStepLoad();

  // ---------- 1.4.74: تحديث ويندوز بالمسار الرسمي، بموافقة ----------
  const wubox = q('#wubox'), bwuread = q('#bwuread'), bwuinstall = q('#bwuinstall');
  async function wuLoad() {
    if (!wubox) return;
    wubox.textContent = 'بيقرا من ويندوز…';
    try {
      const r = await api('/api/windows-update/state');
      if (!r || r.measured === false) {
        wubox.textContent = 'ويندوز مارجّعش قراءة واضحة: ' + ((r && r.err) || 'سبب غير معروف');
        return;
      }
      const n = Number(r.pending || 0);
      wubox.textContent = n === 0
        ? 'مفيش تحديثات ناقصة ظاهرة. خدمة التحديث: ' + (r.service || '؟')
        : ('فيه ' + n + ' تحديث ناقص. أولها: ' + ((r.titles && r.titles[0]) || 'بدون عنوان'));
    } catch (e) { wubox.textContent = errText(e); }
  }
  if (bwuread) bwuread.addEventListener('click', wuLoad);
  if (bwuinstall) bwuinstall.addEventListener('click', async () => {
    // الترخيص (EULA) بيبان للمستخدم قبل الضغط، ومابيتقبلش من نفسه.
    let eula = 0;
    try { const st = await api('/api/windows-update/state'); eula = Number((st && st.eula) || 0); } catch (e) { eula = 0; }
    const msg = 'التثبيت ده بيغيّر ملفات النظام، وممكن يحتاج إعادة تشغيل.'
      + (eula > 0 ? (' وفيه ' + eula + ' تحديث محتاج موافقة ترخيص مايكروسوفت — الموافقة عليها جزء من التثبيت.') : '')
      + ' نكمل؟';
    if (!twice(bwuinstall, msg)) return;
    wubox.textContent = 'بيثبّت تحديثات ويندوز… ده ممكن ياخد وقت.';
    try {
      const url = '/api/windows-update/install?confirm=1' + (eula > 0 ? '&eula=1' : '');
      const r = await api(url, {});
      if (r && r.ok) wubox.textContent = 'تم: ' + (r.why || '');
      else if (r && r.partial) wubox.textContent = 'نجح جزئي: ' + (r.why || '');
      else if (r && Number(r.eulaNeeded || 0) > 0) {
        wubox.textContent = 'لسه محتاج موافقتك على ترخيص مايكروسوفت لـ' + Number(r.eulaNeeded)
          + ' تحديث. اضغط «ثبّت تحديثات ويندوز» تاني وأنا هعرضها عليك قبل التنفيذ.';
      } else wubox.textContent = 'ما تمّش: ' + ((r && r.why) || 'سبب غير معروف');
    } catch (e) { wubox.textContent = errText(e); }
  });

  // ---------- 1.4.76: خطة التفضية — كل بند مقاس، والتنفيذ بضغطة ----------
  const bplan = q('#bplan'), planlist = q('#planlist'), planverdict = q('#planverdict');
  async function planLoad() {
    if (!planlist) return;
    planlist.textContent = 'بيقرا ويقيس البنود… ده ممكن ياخد دقيقة.';
    try {
      const p = await api('/api/space/plan');
      if (planverdict) {
        planverdict.hidden = false;
        planverdict.textContent = p.verdict || 'مفيش حكم.';
      }
      planlist.innerHTML = '';
      (p.items || []).forEach((it) => {
        const row = document.createElement('div');
        row.className = 'row';
        const size = it.measured
          ? gbT(it.bytes) + (it.partial ? ' (على الأقل)' : '')
          : 'مش مقاس' + (it.why ? ' — ' + it.why : '');
        const after = it.afterMeasured ? ' · الفاضي بعده: ' + gbT(it.after) : '';
        const danger = it.reversible ? '' : ' · مفيش رجوع';
        row.textContent = it.name + ': ' + size + after + danger + ' ';
        if (it.kind === 'clean' && it.measured && it.bytes > 0) {
          const b = document.createElement('button');
          b.className = it.reversible ? 'btn ghost' : 'btn';
          b.textContent = 'نفّذ';
          b.addEventListener('click', async () => {
            const msg = it.reversible
              ? ('هيتفضّى: ' + it.name + ' (' + gbT(it.bytes) + '). نكمل؟')
              : ('هيتفضّى نهائيًا: ' + it.name + ' (' + gbT(it.bytes) + ') — مفيش رجوع بعد كده. نكمل؟');
            if (!twice(b, msg)) return;
            b.disabled = true;
            try {
              const r = await api('/api/clean/run', { ID: it.id, Confirmed: true });
              planlist.insertBefore(document.createTextNode((r && r.ok ? 'بدأ: ' : 'ما بدأش: ') + ((r && (r.why || r.reason)) || '') + ' '), row.nextSibling);
              setTimeout(planLoad, 4000);
            } catch (e) { b.disabled = false; planverdict.textContent = errText(e); }
          });
          row.appendChild(b);
        }
        planlist.appendChild(row);
      });
    } catch (e) { planlist.textContent = errText(e); }
  }
  if (bplan) bplan.addEventListener('click', planLoad);
  window.planLoad = planLoad;

  // ---------- 1.4.81: خطوات التفضية الكبيرة — كل خطوة بكارت موافقة ----------
  const breclaim = q('#breclaim'), reclaimlist = q('#reclaimlist');
  async function reclaimLoad() {
    if (!reclaimlist) return;
    reclaimlist.textContent = 'بيقرا وبيقيّس الخطوات…';
    try {
      const r = await api('/api/reclaim/list');
      reclaimlist.innerHTML = '';
      (r.items || []).forEach((it) => {
        const row = document.createElement('div');
        row.className = 'row';
        const size = it.done
          ? 'معمولة أصلًا — مفيش حاجة تتفضّى'
          : (it.measured ? gbT(it.bytes) : ('مش مقاس' + (it.measureWhy ? ' — ' + it.measureWhy : '')));
        row.textContent = it.name + ': ' + size + (it.needsReboot ? ' · بعد ريستارت' : '') + ' ';
        if (it.done) { reclaimlist.appendChild(row); return; }
        const b = document.createElement('button');
        b.className = 'btn';
        b.textContent = 'نفّذ';
        b.addEventListener('click', async () => {
          const msg = it.name + ' (' + size + '). ' + (it.warn || '') + ' نكمل؟';
          if (!twice(b, msg)) return;
          b.disabled = true;
          try {
            const res = await api('/api/reclaim/run', { ID: it.id, Confirmed: true });
            const line = document.createElement('div');
            line.className = 'note';
            line.textContent = res.ok
              ? ('تم: قبل ' + gbT(res.before) + ' · بعد ' + gbT(res.after) + (res.freedMeasured ? (' · اتفرّج ' + gbT(res.freed)) : '') + (res.needsReboot ? ' · محتاج ريستارت' : ''))
              : ('فشل: ' + (res.why || 'سبب غير معروف'));
            reclaimlist.insertBefore(line, row.nextSibling);
            setTimeout(reclaimLoad, 3000);
          } catch (e) { b.disabled = false; reclaimlist.textContent = errText(e); }
        });
        row.appendChild(b);
        reclaimlist.appendChild(row);
      });
    } catch (e) { reclaimlist.textContent = errText(e); }
  }
  if (breclaim) breclaim.addEventListener('click', reclaimLoad);

  const barrepair = q('#barrepair');
  if (barrepair) barrepair.addEventListener('click', async () => {
    if (!twice(barrepair, 'إعادة الاقتران بتولّد كود جديد وموضوع جديد، والكود القديم بيبقى لاغي.')) return;
    try { await api('/api/autoreport/repair', {}); await arLoad(); } catch (e) { banner(errText(e)); }
  });
  const barsend = q('#barsend');
  if (barsend) barsend.addEventListener('click', async () => {
    barsend.disabled = true;
    try {
      const r = await api('/api/autoreport/send', {});
      if (!r.ok) banner(r.why || 'لم يُرسل التقرير.');
      else setT('#arstate', 'اتبعت دلوقتي على ' + (r.ch === 'telegram' ? 'تليجرام' : 'ntfy'));
      await arLoad();
    } catch (e) { banner(errText(e)); }
    barsend.disabled = false;
  });
  const tgsave = q('#tgsave');
  if (tgsave) tgsave.addEventListener('click', async () => {
    const tokEl = q('#tgtoken'), chEl = q('#tgchat');
    const body = { Chat: chEl ? chEl.value.trim() : '' };
    if (tokEl && tokEl.value.trim()) body.Token = tokEl.value.trim();
    tgsave.disabled = true;
    try {
      await api('/api/autoreport/telegram', body);
      if (tokEl) tokEl.value = '';
      setT('#tgstate', 'اتحفظ. لو التوكن اتحفظ دلوقتي، مش هيظهر تاني. بيفحص التوكن…');
      // فحص التوكن من غير ما يبعت أي رسالة: يا يقول اسم البوت، يا يقول السبب.
      const chk = await api('/api/autoreport/telegram/check', {});
      if (chk.ok) setT('#tgstate', 'التوكن مظبوط ومتصل بالبوت @' + chk.bot + '. اتحفظ مشفّر ومش هيظهر تاني.');
      else setT('#tgstate', 'التوكن اتحفظ بس تليجرام رفضه: ' + (chk.why || 'سبب غير معروف'));
      await arLoad();
    } catch (e) { banner(errText(e)); }
    tgsave.disabled = false;
  });
  const tgon = q('#tgon');
  if (tgon) tgon.addEventListener('click', async () => {
    try { await api('/api/autoreport/telegram', { On: !tgOn }); await arLoad(); } catch (e) { banner(errText(e)); }
  });
  arLoad();

  // ---------- التشخيص ----------
  const bd = q('#bdiaglog');
  if (bd) bd.addEventListener('click', async () => {
    const box = q('#diagboxlog');
    try {
      const d = await api('/api/diag');
      if (box) {
        box.hidden = false;
        box.textContent = 'الإصدار: ' + d.version + '\nالنظام: ' + d.platform + '\nالمنفذ: ' + d.port + '\nعنوان الشبكة: ' + (d.lan || 'لا يوجد') +
          '\nمجلد البيانات: ' + d.dataDir + '\nالسجل: ' + d.log + '\nالتحكم مفعّل: ' + (d.remoteEnabled ? 'نعم' : 'لا') +
          '\nمجلد التنزيلات: ' + d.downloads + '\nمدة التشغيل: ' + d.uptimeSec + ' ثانية';
      }
    } catch (e) { banner(errText(e)); }
  });


  // تنبيه قبل قفل التاب لو فيه جلسة تحكم شغالة (البرنامج بيفضل شغال لحد ما الجلسة تخلص)
  let sessionActive = false;
  window.addEventListener('beforeunload', (e) => {
    if (!sessionActive) return;
    e.preventDefault();
    e.returnValue = 'هناك جلسة تحكم من الهاتف قائمة. وإن أغلقت التبويب فسيظل البرنامج يعمل دون نافذة حتى تنتهي الجلسة.';
    return e.returnValue;
  });

  // 1.4.9: الإغلاق الحقيقي. التاب لما يتقفل، البرنامج بيقفل معاه — مفيش بقاء
  // صامت في الخلفية. لو فيه فحص شغال، البرنامج بيكمّل الفحص وبعدها بيقفل،
  // والكارت بيقول ده في سطر واحد.
  const quitDone = '<div class="closedone">أُغلق. يمكنك إغلاق هذا التبويب.<br><br>' +
    '<span>إن أردت تشغيله مرة أخرى: افتح LaptopToolbox.exe من المجلد نفسه.</span></div>';
  async function doQuit() {
    try { await api('/api/quit', {}); } catch (e) { /* عادي: السيرفر بيقفل قبل الرد */ }
    document.body.innerHTML = quitDone;
  }
  function closeCard() {
    const ov = document.createElement('div');
    ov.className = 'closeov';
    const c = document.createElement('div');
    c.className = 'closecard';
    c.innerHTML = '<b>فيه فحص شغال</b>' +
      '<p>لو قفلت دلوقتي: أكمّله في الخلفية وأقفل لما يخلص، ولا أوقفه وأقفل حالًا؟</p>';
    const row = document.createElement('div');
    row.className = 'row closecardrow';
    const b1 = document.createElement('button');
    b1.className = 'btn';
    b1.textContent = 'أكمّله في الخلفية وأقفل';
    b1.addEventListener('click', async () => {
      try { await api('/api/bye', {}); } catch (e) {}
      document.body.innerHTML = '<div class="closedone">البرنامج شغال في الخلفية لحد ما الفحص يخلص، أو لحد ما تقفل قناة الأوامر لو كانت مفتوحة — وبعدها بيقفل لوحده.<br><br>' +
        '<span>تقفل التاب دلوقتي عادي.</span></div>';
    });
    const b2 = document.createElement('button');
    b2.className = 'btn ghost';
    b2.textContent = 'أوقفه وأقفل';
    b2.addEventListener('click', doQuit);
    row.appendChild(b1); row.appendChild(b2);
    c.appendChild(row);
    ov.appendChild(c);
    document.body.appendChild(ov);
  }
  window.__closeCard = closeCard; // للاختبار وللقطات بس
  const bq = q('#quitapp');
  if (bq) bq.addEventListener('click', async () => {
    let scan = false;
    try { const p = await api('/api/busy', {}); scan = !!(p && p.scan); } catch (e) {}
    if (scan) { closeCard(); return; }
    await doQuit();
  });
  // التاب لما يتقفل: نبضة وداع بسيطة، والبرنامج بيقفل بدل ما يفضل شغال في الخلفية.
  window.addEventListener('pagehide', () => {
    if (sessionActive) return;
    try { navigator.sendBeacon('/api/bye'); } catch (e) {}
  });

  // مسح السجل
  const bcl = q('#bclearlog');
  if (bcl) bcl.addEventListener('click', async () => {
    if (!twice(bcl, 'أمسح محتوى السجل؟ (الملف نفسه يبقى، لكنه يُفرَّغ)')) return;
    try { const r = await api('/api/log/clear', {}); banner('مُسح السجل (' + (r.files || 0) + ' ملف)'); const box = q('#diagboxlog'); if (box) box.hidden = true; }
    catch (e) { banner(errText(e)); }
  });

  // فتح تبويب مباشرة من العنوان (مفيد للتشخيص ولقطات الشاشة)
  function selectTab(id) {
    const b = document.querySelector('.tab[data-tab="' + id + '"]');
    if (b) b.click();
  }
  // 1.3.54: لو قايمة التابات أطول من المساحة، بنعلّمها عشان التلاشي السفلي
  // يقول للمستخدم إن فيه المزيد، بدل ما القايمة تبان خلصت.
  function navOverflowMark() {
    const nav = document.querySelector('.rail nav');
    if (!nav) return;
    // 1.3.55: بنقيس الاتجاهين. قبل كده كان بيقيس الطول بس، والتابات كانت
    // بتلفّ لعمود تاني على الجنب فما كانش فيه فايض رأسي أصلًا، فالعلامة
    // ما كانتش بتظهر والتاب كان مختفي من غير أثر.
    const tall = nav.scrollHeight - nav.clientHeight > 4;
    const wide = nav.scrollWidth - nav.clientWidth > 4;
    nav.classList.toggle('more', tall || wide);
  }
  navOverflowMark();
  window.addEventListener('resize', navOverflowMark);
  window.addEventListener('load', navOverflowMark);
  if (document.fonts && document.fonts.ready) document.fonts.ready.then(navOverflowMark).catch(() => {});
  if (window.ResizeObserver) {
    try { new ResizeObserver(navOverflowMark).observe(document.querySelector('.rail nav')); } catch (e) { /* مش مشكلة */ }
  }

  const hash = (location.hash || '').replace('#', '');
  if (hash) selectTab(hash);
  // أول ما تفتح تبويب التسطيب أو التحكم: نقرا الحالة
  document.querySelectorAll('.tab').forEach((b) => b.addEventListener('click', () => {
    if (b.dataset.tab === 'remote') pullRemote();
    if (b.dataset.tab === 'install') api('/api/install/iso').then((r) => drawIso(r.iso, r.downloads)).catch(() => {});
  }));

  // ---------- النسخة الاحتياطية قبل التسطيب (1.3.5) ----------
  let bkReady = false;
  const bkplanB = q('#bkplan'), bkrunB = q('#bkrun'), bkbox = q('#bkbox'), bktext = q('#bktext');
  // المكان اللي المستخدم اختاره: هو المصدر الوحيد لأي مكان نسخة.
  const bkdstI = q('#bkdst'), bkdstB = q('#bkdstsave'), bkdstS = q('#bkdststate');
  async function bkDstLoad() {
    try {
      const r = await api('/api/backup/dest');
      if (bkdstI && r.dst) bkdstI.value = r.dst;
      if (bkdstS) bkdstS.textContent = r.dst
        ? ('المكان المحفوظ: ' + r.dst + (r.why ? ' — ' + r.why : ''))
        : 'لسه مفيش مكان محفوظ. اكتب مكانًا واحفظه الأول.';
    } catch (e) { /* الشاشة تفضل زي ما هي */ }
  }
  if (bkdstB) bkdstB.addEventListener('click', async () => {
    const dst = ((bkdstI && bkdstI.value) || '').trim();
    try {
      const r = await api('/api/backup/dest', { dst });
      if (bkdstS) bkdstS.textContent = r.ok ? ('اتحفظ: ' + r.dst) : ('مرفوض: ' + (r.why || 'سبب غير معروف'));
      bkReady = false;
      if (bkrunB) bkrunB.disabled = true;
    } catch (e) {
      if (bkdstS) bkdstS.textContent = 'مش قادر أحفظ: ' + errText(e);
    }
  });
  bkDstLoad();
  async function bkPlan() {
    if (bkbox) bkbox.textContent = 'بيحسب الحجم والمساحة…';
    try {
      const r = await api('/api/backup/plan');
      bkReady = !!r.ok;
      if (bkrunB) bkrunB.disabled = !bkReady;
      if (!r.ok) { if (bkbox) bkbox.textContent = 'مش جاهز: ' + (r.blocked || 'سبب غير معروف'); return; }
      if (bkbox) bkbox.textContent = 'هيتنسخ ' + r.files + ' ملف (' + r.bytesText + ') من ' + (r.srcs || []).length +
        ' مجلد إلى ' + r.dst + ' · المطلوب ' + r.needText + ' · الفاضي ' + r.freeText + ' · ' + (r.why || '') +
        (r.warn ? (' ⚠ ' + r.warn) : '');
    } catch (e) {
      bkReady = false;
      if (bkrunB) bkrunB.disabled = true;
      if (bkbox) bkbox.textContent = 'مش قادر أحسب: ' + errText(e);
    }
  }
  if (bkplanB) bkplanB.addEventListener('click', bkPlan);
  if (bkrunB) bkrunB.addEventListener('click', async () => {
    bkrunB.disabled = true;
    if (bkbox) bkbox.textContent = 'بياخد نسخة ويتحقق منها… لو البيانات كبيرة ممكن ياخد دقايق. سيب البرنامج مفتوح.';
    try {
      const r = await api('/api/backup/run', {});
      const rep = r.report || {};
      if (bkbox) bkbox.textContent = r.ok
        ? 'تمت النسخة وتحققت: ' + rep.files + ' ملف، ' + mb(rep.bytes) + '، في ' + rep.dstDir
        : 'النسخة ما عدّتش: ' + (rep.reason || r.why || 'سبب غير معروف');
      if (bktext) { bktext.hidden = false; bktext.textContent = JSON.stringify(rep, null, 2); }
    } catch (e) {
      if (bkbox) bkbox.textContent = 'فشل: ' + errText(e);
    }
    bkrunB.disabled = !bkReady;
  });

})();
