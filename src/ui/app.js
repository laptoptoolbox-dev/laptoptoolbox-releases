'use strict';
const $ = (s) => document.querySelector(s);
const el = (t, c, x) => { const e = document.createElement(t); if (c) e.className = c; if (x != null) e.textContent = x; return e; };
// 1.3.46: مفيش نص إنجليزي خام في أي رسالة في اللوحة. أي خطأ بيتحوّل لعربي مفهوم،
// وأي رسالة إنجليزية (من المتصفح أو من الشبكة) بتتبدّل بسبب عربي + الخطوة اللي يعملها.
function errText(e) {
  if (!e) return 'سبب غير معروف.';
  if (typeof e === 'string') return /[\u0600-\u06FF]/.test(e) ? e : 'مشكلة غير متوقعة في اللوحة. جرّب تحديث الصفحة.';
  if (e.name === 'AbortError') return 'البرنامج ما ردّش في الوقت المحدد. جرّب تاني.';
  const m = String(e.message || '');
  if (/Failed to fetch|NetworkError|Load failed|fetch|JSON|Unexpected token|SyntaxError|is not a function|undefined is not/i.test(m)) {
    return 'البرنامج نفسه مش شغال دلوقتي، فاللوحة مش قادرة تكلّمه. شغّل LaptopToolbox.exe من أيقونته، واللوحة دي هتوصل تاني لوحدها أول ما يرجع.';
  }
  if (/[\u0600-\u06FF]/.test(m)) return m;
  return 'مشكلة غير متوقعة في اللوحة. جرّب تحديث الصفحة، ولو اتكررت ابعت السجل من تبويب السجل.';
}
let busy = false;
// 1.3.16: حالة الصلاحية الفعلية. نص «محتاج مدير» بيتبعها، مش نوع البند.
let ELEV = null;

// كارت التراجع: كل بند سرعة اتعمل بيظهر هنا بزرار يرجّعه لحالته القديمة.
async function loadUndo() {
  const box = $('#undobox');
  if (!box) return;
  try {
    const d = await fetch('/api/undo').then((r) => r.json());
    const items = d.items || [];
    box.textContent = '';
    if (!items.length) { box.textContent = 'مفيش تغييرات محتاجة تراجع.'; return; }
    items.forEach((it) => {
      const row = el('div', 'row');
      row.appendChild(el('span', '', it.text + ' (' + it.at + ')'));
      const b = el('button', 'btn sm', 'تراجع');
      b.addEventListener('click', async () => {
        if (!armedConfirm('undo:' + it.id, 'هيرجع: ' + it.text)) return;
        b.disabled = true;
        try {
          const r = await fetch('/api/undo/run', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ID: it.id, Confirmed: true }) }).then((x) => x.json());
          if (!r.ok) { box.appendChild(el('div', 'note', 'التراجع ماحصلش: ' + (r.why || 'دون سبب'))); b.disabled = false; return; }
          await loadUndo();
        } catch (e) { box.appendChild(el('div', 'note', 'التراجع ماحصلش: ' + errText(e))); b.disabled = false; }
      });
      row.appendChild(b);
      box.appendChild(row);
    });
  } catch (e) { box.textContent = 'مش قادر أقرأ قائمة التراجع: ' + errText(e) + ' — حدّث الصفحة وجرّب تاني.'; }
}
// 1.3.1: تقدّم ظاهر أثناء الفحص — اسم القياس اللي شغال دلوقتي
let scanPoll = null;
function startScanPoll() {
  const box = $('#summary');
  scanPoll = setInterval(async () => {
    try {
      const p = await fetch('/api/scan/progress').then((r) => r.json());
      const run = (p.running || []).join('، ');
      const secs = p.elapsed ? ' — ' + p.elapsed + ' ثانية' : '';
      box.textContent = 'جارٍ القياس الآن: ' + (run || 'جارٍ البدء…') + ' (' + (p.done || 0) + ' من ' + (p.total || 0) + ' اكتملوا' + secs + ')';
    } catch (e) {}
  }, 900);
}
function stopScanPoll() { if (scanPoll) { clearInterval(scanPoll); scanPoll = null; } }
// ===== تاب البداية (1.4.8): ثلاثة أرقام + زرار واحد =====
function mbOf(n) { return (n / (1024 * 1024)).toFixed(0); }
// 1.4.9: صيغة العدد بالعربي الصح — «8 ملاحظات» مش «8 ملاحظة»
function noteWord(n) { return n === 1 ? 'ملاحظة واحدة' : (n === 2 ? 'ملاحظتان' : (n + (n >= 3 && n <= 10 ? ' ملاحظات' : ' ملاحظة'))); }
function gbOf(n) { return (n / (1024 * 1024 * 1024)).toFixed(1); }
async function loadHomeFacts() {
  const ram = $('#hnram'), rams = $('#hnramsub'), dk = $('#hndisk'), dks = $('#hndisksub'), st = $('#hnstart'), sts = $('#hnstartsub');
  if (!ram) return;
  try {
    const f = await fetch('/api/facts').then((r) => r.json());
    if (typeof f.ram_total_bytes === 'number') {
      ram.textContent = gbOf(f.ram_total_bytes) + ' جيجا';
      rams.textContent = typeof f.ram_free_bytes === 'number' ? ('فاضي ' + gbOf(f.ram_free_bytes) + ' جيجا') : 'الفاضي مش مقروء';
    } else {
      ram.textContent = '—';
      rams.textContent = 'مش مقروء';
    }
    const disks = f.disks || [];
    const sys = disks.find((d) => d.drive && d.drive.toUpperCase() === 'C:') || disks[0];
    if (sys) {
      dk.textContent = sys.total_gb + ' جيجا';
      dks.textContent = sys.free_known ? ('فاضي ' + sys.free_gb + ' جيجا') : 'الفاضي مش مقروء';
    } else {
      dk.textContent = '—';
      dks.textContent = 'مش مقروء';
    }
    if (typeof f.startup_count === 'number') {
      const n = f.startup_count;
      st.textContent = n === 1 ? 'بند واحد' : (n === 2 ? 'بندان' : (n + (n >= 3 && n <= 10 ? ' بنود' : ' بند')));
      sts.textContent = typeof f.startup_on === 'number' ? ('منها ' + f.startup_on + ' شغال') : '';
    } else {
      st.textContent = '—';
      sts.textContent = 'مش مقروء';
    }
  } catch (e) {
    if (rams) rams.textContent = 'مش قادر أقرا';
    if (dks) dks.textContent = 'مش قادر أقرا';
    if (sts) sts.textContent = 'مش قادر أقرا';
  }
}
function homeResult(s, a) {
  const box = $('#homesum');
  if (!box) return;
  box.textContent = '';
  box.hidden = false;
  box.appendChild(el('b', '', 'خلص الفحص'));
  box.appendChild(el('p', '', s));
}
// ===== 1.4.12: الشاشة الأولى بقت محادثة =====
// الأرقام فوق، والبرنامج بيسأل «أقدر أعمل إيه؟»، والمستخدم بيختار أوبشن،
// والنتيجة وكارت القرار بيظهروا في نفس الشاشة — مفيش تنقّل تابات.
function chatBubble(text, who, kind) {
  const log = $('#chatlog');
  if (!log) return null;
  const b = el('div', 'bub ' + (who || 'bot') + (kind ? ' ' + kind : ''));
  const body = el('span', 'bubbody');
  String(text).split('\n').forEach((line, i) => {
    if (i) body.appendChild(document.createElement('br'));
    body.appendChild(document.createTextNode(line));
  });
  b.appendChild(body);
  const now = new Date();
  b.appendChild(el('span', 'bubtime', ('0' + now.getHours()).slice(-2) + ':' + ('0' + now.getMinutes()).slice(-2)));
  log.appendChild(b);
  log.scrollTop = log.scrollHeight;
  return b;
}
// «بيشتغل…» بنقاط متحركة — بتتقفل أول ما النتيجة توصل.
function chatTyping(text) {
  const b = chatBubble(text || 'بشتغل', 'bot', 'typing');
  if (!b) return { stop() {} };
  const dots = el('span', 'dots');
  b.appendChild(dots);
  return { stop() { if (b.parentNode) b.parentNode.removeChild(b); } };
}
// شريط تقدّم حقيقي: بيتحدّث من الجهاز، ومفيش رقم بيتكتب من عندنا.
function chatProgress(title) {
  const b = chatBubble(title, 'bot');
  if (!b) return { update() {}, done() {}, fail() {} };
  const body = b.querySelector('.bubbody');
  // <progress> بدل div بعرض inline: الصفحة فيها CSP بيمنع أي style مكتوب في الـHTML.
  const bar = el('progress', 'pbar');
  bar.setAttribute('max', '100');
  bar.setAttribute('value', '0');
  const line = el('div', 'pline', '…');
  b.appendChild(bar);
  b.appendChild(line);
  return {
    update(pct, sub) {
      const p = Math.max(0, Math.min(100, Number(pct) || 0));
      bar.setAttribute('value', String(p));
      line.textContent = sub || (p + '%');
      const log = $('#chatlog');
      if (log) log.scrollTop = log.scrollHeight;
    },
    done(t) { if (body) body.textContent = t; bar.hidden = true; line.textContent = ''; },
    fail(why) { if (body) body.textContent = 'فشل: ' + why; b.classList.add('err'); bar.hidden = true; line.textContent = ''; },
  };
}
function chatError(why) { return chatBubble('فشل: ' + (why || 'سبب غير معروف'), 'bot', 'err'); }
// 1.4.20: تأكيد بدون أي دايالوج متصفح. أول دوسة بتسأل في الشات،
// وتاني دوسة على نفس الزرار خلال 15 ثانية بتنفّذ.
const armedState = { key: '', until: 0 };
function armedConfirm(key, question) {
  const now = Date.now();
  if (armedState.key === key && now < armedState.until) {
    armedState.key = '';
    armedState.until = 0;
    return true;
  }
  armedState.key = key;
  armedState.until = now + 15000;
  chatBubble('متأكد؟ ' + question + ' — دوس تاني على نفس الزرار في 15 ثانية.', 'bot');
  return false;
}

// stripCardTitle: بيشيل العنوان من أول نص الكارت لو مكرر، وبيقصّ المسافات والفاصل.
function stripCardTitle(body, title) {
  let s = String(body || '');
  const t = String(title || '').trim();
  if (t && s.startsWith(t)) {
    s = s.slice(t.length).replace(/^[\s:،.,\-–—]+/, '');
  }
  return s;
}

function chatCard(title, text, actions) {
  const log = $('#chatlog');
  if (!log) return null;
  const c = el('div', 'bub bot decision');
  c.appendChild(el('b', '', title));
  if (text) c.appendChild(el('p', '', text));
  if (actions && actions.length) {
    const row = el('div', 'chatacts');
    actions.forEach((a) => {
      const btn = el('button', a.ghost ? 'btn ghost sm' : 'btn sm', a.label);
      btn.addEventListener('click', () => a.run());
      row.appendChild(btn);
    });
    c.appendChild(row);
  }
  log.appendChild(c);
  log.scrollTop = log.scrollHeight;
  return c;
}
async function chatAct(act, btn) {
  if (btn) btn.disabled = true;
  const fmt = (b) => (b >= 1024 * 1024 * 1024 ? (b / 1073741824).toFixed(2) + ' جيجا' : Math.round(b / 1048576) + ' ميجا');
  try {
    if (act === 'scan') {
      chatBubble('افحص الجهاز', 'me');
      const wait = chatTyping('بفحص الجهاز');
      await scan();
      wait.stop();
      chatBubble(lastScanText || 'الفحص خلص.', 'bot');
      return;
    }

    if (act === 'speed') {
      chatBubble('سرّع الجهاز', 'me');
      const r = await fetch('/api/speed/list').then((x) => x.json());
      if (!r || r.ok === false) { chatBubble(oneLine((r && r.why), 'مش قادر أقرا بنود بدء التشغيل'), 'bot'); return; }
      const rows = (r.items || []).filter((x) => x && x.name);
      if (!rows.length) { chatBubble('مفيش بنود بدء تشغيل أقدر أتحكم فيها بحسابك الحالي.', 'bot'); return; }
      const on = rows.filter((x) => x.state === 'on').length;
      const c = chatCard('بنود بدء التشغيل', rows.length + ' بند، منها ' + on + ' شغال. اختار اللي تحبه وهيتم فورًا من هنا.', rows.slice(0, 6).map((x) => ({
        label: (x.state === 'on' ? 'أوقف: ' : 'شغّل: ') + x.name,
        ghost: x.state === 'on',
        run: async () => {
          const mode = x.state === 'on' ? 'off' : 'on';
          const res = await post('/api/speed/apply', { Name: x.name, Mode: mode, Confirmed: true });
          if (res && res.ok) chatBubble((mode === 'off' ? 'اتوقف: ' : 'اتشغّل: ') + x.name, 'bot');
          else chatBubble('مش اتنفّذ ' + x.name + ': ' + ((res && res.why) || 'سبب غير معروف'), 'bot');
        },
      })));
      if (c) chatBubble('كل تغيير بيتسجل، وترجع تعيده من نفس المكان.', 'bot');
      return;
    }

    if (act === 'space') {
      chatBubble('وفّر مساحة', 'me');
      const wait = chatTyping('بقيس الملفات اللي ممكن تتشال');
      const r = await post('/api/clean/scan');
      wait.stop();
      if (!r || r.ok === false) { chatBubble('مش قادر أقيس: ' + ((r && r.why) || 'سبب غير معروف'), 'bot'); return; }
      const rows = (r.items || r.rows || []).filter((x) => x && x.id);
      const free = r.freeBytes || r.free || 0;
      const can = rows.filter((x) => x.known !== false && (x.bytes || 0) > 0 && !x.strong && !x.admin);
      if (!can.length) {
        chatBubble('مفيش بند أقدر أنفّذه من هنا بحسابك الحالي' + (rows.length ? ' (الباقي محتاج صلاحية مدير أو مالوش رجوع).' : '.'), 'bot');
        return;
      }
      const total = can.reduce((a, x) => a + (x.bytes || 0), 0);
      chatCard('أقدر أحرّر ' + fmt(total), 'البنود دي قابلة للتنفيذ من غير صلاحية مدير، والحذف نهائي داخل البند الواحد.',
        can.slice(0, 4).map((x) => ({
          label: 'نظّف: ' + x.name + ' (' + fmt(x.bytes || 0) + ')',
          run: async () => {
            const before = free;
            const res = await post('/api/clean/run', { ID: x.id, Confirmed: true });
            if (res && res.ok !== false) {
              const r2 = await post('/api/clean/scan');
              const after = (r2 && (r2.freeBytes || r2.free)) || 0;
              chatBubble('اتنفّذ: ' + x.name + '. الفاضي قبل ' + fmt(before) + ' ← بعد ' + fmt(after) + '.', 'bot');
            } else {
              chatBubble('مش اتنفّذ ' + x.name + ': ' + ((res && (res.why || res.reason)) || 'سبب غير معروف'), 'bot');
            }
          },
        })));
      return;
    }

    if (act === 'install') { chatBubble('سطّب ويندوز', 'me'); await installSpaceStep(); return; }
    if (act === 'update') {
      chatBubble('حدّث البرنامج', 'me');
      const wt = chatTyping('بتأكد من آخر نسخة');
      const r = await post('/api/update/check');
      wt.stop();
      if (!r) { chatBubble('مش قادر أتحقق من التحديث دلوقتي.', 'bot'); return; }
      if (r.upToDate) { chatBubble('أنت على أحدث نسخة (' + (r.current || '') + '). مفيش حاجة تتنزّل.', 'bot'); return; }
      if (r.ok === false) { chatBubble('مش قادر أتحقق من التحديث: ' + (r.why || 'سبب غير معروف'), 'bot'); return; }
      const have = r.current || r.version || '';
      if (r.available && (r.newVersion || r.latest)) {
        chatCard('فيه نسخة أحدث: ' + (r.newVersion || r.latest), 'عندك ' + have + '. التنزيل والتحقق بيتموا هنا، وبعدها البرنامج بيقفل لحظة ويفتح لوحده على النسخة الجديدة — من غير أي حاجة تعملها إنت.', [{
          label: 'نزّل وجهّز التثبيت',
          run: async () => {
            const res = await post('/api/update/apply');
            chatBubble(res && res.ok !== false ? 'اتنزّل واتحقق منه. البرنامج هيقفل دلوقتي لحظة ويفتح لوحده على النسخة الجديدة؛ ولو الجديدة مافتحتش بيرجع للقديمة.' : ('مش اتنفّذ: ' + ((res && res.why) || 'سبب غير معروف')), 'bot');
          },
        }]);
      } else {
        chatBubble('أنت على أحدث نسخة (' + (have || 'الحالية') + ')، ومفيش أي حاجة تتنزّل.', 'bot');
      }
      return;
    }
  } catch (e) {
    chatBubble('حصلت مشكلة: ' + errText(e), 'bot');
  } finally {
    if (btn) btn.disabled = false;
  }
}

// ===== 1.4.12: مسار تسطيب ويندوز — أربع خطوات، كل واحدة مقيسة من الجهاز =====
// ١) مساحة  ٢) نسخة ويندوز (تنزيل + تحقق بصمة)  ٣) نسخة احتياطية متحققة  ٤) تشغيل setup
// مفيش «تم» من غير رقم مقيس، وأي خطوة مالهاش رجوع بتقف على ضغطة.
const GB = 1073741824;
const fmtB = (b) => (b >= GB ? (b / GB).toFixed(2) + ' جيجا' : Math.round(b / 1048576) + ' ميجا');

// سبب واحد في سطر واحد: لو السبب أصلاً بيبدأ بنفس الجملة مش بنكرّرها.
function oneLine(why, fallback) {
  const w = String(why || '').trim();
  if (!w) return fallback || 'سبب غير معروف';
  if (fallback && w.indexOf(fallback) === 0) return w;
  return fallback ? (fallback + ': ' + w) : w;
}
function chatBubbleLive(text) {
  const b = chatBubble(text, 'bot');
  return (t) => { if (b) b.textContent = t; };
}

async function installSpaceStep() {
  const say = chatBubbleLive('الخطوة ١ — بقيس المساحة…');
  const r = await post('/api/clean/scan');
  const rows = (r && (r.items || r.rows)) || [];
  const freeRaw = r ? (r.freeBytes != null ? r.freeBytes : r.free) : null;
  const free = (typeof freeRaw === 'number' && freeRaw > 0) ? freeRaw : null;
  const can = rows.filter((x) => x && x.id && (x.bytes || 0) > 0 && !x.strong && !x.admin);
  const total = can.reduce((a, x) => a + (x.bytes || 0), 0);
  say('الخطوة ١ — المساحة: ' + (free === null ? 'مش قادر أقيس الفاضي على قرص النظام' + (r && r.why ? ' (' + r.why + ')' : '') : ('الفاضي على قرص النظام ' + fmtB(free))) + '. ' +
    (can.length ? ('أقدر أحرّر ' + fmtB(total) + ' من غير صلاحية مدير.') : 'مفيش بند أقدر أحرّره من هنا (الباقي محتاج مدير أو مالوش رجوع).'));
  if (can.length) {
    chatCard('حرّر مساحة قبل التسطيب', 'البنود دي قابلة للتنفيذ من هنا، والحذف نهائي داخل البند الواحد.',
      can.slice(0, 3).map((x) => ({
        label: 'نظّف: ' + x.name + ' (' + fmtB(x.bytes || 0) + ')',
        run: async () => {
          const res = await post('/api/clean/run', { ID: x.id, Confirmed: true });
          const r2 = await post('/api/clean/scan');
          const after = (r2 && (r2.freeBytes || r2.free)) || 0;
          chatBubble(res && res.ok !== false ? ('اتنفّذ ' + x.name + '. الفاضي بقى ' + fmtB(after) + '.') : ('مش اتنفّذ: ' + ((res && res.why) || 'سبب غير معروف')), 'bot');
        },
      })));
  }
  chatCard('كمّل للخطوة ٢', 'بعد كده ننزّل نسخة ويندوز الرسمية على D: ونتحقق من بصمتها.', [{
    label: 'نزّل نسخة ويندوز', run: () => installIsoStep(),
  }]);
}

async function installIsoStep() {
  const prog = chatProgress('الخطوة ٢ — بنزّل نسخة ويندوز على D:');
  const d = await post('/api/iso/download', { Edition: '11', Dest: 'D:\\' });
  if (!d || d.ok === false) {
    prog.fail((d && d.why) || 'سبب غير معروف');
    return;
  }
  const timer = setInterval(async () => {
    try {
      const p = await fetch('/api/iso/progress').then((x) => x.json());
      const st = (p && p.state) || {};
      const pct = st.percent || st.pct || 0;
      const sp = st.speed || st.mbps || '';
      const got = st.downloaded || st.got || 0;
      const tot = st.total || st.size || 0;
      const eta = st.eta || st.remaining || '';
      let sub = pct + '%';
      if (sp) sub += ' · ' + sp;
      if (tot) sub += ' · ' + fmtB(got) + ' من ' + fmtB(tot);
      if (eta) sub += ' · باقي ' + eta;
      prog.update(pct, sub);
      if (st.done) {
        clearInterval(timer);
        prog.done('الخطوة ٢ — النسخة نزلت كاملة.');
        const v = await fetch('/api/iso/verify?path=' + encodeURIComponent(st.path || '')).then((x) => x.json());
        // القرار على match نفسها — ok لوحدها مش دليل إن الملف مطابق.
        if (v && v.match === true) chatBubble('الخطوة ٢ — البصمة مطابقة، النسخة جاهزة.', 'bot');
        else chatError('النسخة مش مطابقة: ' + ((v && (v.match_note || v.why)) || 'سبب غير معروف') + ' — مش هنكمّل بتسطيب من ملف ناقص.');
        chatCard('كمّل للخطوة ٣', 'النسخة جاهزة. الخطوة الجاية نسخة احتياطية متحققة قبل أي تسطيب.', [{
          label: 'اعمل نسخة احتياطية', run: () => installBackupStep(),
        }]);
      }
      if (st.error || st.why) { clearInterval(timer); prog.fail(st.error || st.why); }
    } catch (e) {}
  }, 2000);
}

async function installBackupStep() {
  const say = chatBubbleLive('الخطوة ٣ — بجهّز خطة النسخة الاحتياطية…');
  const pl = await fetch('/api/backup/plan').then((x) => x.json());
  if (!pl || pl.ok === false) { say('الخطوة ٣ — مش قادر أجهّز الخطة: ' + ((pl && pl.why) || 'سبب غير معروف')); return; }
  const n = (pl.files || pl.count || 0);
  const size = pl.bytes || 0;
  say('الخطوة ٣ — النسخة الاحتياطية: ' + n + ' ملف، ' + fmtB(size) + '. الوجهة: ' + (pl.dst || 'لسه مش محددة') + '.');
  if (pl.warn) chatBubble('الخطوة ٣ — ' + pl.warn, 'bot');
  chatCard('اعمل النسخة الاحتياطية على D:', 'مش هنتقدّم للتسطيب قبل ما النسخة تتحقق بالبصمة.', [{
    label: 'ابدأ النسخ',
    run: async () => {
      const r = await post('/api/backup/run', { Confirmed: true });
      const st = await fetch('/api/backup/state').then((x) => x.json());
      if (r && r.ok !== false) {
        chatBubble('الخطوة ٣ — خلص النسخ. التحقق: ' + ((st && st.verified) ? 'البصمات مطابقة' : 'لسه مش متحقق — ' + ((st && st.why) || 'شوف تاب النسخ الاحتياطي')), 'bot');
        if (st && st.verified) chatCard('كمّل للخطوة ٤', 'النسخة متحققة. التسطيب ترقية في مكانها بتحتفظ بالملفات والبرامج.', [{ label: 'شغّل التسطيب', run: () => installRunStep() }]);
      } else {
        chatBubble('الخطوة ٣ — مش اتنفّذ: ' + ((r && r.why) || 'سبب غير معروف'), 'bot');
      }
    },
  }]);
}

async function installRunStep() {
  const say = chatBubbleLive('الخطوة ٤ — بركّب النسخة كقرص…');
  const pr = await post('/api/iso/prepare', { Confirmed: true });
  if (!pr || pr.ok === false) { say('الخطوة ٤ — مش قادر أركّب النسخة: ' + ((pr && pr.why) || 'سبب غير معروف')); return; }
  const drive = (pr.prepare && (pr.prepare.drive || pr.prepare.Drive)) || '';
  say('الخطوة ٤ — النسخة اتركّبت على ' + (drive || 'قرص جديد') + '.');
  chatCard('ابدأ التسطيب', 'هيفتح معالج ويندوز. اختار «الاحتفاظ بالملفات والبرامج» (ترقية في مكانها). الجهاز هيعيد التشغيل كام مرة، وسيبه لوحده.', [{
    label: 'شغّل setup',
    run: async () => {
      const r = await post('/api/iso/run', { Drive: drive, Confirmed: true });
      chatBubble(r && r.ok !== false ? 'الخطوة ٤ — setup اشتغل. كمّل في نافذة ويندوز اللي فتحت.' : ('الخطوة ٤ — مش اشتغل: ' + ((r && r.why) || 'سبب غير معروف')), 'bot');
    },
  }]);
}

document.querySelectorAll('#chatopts .opt').forEach((b) => {
  if (!b.dataset.act) return; // 1.4.16: أزرار الأقسام مالهاش أمر مباشر
  b.addEventListener('click', () => chatAct(b.dataset.act, b));
});

const bhome = $('#bhomecheck'); // 1.4.12: بقى أوبشن جوه الشات، وموزّع #chatopts هو اللي بيشغّله
if ($('#homenums')) loadHomeFacts();

let lastScanText = '';
async function scan() {
  if (busy) return; busy = true; $('#summary').textContent = 'جارٍ فحص الجهاز…'; startScanPoll();
  try {
    const res = await fetch('/api/scan',{method:'POST'}).then(r=>r.json());
    if (res.busy) { stopScanPoll(); busy = false; $('#summary').textContent = 'هناك فحص جارٍ بالفعل، انتظر حتى ينتهي.'; return; }
    const a = res.report;
    const high = a.items.filter((i) => i.sev === 'high').length, mid = a.items.filter((i) => i.sev === 'mid').length;
    // ممنوع نقول «تمام» واحنا مش قادرين نقيس حاجة: القياس الناقص بيبان في الأول
    const miss = (a.missing || []);
    let s;
    if (miss.length) {
      s = 'الفحص ناقص: لا أستطيع قياس ' + miss.map((m) => String(m).split(' (')[0]).join('، ') + '. وهذا لا يعني أن الجهاز سليم، بل يعني أن القياس نفسه فشل.';
      if (a.items.length) s += ' ومع ذلك وجدت ' + noteWord(a.items.length) + '، والأهم: ' + a.items[0].title + '.';
    } else {
      s = a.items.length === 0 ? 'الجهاز سليم: قُرئت كل القياسات ولا مشكلة واضحة فيها.' : 'وجدت ' + noteWord(a.items.length) + (high ? ' (' + high + ' مهمة)' : mid ? ' (' + mid + ' متوسطة)' : '') + '. والأهم: ' + a.items[0].title + '.';
    }
    // Go بيرجّع "windows" مش "win32" — المقارنة القديمة كانت بتخلّي الرسالة تظهر على ويندوز نفسه
    if (!(res.platform === 'windows' || res.platform === 'win32')) s += ' (الفحص الكامل يعمل على ويندوز فقط.)';
    if (res.prev) { const still = a.items.filter((i) => res.prev.titles.indexOf(i.title) !== -1).length; s += ' مقارنة بآخر فحص: ' + noteWord(still) + ' لا تزال قائمة.'; }
    $('#summary').textContent = '';
    homeResult(s, a);
    lastScanText = s;
    const cards = $('#cards'); cards.textContent = '';
    a.cards.forEach((c) => { const d = el('div', 'c'); d.appendChild(el('span', '', c.k)); d.appendChild(el('b', '', c.v)); if (c.sub) d.appendChild(el('span', '', c.sub)); cards.appendChild(d); });
    const items = $('#items'); items.textContent = '';
    if (!a.items.length) items.appendChild(el('div', 'note', 'لا يوجد شيء واضح.'));
    // 1.4.9: نفس السبب بيتقال مرة واحدة فوق مجموعته، وكل بند سطر قصير لوحده
    const shortWhy = (w) => { const t = String(w || '').trim(); const k = t.indexOf('. '); return k > 0 ? t.slice(0, k) : t; };
    const groups = [];
    a.items.forEach((i) => {
      const key = shortWhy(i.why);
      let g = null;
      for (const x of groups) if (x.key === key) { g = x; break; }
      if (!g) { g = { key: key, why: String(i.why || '').trim(), list: [] }; groups.push(g); }
      g.list.push(i);
    });
    groups.forEach((g) => {
      const note = g.list.length === 1 ? g.why : g.key;
      if (note) items.appendChild(el('div', 'note', note));
      g.list.forEach((i) => { const d = el('div', 'it ' + i.sev); d.appendChild(el('b', '', i.title)); items.appendChild(d); });
    });
    const pr = $('#procs'); pr.textContent = '';
    a.procs.forEach((p) => { const d = el('div', 'p'); d.appendChild(el('span', '', p.Name)); d.appendChild(el('span', '', p.MB + ' ميجابايت')); pr.appendChild(d); });
  } catch (e) { $('#summary').textContent = 'الفحص ما كملش: ' + errText(e); }
  stopScanPoll();
  busy = false;
}
// 1.3.19: بنود بدء التشغيل الحقيقية. 1.3.40: كل بند لازم «جرّب وارجّع» الأول —
// البند مايتفعّلش للاستخدام العادي قبل ما يتنفّذ فعلًا على الجهاز ويتشال.
function trialView(res) {
  const box = el('div', 'note');
  (res.steps || []).forEach((s) => {
    box.appendChild(el('div', '', '• ' + s.label + ' — ' + s.path));
    box.appendChild(el('div', '', 'قبل: ' + s.before + ' · كتبنا: ' + s.wrote + ' · بعد الكتابة: ' + s.read + ' · بعد الرجوع: ' + s.final + (s.ok ? ' (تمام)' : ' (مش رجع زي ما كان)')));
  });
  if (res.left) box.appendChild(el('div', '', 'القيمة اللي سابها: ' + res.left));
  if (res.why) box.appendChild(el('div', '', 'السبب: ' + res.why));
  return box;
}

function trialConfirmText(title) {
  return 'هيتم: جرّب وارجّع — ' + title + '\n\nده هيكتب قيمة في الريجستري ويرجّعها في نفس اللحظة. لو الرجوع فشل هقولك القيمة اللي سايبها.';
}

async function runTrial(payload, onDone) {
  const res = await post('/api/repair/selftest', Object.assign({ Confirmed: true }, payload));
  onDone(res);
}

async function showActs() {
  const box = $('#acts');
  box.textContent = 'جارٍ قراءة بنود بدء التشغيل…';
  let r = null;
  try { r = await fetch('/api/speed/list').then((x) => x.json()); } catch (e) { r = null; }
  box.textContent = '';
  if (!r || r.ok === false) {
    box.appendChild(el('div', 'note', (r && r.why) || 'مش قادر أقرا بنود بدء التشغيل.'));
    return;
  }
  const list = r.items || [];
  if (!list.length) { box.appendChild(el('div', 'note', 'مفيش بنود بدء تشغيل في حسابك.')); return; }
  list.forEach((a) => {
    const d = el('div', 'a');
    d.appendChild(el('b', '', a.name));
    d.appendChild(el('p', '', 'الحالة الآن: ' + (a.state === 'on' ? 'شغّال' : 'متوقف') + ' · المفتاح: HKCU'));
    const row = el('div', 'row');
    const out = el('div', 'note', '');
    if (!a.tested) {
      d.appendChild(el('p', 'note', 'البند ده مقفول لحد ما «جرّب وارجّع» ينجح على الجهاز ده.'));
      const t = el('button', 'btn', 'جرّب وارجّع');
      const c = el('span', 'note', '');
      t.addEventListener('click', async () => {
        if (t.disabled) return;
        if (!armedConfirm('trial-startup:' + a.name, trialConfirmText(a.name))) return;
        t.disabled = true; c.textContent = 'بيجرّب ويرجّع…';
        await runTrial({ ID: 'speed', Name: a.name }, (res) => {
          t.disabled = false;
          c.textContent = res.ok ? 'التجربة نجحت والقيمة رجعت زي ما كانت.' : 'التجربة ما نجحتش.';
          out.textContent = '';
          out.appendChild(trialView(res));
          if (!out.parentNode) d.appendChild(out);
          if (res.ok) showActs();
        });
      });
      row.appendChild(t); row.appendChild(c);
    } else {
      const mode = a.state === 'on' ? 'off' : 'on';
      const b = el('button', 'btn' + (mode === 'off' ? '' : ' ghost'), mode === 'off' ? 'أوقفه' : 'شغّله');
      const c = el('span', 'note', 'اتجرب واتشال في ' + (a.test_at || '—'));
      b.addEventListener('click', async () => {
        if (b.disabled) return;
        if (!armedConfirm('startup:' + a.name + ':' + mode, 'سيتم ' + (mode === 'on' ? 'تشغيل' : 'إيقاف') + ': ' + a.name + ' (الحالة الآن: ' + (a.state === 'on' ? 'شغّال' : 'متوقف') + ')، وهيتسجّل في كارت التراجع.')) return;
        b.disabled = true;
        c.textContent = 'جارٍ التنفيذ…';
        try {
          const res = await post('/api/speed/apply', { Name: a.name, Mode: mode, Confirmed: true });
          if (!res.ok) { c.textContent = res.why || 'لم ينجح.'; b.disabled = false; return; }
          c.textContent = 'تم. الحالة الجديدة: ' + (res.after === 'on' ? 'شغّال' : 'متوقف') + '.';
          loadUndo();
          showActs();
        } catch (e) { c.textContent = 'حدثت مشكلة: ' + errText(e); b.disabled = false; }
      });
      row.appendChild(b); row.appendChild(c);
    }
    // 1.3.40: مفيش إطار فاضي — الصف بيتعرض بس لو فيه إجراء أو نص.
    if (row.childNodes.length) d.appendChild(row);
    if (out.childNodes.length) d.appendChild(out);
    box.appendChild(d);
  });
}

// 1.3.40: قسم «إصلاح». كل بند بيغيّر قيمة في حسابك بقيمته القديمة محفوظة.
// والقاعدة اللي بتحكم: البند مايتفعّلش قبل «جرّب وارجّع» — تنفيذ حقيقي على
// الجهاز، وقراءة، ورجوع، وقراءة تاني، والقيم كلها معروضة.
async function showRepairs() {
  const box = $('#reps');
  if (!box) return;
  box.textContent = 'جارٍ قراءة حالة الإصلاحات…';
  let r = null;
  try { r = await fetch('/api/repair/list').then((x) => x.json()); } catch (e) { r = null; }
  box.textContent = '';
  if (!r || r.ok === false) {
    box.appendChild(el('div', 'note', (r && r.why) || 'مش قادر أقرا حالة الإصلاحات.'));
    return;
  }
  const items = r.items || [];
  items.forEach((it) => {
    const d = el('div', 'a');
    d.appendChild(el('b', '', it.title));
    d.appendChild(el('p', '', it.what));
    d.appendChild(el('p', 'note', 'الخطورة: ' + it.risk));
    let state = 'الحالة: مش مطبّق.';
    if (it.err) state = 'مش قادر أقرا حالته: ' + it.err;
    else if (it.applied) state = 'الحالة: مطبّق على الجهاز دلوقتي.';
    d.appendChild(el('p', 'note', state));
    if (it.test_why) d.appendChild(el('p', 'note', 'آخر تجربة ما نجحتش: ' + it.test_why));
    if (it.test_left) d.appendChild(el('p', 'note', 'القيمة اللي سابتها التجربة: ' + it.test_left));
    const row = el('div', 'row');
    const out = el('div', 'note', '');
    if (!it.tested && !it.err) {
      d.appendChild(el('p', 'note', 'البند ده مقفول لحد ما «جرّب وارجّع» ينجح على الجهاز ده.'));
      const t = el('button', 'btn', 'جرّب وارجّع');
      const c = el('span', 'note', '');
      t.addEventListener('click', async () => {
        if (t.disabled) return;
        if (!armedConfirm('trial:' + it.title, trialConfirmText(it.title))) return;
        t.disabled = true; c.textContent = 'بيجرّب ويرجّع…';
        await runTrial({ ID: it.id }, (res) => {
          t.disabled = false;
          c.textContent = res.ok ? 'التجربة نجحت والقيمة رجعت زي ما كانت.' : 'التجربة ما نجحتش.';
          out.textContent = '';
          out.appendChild(trialView(res));
          if (!out.parentNode) d.appendChild(out);
          if (res.ok) showRepairs();
        });
      });
      row.appendChild(t); row.appendChild(c);
    } else if (!it.err && !it.applied) {
      const b = el('button', 'btn', 'طبّقه');
      const c = el('span', 'note', 'اتجرب واتشال في ' + (it.test_at || '—'));
      b.addEventListener('click', async () => {
        if (b.disabled) return;
        if (!armedConfirm('apply:' + it.id, 'هيتم: ' + it.title + ' — ' + it.what + '. الخطورة: ' + it.risk + '. وهيتسجّل في كارت التراجع.')) return;
        b.disabled = true; c.textContent = 'جارٍ التنفيذ…';
        try {
          const res = await post('/api/repair/apply', { ID: it.id, Confirmed: true });
          if (!res.ok) { c.textContent = res.why || 'لم ينجح.'; b.disabled = false; return; }
          c.textContent = 'تم. الحالة الجديدة اتقرأت من الجهاز.';
          loadUndo();
          showRepairs();
        } catch (e) { c.textContent = 'حدثت مشكلة: ' + errText(e); b.disabled = false; }
      });
      row.appendChild(b); row.appendChild(c);
    } else if (it.applied) {
      row.appendChild(el('span', 'note', 'التراجع من كارت التراجع.'));
    }
    // 1.3.40: مفيش إطار فاضي — الكارت بيخلص عند آخر سطر فيه معنى.
    if (row.childNodes.length) d.appendChild(row);
    if (out.childNodes.length) d.appendChild(out);
    box.appendChild(d);
  });
  // العدّاد: إصلاحات متاحة + بنود بدء تشغيل شغّالة (اللي بيتقفل بضغطة).
  const pill = $('#reppill');
  if (pill) {
    let n = items.filter((it) => it.tested && !it.applied && !it.err).length;
    try {
      const a = await fetch('/api/speed/list').then((x) => x.json());
      if (a && a.ok !== false) n += (a.items || []).filter((x) => x.tested && x.state === 'on').length;
    } catch (e) { /* العدّاد بيقل، ومش بيدّعي رقم أكبر */ }
    pill.textContent = n > 0 ? (n === 1 ? 'بند واحد جاهز للتنفيذ' : n + ' بنود جاهزة للتنفيذ') : 'مفيش بند جاهز — فيه بنود مستنية «جرّب وارجّع»';
  }
}

// 1.3.39: قياس أسباب البطء. كل رقم مقيس من الجهاز؛ اللي مش مقاس بيقول مش قادر أقيس.
async function showSpeed() {
  const btn = $('#spmeasure');
  const planBox = $('#spplan');
  if (!planBox) return;
  const setCard = (v, s, val, sub, unknown) => {
    const ve = $(v), se = $(s);
    if (ve) { ve.textContent = val; ve.classList.toggle('zero', !!unknown); }
    if (se) se.textContent = sub;
  };
  const run = async () => {
    if (btn) { btn.disabled = true; btn.textContent = 'بيقس…'; }
    planBox.textContent = 'بيقيس الجهاز…';
    let r = null;
    try { r = await fetch('/api/speed/measure').then((x) => x.json()); } catch (e) { r = null; }
    if (btn) { btn.disabled = false; btn.textContent = 'اقيس الجهاز الآن'; }
    if (!r || r.ok === false) {
      planBox.textContent = (r && r.why) || 'مش قادر أقيس الجهاز الآن.';
      return;
    }
    const at = $('#spat'); if (at) at.textContent = 'آخر قياس: ' + (r.at || '—');
    // الكروت
    if (r.boot && r.boot.sec > 0) setCard('#spboot', '#spboots', r.boot.sec.toFixed(0) + ' ث', 'من سجل أداء الإقلاع');
    else setCard('#spboot', '#spboots', 'مش مقيس', (r.boot && r.boot.err) || 'مفيش قراءة', true);
    if (r.disk && r.disk.samples > 0) {
      const qs = (r.disk.queue_samples > 0) ? ' · الطابور ' + r.disk.queue.toFixed(1) : ' · الطابور مش مقيس';
      setCard('#spdisk', '#spdisks', r.disk.ms.toFixed(1) + ' مللي', r.disk.samples + ' قراءات' + qs);
    } else setCard('#spdisk', '#spdisks', 'مش مقيس', (r.disk && r.disk.err) || 'مفيش قراءة', true);
    if (r.mem && r.mem.total_mb > 0) setCard('#spmem', '#spmems', (r.mem.free_mb / 1024).toFixed(1) + ' جيجا', 'من إجمالي ' + (r.mem.total_mb / 1024).toFixed(1) + ' جيجا');
    else setCard('#spmem', '#spmems', 'مش مقيس', (r.mem && r.mem.err) || 'مفيش قراءة', true);
    if (r.cpu && r.cpu.samples > 0) setCard('#spcpu', '#spcpus', r.cpu.pct.toFixed(0) + '%', r.cpu.samples + ' قراءات');
    else setCard('#spcpu', '#spcpus', 'مش مقيس', (r.cpu && r.cpu.err) || 'مفيش قراءة', true);
    // الخطوات
    const plan = r.plan || [];
    const pill = $('#sppill');
    // 1.3.40: العدّاد هنا بيعد توصيات، مش بنود تنفيذ. التنفيذ في قسم «إصلاح».
    if (pill) pill.textContent = plan.length ? (plan.length === 1 ? 'توصية واحدة' : plan.length + ' توصيات') : 'مفيش حاجة واضحة';
    planBox.textContent = '';
    if (!plan.length) planBox.appendChild(el('div', 'note', 'مفيش خطوة مقترحة من القياس الحالي. الأرقام فوق كلها في المدى الطبيعي.'));
    plan.forEach((p) => {
      const d = el('div', 'a');
      d.appendChild(el('b', '', p.title));
      d.appendChild(el('p', '', p.why));
      if (p.note) d.appendChild(el('p', 'note', p.note));
      const row = el('div', 'row');
      if (p.run_here && p.action === 'disable_startup') {
        row.appendChild(el('span', 'note', 'ده بيتنفّذ من قسم «إصلاح» فوق: «' + (p.name || '') + '» في بنود بدء التشغيل.'));
      } else if (!p.unknown) {
        row.appendChild(el('span', 'note', 'مش هيتنفّذ من هنا — محتاج خطوة منك أو صلاحية مدير.'));
      }
      d.appendChild(row);
      planBox.appendChild(d);
    });
    // أكبر البرامج
    const tp = $('#sptop');
    if (tp) {
      tp.textContent = '';
      const top = r.top || [];
      if (!top.length) tp.appendChild(el('div', 'note', r.top_err || 'مفيش قراءة.'));
      top.slice(0, 8).forEach((p) => {
        const d = el('div', 'p');
        d.appendChild(el('span', '', p.name));
        d.appendChild(el('span', '', p.mb.toFixed(0) + ' ميجابايت'));
        tp.appendChild(d);
      });
    }
  };
  if (btn && !btn.dataset.wired) { btn.dataset.wired = '1'; btn.addEventListener('click', run); }
  await run();
}

// 1.4.16: مفيش تابات ولا شريط جانبي. كل قسم بقى زرار عادي في الشات،
// والضغط عليه بيفتح القسم تحت الشات. «صحة الجهاز» هي الشاشة الافتراضية
// (الشات نفسه جواها)، فبتفضل ظاهرة دايمًا.
const PANELS = ['health', 'advisor', 'autoagent', 'accel', 'clean', 'space', 'sec', 'tools', 'update', 'install', 'remote', 'ai', 'log', 'approvals'];

function openPanel(id) {
  PANELS.forEach((pid) => {
    const sec = $('#' + pid);
    if (!sec) return;
    sec.hidden = pid === 'health' ? false : pid !== id;
  });
  document.querySelectorAll('[data-tab]').forEach((x) => x.classList.toggle('on', x.dataset.tab === id));
  const sec = $('#' + id);
  if (id !== 'health' && sec && sec.scrollIntoView) sec.scrollIntoView({ behavior: 'smooth', block: 'start' });
  if (id === 'health' && window.scrollTo) window.scrollTo({ top: 0, behavior: 'smooth' });
}

// الشات بيفهم كلمتين: كل زرار قسم بيتفتح، والنص الحر بيتحوّل لأقرب أمر.
function chatAsk(text) {
  const t = String(text || '').trim();
  if (!t) return;
  chatBubble(t, 'user');
  const map = [
    [/فحص|افحص|بطيء|تقيل|صحة|أرقام/, 'health', 'scan'],
    [/مسار|مساحة|امتل|مليان|جيجا/, 'space', 'space'],
    [/نضف|نظف|تنظيف|امسح|مسح/, 'clean', null],
    [/سرع|تسريع|بدء التشغيل/, 'accel', null],
    [/أمان|امان|فيروس|حماية/, 'sec', null],
    [/تحديث|حدّث|نسخة جديدة|حديث/, 'update', null],
    [/سطّب|تسطيب|ويندوز|iso/, 'install', null],
    [/هاتف|موبايل|ريموت|تحكم/, 'remote', null],
    [/سجل|لوج|عمليات/, 'log', null],
    [/محرك|موديل|ذكاء/, 'ai', null],
    [/مستشار|نصيحة/, 'advisor', null],
    [/تشخيص/, 'autoagent', null],
  ];
  for (const [re, panel, act] of map) {
    if (re.test(t)) {
      if (act) {
        const btn = document.querySelector('#chatopts [data-act="' + act + '"]');
        if (btn) { btn.click(); return; }
      }
      openPanel(panel);
      return;
    }
  }
  chatBubble('مش فاهم الطلب ده. اختار من الأزرار تحت — أو اكتب كلمة زي «مساحة» أو «تنظيف».', 'bot');
}

// أزرار الشات اللي مالهاش لوحة: السجل والقناة بيترسموا رسايل وكروت هنا.
document.querySelectorAll('[data-chat]').forEach((b) => b.addEventListener('click', () => {
  if (b.dataset.chat === 'ops') chatOpsLog();
  if (b.dataset.chat === 'chan') chatChannelCard();
  if (b.dataset.chat === 'selftest') chatSelfTest();
}));

document.querySelectorAll('[data-tab]').forEach((b) => b.addEventListener('click', async () => {
  const id = b.dataset.tab;
  openPanel(id);
  if (id === 'health') loadHomeFacts();
  if (id === 'accel') { showRepairs(); showSpeed(); showActs(); }
  if (id === 'clean') cleanListLoad();
  if (id === 'autoagent') aaLoad();
  if (id === 'install') { isoRamNote(); if (window.ssuLoad) window.ssuLoad(); if (window.nextStepLoad) window.nextStepLoad(); }
  if (id === 'approvals') apprLoad();
  if (id === 'log') {
    try {
      const arr = await fetch('/api/log').then((r) => r.json());
      $('#logbox').textContent = Array.isArray(arr) ? (arr.join('\n') || '(فارغ)') : ('لم أستطع قراءة السجل: ' + ((arr && arr.why) || 'رد غير متوقع من البرنامج'));
    } catch (e) {
      $('#logbox').textContent = 'لم أستطع قراءة السجل: ' + errText(e);
    }
  }
}));
// مربع الكتابة: Enter أو الزرار بيبعت، والشات بيردّ.
(function () {
  const inp = $('#chatask');
  const btn = $('#bchatask');
  if (!inp || !btn) return;
  const send = () => { const v = inp.value; inp.value = ''; chatAsk(v); };
  btn.addEventListener('click', send);
  inp.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); send(); } });
})();

// 1.4.21: فحص ذاتي — سطر واحد في الشات، وتفاصيل الفشل بس.
async function chatSelfTest() {
  let r = null;
  try { r = await fetch('/api/selftest').then((x) => x.json()); } catch (e) { r = null; }
  if (!r) { chatBubble('مش قادر أجري الفحص الذاتي دلوقتي.', 'bot', 'err'); return; }
  const bad = (r.items || []).filter((x) => !x.ok);
  chatBubble(r.line || ('فحص ذاتي: ' + r.passed + '/' + r.total), 'bot', bad.length ? 'err' : '');
  bad.forEach((x) => chatBubble('• ' + x.name + ': ' + (x.why || 'فشل'), 'bot', 'err'));
}

// 1.4.16: السجل بقي رسايل شات — آخر ١٠ عمليات، كل واحدة في فقاعة قصيرة.
async function chatOpsLog() {
  let r = null;
  try { r = await fetch('/api/ops/log').then((x) => x.json()); } catch (e) { r = null; }
  if (!r || r.ok === false) { chatBubble('مش قادر أقرا سجل العمليات دلوقتي.', 'bot', 'err'); return; }
  const items = (r.items || []).slice(0, 10);
  if (!items.length) { chatBubble('لسه مفيش عمليات مسجّلة. أول تنظيف أو إصلاح هيتسجل هنا.', 'bot'); return; }
  const kindAr = { clean: 'تنظيف', repair: 'إصلاح', startup: 'بدء التشغيل' };
  chatBubble('آخر ' + items.length + ' عملية:', 'bot');
  items.forEach((e) => {
    const bits = [(kindAr[e.kind] || e.kind) + ': ' + (e.item || '—')];
    if (e.freed_mb) bits.push('اتحرر ' + e.freed_mb + ' ميجابايت');
    if (e.deleted) bits.push(e.deleted + ' ملف اتمسح');
    if (e.failed) bits.push(e.failed + ' فشل');
    if (e.undo_id) bits.push('ليه تراجع');
    if (e.ok === false) bits.push('ما نجحش');
    chatBubble((e.at ? e.at + ' — ' : '') + bits.join(' · '), 'bot');
  });
}

// 1.4.16: القناة بقت كارت في الشات — الحالة وزرار واحد، والموافقات كروت لوحدها.
async function chatChannelCard() {
  let c = null;
  try { c = await fetch('/api/channel').then((x) => x.json()); } catch (e) { c = null; }
  if (!c) { chatBubble('مش قادر أقرا حالة القناة دلوقتي.', 'bot', 'err'); return; }
  const on = !!c.on;
  chatCard(
    'قناة أوامر أنيس: ' + (on ? 'مفتوحة' : 'مقفولة'),
    on
      ? 'الأوامر بتوصل، وكل أمر بيغيّر حاجة بيقف على موافقتك في كارت هنا في الشات.'
      : 'مفيش أي أمر بيوصل. لو فتحتها، الأوامر اللي بتغيّر حاجة هتظهر ككروت موافقة هنا.',
    [{ label: on ? 'اقفل القناة' : 'افتح القناة', ghost: on, run: async () => {
      try {
        await fetch('/api/channel/toggle', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ On: !on }) });
        chatBubble(!on ? 'القناة اتفتحت. الموافقات هتيجي كروت هنا.' : 'القناة اتقفلت، ومفيش أوامر هتوصل.', 'bot');
      } catch (e) { chatBubble('مش قادر أغيّر حالة القناة: ' + errText(e), 'bot', 'err'); }
    } }]
  );
}

// 1.4.16: سطر واحد بيقول الحقيقة عن النت. البرنامج كله محلي؛
// اللي محتاج نت هو تنزيل نسخة ويندوز وتحديث البرنامج بس.
async function netLine() {
  const elx = $('#netline');
  if (!elx) return;
  elx.textContent = 'شغال محليًا';
  elx.classList.remove('off');
  let why = '';
  try {
    const r = await post('/api/update/check');
    if (r && r.ok === false) why = (r.why || 'السيرفر مش رادّ');
  } catch (e) {
    why = errText(e);
  }
  if (!why) return;
  // 1.4.57: «مفيش اتصال» كانت كذبة لما القناة شغالة والمانيفست بس هو اللي فشل.
  // بنسأل القناة الأول، وبنقول الحقيقة: القناة شغالة، وفحص التحديث هو اللي فشل.
  let chanOn = false;
  try {
    const c = await fetch('/api/channel').then((x) => x.json());
    chanOn = !!(c && c.on);
  } catch (e) { chanOn = false; }
  elx.textContent = chanOn
    ? 'القناة شغالة والأوامر بتوصل. فحص التحديث هو اللي مش رادّ: ' + why
    : 'مفيش اتصال — الأوامر المحلية شغالة، والتنزيل والتحديث محتاجين نت';
  elx.classList.add('off');
}
setTimeout(netLine, 1200);

// 1.4.19: سطر واحد في الشات عند كل إقلاع يقول حالة القناة — بدل ما المستخدم
// يدوّر على تاب مخفي. وزرار «القناة» في صف الأزرار بيفتحها من غير أي تاب.
(async function channelBootLine() {
  try {
    const c = await fetch('/api/channel').then((r) => r.json());
    if (!c) return;
    chatBubble(c.on
      ? 'القناة: مفتوحة — أوامر أنيس توصل، والموافقات هتظهر كروت هنا.'
      : 'القناة: مقفولة — اضغط «القناة» في الأزرار تحت عشان تفتحها.', 'bot');
  } catch (e) { /* الشبكة المحلية مش بترد: مفيش سطر، ومفيش ادعاء */ }
})();

// ---- المحرك المحلي (1.3.58): موديل مفتوح على جهاز المستخدم ----
// البرنامج بيكلم السيرفر بنفسه (127.0.0.1)، فمفيش CORS ولا حجب من المتصفح.
let aiUp = '';
let aiAbort = null;
function aiSay(id, text) { const b = $(id); if (b) { b.hidden = !text; b.textContent = text || ''; } }
async function aiScan() {
  aiSay('#aistate', 'بيدوّر على سيرفر شغال…');
  try {
    const r = await fetch('/api/ai').then((x) => x.json());
    if (!r || !r.ok) { aiSay('#aistate', 'مقدرتش أفحص السيرفرات. جرّب تاني.'); return; }
    aiUp = r.up || '';
    const upName = (r.servers || []).filter((s) => s.up).map((s) => s.name).join('، ');
    aiSay('#aistate', aiUp ? ('سيرفر شغال: ' + upName + '.') : (r.hint || 'مفيش سيرفر شغال.'));
    aiSay('#airec', r.rec ? ('الحجم المناسب لجهازك: ' + r.rec.size + ' — ' + r.rec.why) : '');
    aiSay('#aicors', r.cors || '');
    aiSay('#airo', r.readonly || '');
    const bm = $('#baimodels'); if (bm) bm.hidden = !aiUp;
    if (!aiUp) { const row = $('#airow'); if (row) row.hidden = true; const box = $('#aichatbox'); if (box) box.hidden = true; }
  } catch (e) { aiSay('#aistate', 'مقدرتش أوصل للبرنامج. جرّب تاني.'); }
}
async function aiModels() {
  if (!aiUp) { aiSay('#aistate', 'مفيش سيرفر شغال — شغّل LM Studio أو Ollama الأول.'); return; }
  aiSay('#aistate', 'بجيب الموديلات…');
  try {
    const r = await post('/api/ai', { op: 'models', server: aiUp });
    if (!r || !r.ok) { aiSay('#aistate', (r && r.why) || 'مقدرتش أجيب الموديلات.'); return; }
    const sel = $('#aimodel');
    if (sel) {
      sel.textContent = '';
      (r.models || []).forEach((m) => {
        const o = document.createElement('option');
        o.value = m.id;
        let tag = '';
        if (m.params_b) tag = ' — ' + m.params_b + 'B ' + (m.fits ? '(بيسع في رامك)' : '(أكبر من المتاح)');
        else tag = ' — الحجم مش معروف';
        o.textContent = m.id + tag;
        sel.appendChild(o);
      });
    }
    const row = $('#airow'), box = $('#aichatbox');
    if (row) row.hidden = !(r.models || []).length;
    if (box) box.hidden = !(r.models || []).length;
    const fitNote = r.fit_note ? (' ' + r.fit_note) : '';
    const estNote = r.est_note ? (' ' + r.est_note) : '';
    aiSay('#aistate', (r.models || []).length ? ('السيرفر بيدي ' + r.models.length + ' موديل، وميزانية جهازك ' + (Math.round((r.budget_gb || 0) * 10) / 10) + ' جيجا. اختار واحد واكتب سؤالك.' + fitNote + estNote) : 'مفيش موديل محمّل على السيرفر.');
  } catch (e) { aiSay('#aistate', 'مقدرتش أجيب الموديلات. جرّب تاني.'); }
}
async function aiSend() {
  const sel = $('#aimodel'), inp = $('#aiin'), out = $('#aiout');
  const model = sel && sel.value;
  const text = inp && inp.value.trim();
  if (!aiUp || !model || !text) { aiSay('#aistate', 'اختار موديل واكتب سؤال الأول.'); return; }
  if (out) out.textContent = '';
  const btn = $('#baisend'), stop = $('#baistop');
  if (btn) btn.disabled = true;
  if (stop) stop.hidden = false;
  aiAbort = new AbortController();
  try {
    const resp = await fetch('/api/ai', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ op: 'chat', server: aiUp, model, messages: [{ role: 'user', content: text }] }),
      signal: aiAbort.signal,
    });
    if (!resp.ok || !resp.body) {
      let why = '';
      try { why = (await resp.json()).why || ''; } catch (e) { why = ''; }
      if (out) out.textContent = why || 'السيرفر رفض الطلب.';
      return;
    }
    const reader = resp.body.getReader();
    const dec = new TextDecoder();
    let buf = '';
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += dec.decode(value, { stream: true });
      const lines = buf.split('\n');
      buf = lines.pop() || '';
      for (const line of lines) {
        const t = line.trim();
        if (!t.startsWith('data:')) continue;
        const payload = t.slice(5).trim();
        if (payload === '[DONE]') continue;
        try {
          const j = JSON.parse(payload);
          const d = j.choices && j.choices[0] && j.choices[0].delta;
          if (d && d.content && out) out.textContent += d.content;
        } catch (e) { /* سطر مش كامل */ }
      }
    }
  } catch (e) {
    if (e && e.name === 'AbortError') { if (out) out.textContent += '\n\n[وقفت]'; }
    else if (out) out.textContent += '\n\n[انقطع الاتصال بالسيرفر]';
  } finally {
    aiAbort = null;
    if (btn) btn.disabled = false;
    if (stop) stop.hidden = true;
  }
}
if ($('#baiscan')) {
  $('#baiscan').addEventListener('click', aiScan);
  const bm = $('#baimodels'); if (bm) bm.addEventListener('click', aiModels);
  const bs = $('#baisend'); if (bs) bs.addEventListener('click', aiSend);
  const st = $('#baistop'); if (st) st.addEventListener('click', () => { if (aiAbort) aiAbort.abort(); });
}

// ---- قناة أوامر أنيس (1.3.1): حالة واضحة + قفل + موافقة على أوامر التغيير ----
// 1.3.48: الاسم العربي الأول، والمعرّف التقني جنبه بخط صغير (هو اللي بيتكتب في واتساب).
let cmdNameMap = {};
function cmdName(id) { return cmdNameMap[id] || 'أمر'; }
function renderCmds(box, c) {
  const items = (c && c.cmdItems) || [];
  box.textContent = '';
  if (!items.length) { box.textContent = (c && c.cmds || []).join(' · '); return; }
  const wrap = el('div', 'cmdlist');
  items.forEach((it) => {
    const d = el('div', 'cmditem');
    cmdNameMap[it.id] = it.title || '';
    const head = el('div', '');
    head.appendChild(el('b', '', it.title || 'أمر'));
    const code = el('code', '', it.id);
    code.dir = 'ltr';
    code.style.fontSize = '11px';
    code.style.opacity = '0.65';
    code.style.marginInlineStart = '6px';
    head.appendChild(code);
    if (!it.ro) {
      const need = el('span', '', ' — محتاج موافقتك على الشاشة');
      need.style.fontSize = '11px';
      need.style.opacity = '0.8';
      head.appendChild(need);
    }
    d.appendChild(head);
    if (it.desc) { const p = el('p', 'note', it.desc); p.style.margin = '2px 0 6px'; d.appendChild(p); }
    wrap.appendChild(d);
  });
  box.appendChild(wrap);
}
// 1.3.56: آخر أمر اترفض بيظهر هنا بكلام واضح — مش يختفي في صمت.
function chanRejectLine(rj) {
  if (!rj || !rj.at) return '';
  let when = '';
  try { when = ' (' + new Date(rj.at).toLocaleTimeString('ar-EG') + ')'; } catch (e) { when = ''; }
  const why = rj.why || 'سبب غير معروف';
  return 'آخر أمر اترفض' + when + ': ' + why + '. الأمر اللي بيتبعت لازم يبقى بنفس نسخة البرنامج الشغال، ومفيش أي أمر بيترفض في صمت.';
}
function chanLine(on, last, lastErr, stale, reject, expired) {
  const box = $('#chanstate');
  if (!box) return;
  if (!on) { box.textContent = 'قناة أوامر أنيس: مغلقة. لا يحدث أي اتصال خارجي.'; return; }
  let s = stale
    ? 'قناة أوامر أنيس: مفتوحة، لكن المراقبة متوقفة الآن — البرنامج بيحاول يعيد تشغيلها تلقائيًا.'
    : 'قناة أوامر أنيس: مفتوحة.';
  if (last) s += ' آخر فحص ناجح: ' + new Date(last).toLocaleTimeString('ar-EG') + '.';
  if (lastErr) s += ' آخر محاولة فشلت (' + lastErr + ')، والبرنامج يعيد المحاولة تلقائيًا دون أن يتوقف.';
  if (stale) s += ' لو فضلت متوقفة، اقفل القناة وافتحها من الزر.';
  const rl = chanRejectLine(reject);
  if (rl) s += ' ' + rl;
  // 1.4.53: الأمر المنتهي بيفضل ظاهر — «منتهي، مش منفّذ».
  if (expired) s += ' ' + expired;
  box.textContent = s;
}
async function loadChan() {
  try {
    const c = await fetch('/api/channel').then((r) => r.json());
    chanLine(c.on, c.last, c.lastErr, c.stale, c.reject, c.expired);
    const b = $('#bchantoggle');
    if (b) b.textContent = c.on ? 'أغلق قناة أنيس' : 'افتح قناة أنيس';
    const cm = $('#chancmds');
    if (cm) renderCmds(cm, c);
    const row = $('#chantopicrow'), tp = $('#chantopic');
    if (row && tp) { row.hidden = !c.topic; tp.textContent = c.topic || ''; }
    const drow = $('#chandevrow'), dv = $('#chandev');
    if (drow && dv) { drow.hidden = !c.on || !c.dev; dv.textContent = c.dev || ''; }
  } catch (e) {}
}
// أحجام بنود الأمر المعلّق: بتتقاس مرة واحدة لما الكارت يتفتح، ومابتتعادش كل ٥ ثواني.
const batchSizes = new Map();
function mbText(n) { return (n / (1024 * 1024)).toFixed(1) + ' ميجا'; }
function batchCard(it) {
  const d = el('div', 'it mid');
  d.appendChild(el('b', '', 'أمر بانتظار موافقتك: ' + cmdName(it.cmd)));
  d.appendChild(el('p', 'note', 'شيل علامة أي بند مش عايزه — اللي فاضل هو اللي هيتنفّذ. مفيش أي حاجة بتتنفّذ قبل ضغطتك.'));

  const list = it.items || [];
  const picks = [];
  const rows = el('div', '');
  const stop = [];
  list.forEach((b) => {
    if (b.irreversible) { stop.push(b); return; }
    const r = el('div', '');
    r.style.cssText = 'display:flex;align-items:center;gap:10px;padding:6px 0;border-bottom:1px solid rgba(255,255,255,.06)';
    const cb = document.createElement('input');
    cb.type = 'checkbox';
    cb.checked = true;
    cb.style.cssText = 'width:18px;height:18px;flex:none';
    cb.setAttribute('aria-label', 'اختيار ' + b.name);
    const nm = el('span', '', b.name);
    nm.style.flex = '1';
    const sz = el('span', 'note', 'بيقاس…');
    sz.style.minWidth = '90px';
    sz.style.textAlign = 'left';
    sz.dataset.id = b.id;
    r.appendChild(cb); r.appendChild(nm); r.appendChild(sz);
    rows.appendChild(r);
    picks.push({ id: b.id, cb: cb, sz: sz });
  });
  if (!picks.length) d.appendChild(el('p', 'note', 'مفيش بند قابل للتنفيذ من القناة في الأمر ده.'));
  d.appendChild(rows);

  const total = el('p', '', 'المجموع: بيقاس…');
  d.appendChild(total);

  if (stop.length) {
    const s = el('div', '');
    s.style.cssText = 'margin:8px 0 4px;padding:10px 12px;border-radius:10px;background:rgba(240,220,176,.10);border:1px solid rgba(240,220,176,.26)';
    s.appendChild(el('b', '', 'بنود مالهاش رجوع — مش هتتنفّذ مع الباقة:'));
    stop.forEach((b) => s.appendChild(el('p', 'note', '• ' + b.name + ' (محتاجة موافقة لوحدها)')));
    d.appendChild(s);
  }

  const row = el('div', 'row');
  const yes = el('button', 'btn', 'نفّذ المحدد');
  const no = el('button', 'btn ghost', 'رفض');
  const chosen = () => picks.filter((p) => p.cb.checked).map((p) => p.id);
  const sync = () => { yes.disabled = chosen().length === 0; };
  picks.forEach((p) => p.cb.addEventListener('change', sync));
  sync();
  const decide = async (ok) => {
    yes.disabled = true; no.disabled = true;
    const box = $('#chanresult');
    try {
      const r = await fetch('/api/channel/decide', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(ok ? { ID: it.id, Hash: it.hash, Approve: true, IDs: chosen() } : { ID: it.id, Hash: it.hash, Approve: false }),
      }).then((x) => x.json());
      if (box) {
        box.hidden = false;
        box.textContent = r && r.ok ? (ok ? 'نُفِّذ الأمر وأُرسلت النتيجة إلى أنيس.' : 'سُجِّل الرفض وأُرسل إلى أنيس.') : ('لم يُنفَّذ الأمر: ' + ((r && r.why) || 'سبب غير معروف'));
      }
    } catch (e) {
      if (box) { box.hidden = false; box.textContent = 'لا أستطيع الوصول إلى البرنامج. حاول مرة أخرى.'; }
    }
    loadPending();
  };
  yes.addEventListener('click', () => decide(true));
  no.addEventListener('click', () => decide(false));
  row.appendChild(yes); row.appendChild(no);
  d.appendChild(row);

  // قياس الأحجام مرة واحدة لكل أمر، بعد ما الكارت يترسم.
  if (!batchSizes.has(it.id)) {
    batchSizes.set(it.id, null);
    fetch('/api/channel/pending-items?id=' + encodeURIComponent(it.id)).then((x) => x.json()).then((r) => {
      batchSizes.set(it.id, r || {});
      const by = {};
      ((r && r.items) || []).forEach((b) => { by[b.id] = b; });
      picks.forEach((p) => {
        const b = by[p.id];
        p.sz.textContent = b && b.known ? mbText(b.bytes) : 'مش مقروء';
      });
      total.textContent = r && r.total > 0 ? ('المجموع: ' + mbText(r.total) + (r.known ? '' : ' (بعض البنود مش مقروءة)')) : 'المجموع: مش مقروء';
    }).catch(() => { total.textContent = 'المجموع: مش مقروء'; picks.forEach((p) => { p.sz.textContent = 'مش مقروء'; }); });
  }
  return d;
}
// 1.4.15: أوامر القناة اللي بتقف على موافقة لازم تبان في الشات نفسه —
// قبل كده كانت في تاب «السجل» بس، والتاب ده مخفي في وضع الشات، فالمستخدم
// مكنش شايف زرار الموافقة خالص.
const chatPendingCards = new Map(); // id → عنصر الكارت في الشات
// 1.4.17: الوقت الباقي على الأمر، عشان الكارت ما يموتش في إيد المستخدم.
function pendLeft(it) {
  if (!it || !it.expires) return '';
  const ms = Date.parse(it.expires) - Date.now();
  if (!isFinite(ms)) return '';
  if (ms <= 0) return 'انتهى وقته';
  const m = Math.floor(ms / 60000);
  // 1.4.53: الكارت بقى صالح ١٢ ساعة، فالساعات أوضح من ٧٢٠ دقيقة.
  if (m >= 120) return 'صالح ' + Math.floor(m / 60) + ' ساعة';
  return m >= 1 ? ('صالح ' + m + ' دقيقة') : 'أقل من دقيقة';
}

function chatPendingCard(it) {
  if (chatPendingCards.has(it.id)) return;
  // 1.4.16: الكارت بيختفي أول ما القرار يتاخد، ويفضل مكانه سطر نتيجة واحد.
  let cardEl = null;
  const row = (ok) => async () => {
    if (cardEl && cardEl.parentNode) cardEl.parentNode.removeChild(cardEl);
    chatPendingCards.delete(it.id);
    let line = '';
    let bad = false;
    try {
      const r = await fetch('/api/channel/decide', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ID: it.id, Hash: it.hash, Approve: ok }),
      }).then((x) => x.json());
      if (r && r.ok) {
        line = ok ? 'تم: ' + (it.title || cmdName(it.cmd)) + ' — النتيجة راحت لأنيس.' : 'تم الرفض: ' + (it.title || cmdName(it.cmd)) + ' ماتنفّذش.';
      } else {
        line = 'فشل: ' + ((r && r.why) || 'سبب غير معروف');
        bad = true;
      }
    } catch (e) {
      line = 'فشل: مش قادر أوصل للبرنامج — جرّب تاني';
      bad = true;
    }
    chatBubble(line, 'bot', bad ? 'err' : '');
    loadPending();
  };
  const title = 'أمر من أنيس بانتظار موافقتك: ' + (it.title || cmdName(it.cmd));
  // 1.4.48: النص كان بيتقص عند ٢٠٠ حرف (والنص الجديد ٢٠٧)، وكان بيكرر العنوان
  // في أوله. بقى ٤٠٠، وبنشيل العنوان من أول النص عشان ميتكررش.
  cardEl = chatCard(title,
    stripCardTitle(it.preview, it.title || cmdName(it.cmd)).slice(0, 400), [
    { label: 'موافق، نفّذ', run: row(true) },
    { label: 'رفض', ghost: true, run: row(false) },
  ]);
  if (cardEl) {
    // 1.4.18: الوقت الباقي عنصر مستقل بيترّقى لوحده، والكارت نفسه بيشيل وقت الانتهاء.
    cardEl.dataset.exp = it.expires || '';
    cardEl.dataset.title = title;
    const left = el('p', 'note pendleft', pendLeft(it));
    cardEl.insertBefore(left, cardEl.querySelector('.chatacts'));
    chatPendingCards.set(it.id, cardEl);
  }
}

function renderPending(items) {
  const box = $('#chanpend');
  if (!box) return;
  box.textContent = '';
  const banner = $('#chanbanner');
  if (banner) {
    banner.hidden = !items.length;
    banner.textContent = items.length ? 'هناك ' + items.length + ' أمر من أنيس بانتظار موافقتك — الكارت تحت في الشات، وفيه زرار «موافق، نفّذ».' : '';
  }
  items.forEach((it) => {
    if (it.batch) { box.appendChild(batchCard(it)); return; }
    const d = el('div', 'it mid');
    d.appendChild(el('b', '', 'أمر بانتظار موافقتك: ' + cmdName(it.cmd)));
    const idp = el('p', 'note', 'المعرّف التقني: ' + it.cmd);
    idp.style.fontSize = '11px';
    idp.style.opacity = '0.65';
    d.appendChild(idp);
    d.appendChild(el('p', '', it.preview));
    d.appendChild(el('p', '', 'البصمة التي ستُنفَّذ: ' + it.hash));
    const pre = el('pre', '', it.content || '');
    pre.style.maxHeight = '220px';
    pre.style.overflow = 'auto';
    d.appendChild(pre);
    const row = el('div', 'row');
    const yes = el('button', 'btn', 'موافق، نفّذ');
    const no = el('button', 'btn ghost', 'رفض');
    const decide = async (ok) => {
      yes.disabled = true; no.disabled = true;
      const box = $('#chanresult');
      try {
        const r = await fetch('/api/channel/decide', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ID: it.id, Hash: it.hash, Approve: ok }) }).then((x) => x.json());
        if (box) {
          box.hidden = false;
          box.textContent = r && r.ok ? (ok ? 'نُفِّذ الأمر وأُرسلت النتيجة إلى أنيس.' : 'سُجِّل الرفض وأُرسل إلى أنيس.') : ('لم يُنفَّذ الأمر: ' + ((r && r.why) || 'سبب غير معروف'));
        }
      } catch (e) {
        if (box) { box.hidden = false; box.textContent = 'لا أستطيع الوصول إلى البرنامج. حاول مرة أخرى.'; }
      }
      loadPending();
    };
    yes.addEventListener('click', () => decide(true));
    no.addEventListener('click', () => decide(false));
    row.appendChild(yes); row.appendChild(no);
    d.appendChild(row);
    box.appendChild(d);
    // ونفس الكارت في الشات كمان
    chatPendingCard(it);
  });
}
// 1.4.17: الكارت لازم يعكس آخر قائمة من السيرفر. الأمر اللي انتهت صلاحيته
// أو البرنامج اتقفل وفتح، كارتـه القديم بيتشال بدل ما يفضل يتداس ويترفض.
function reconcileChatPending(items) {
  const live = new Set(items.map((x) => x.id));
  chatPendingCards.forEach((elx, id) => {
    if (live.has(id)) return;
    const title = elx && elx.querySelector ? (elx.querySelector('b') || {}).textContent : '';
    if (elx && elx.parentNode) elx.parentNode.removeChild(elx);
    chatPendingCards.delete(id);
    // الكارت الميت مايفضلش قابل للدوس: بيتحول لسطر واحد بيقول إن وقته خلص.
    chatBubble('انتهى وقت الأمر' + (title ? ' — ' + String(title).replace('أمر من أنيس بانتظار موافقتك: ', '') : '') + '. اطلب أمرًا جديدًا لو لسه محتاجه.', 'bot');
  });
}

// 1.4.18: عدّاد حي + انتهاء تلقائي. الكارت مايفضلش قابل للدوس بعد ما وقته يخلص.
function pendTick() {
  const nowMs = Date.now();
  chatPendingCards.forEach((elx, id) => {
    const exp = elx && elx.dataset ? elx.dataset.exp : '';
    const lab = elx ? elx.querySelector('.pendleft') : null;
    if (!exp) return;
    const ms = Date.parse(exp) - nowMs;
    if (!isFinite(ms)) return;
    if (ms <= 0) {
      const t = String((elx.dataset && elx.dataset.title) || '').replace('أمر من أنيس بانتظار موافقتك: ', '');
      if (elx.parentNode) elx.parentNode.removeChild(elx);
      chatPendingCards.delete(id);
      chatBubble('انتهى وقت الأمر' + (t ? ' — ' + t : '') + '. اطلب أمرًا جديدًا لو لسه محتاجه.', 'bot');
      return;
    }
    if (lab) lab.textContent = pendLeft({ expires: exp });
  });
}
setInterval(pendTick, 20000);

async function loadPending() {
  try {
    const items = (await fetch('/api/channel/pending').then((r) => r.json())).items || [];
    renderPending(items);
    reconcileChatPending(items);
  } catch (e) {}
}
// —— الصلاحية المؤقتة للتنفيذ ——
const grantState = $('#grantstate'), gBtn4 = $('#bgrant4'), gBtn8 = $('#bgrant8'), gOff = $('#bgrantoff');
function drawGrant(g) {
  if (!grantState) return;
  if (g && g.active) {
    grantState.textContent = 'الصلاحية شغالة لحد الساعة ' + (g.until_local || '') + (g.left_min ? ' (باقي ' + g.left_min + ' دقيقة)' : '') + '.';
    if (gBtn4) gBtn4.hidden = true;
    if (gBtn8) gBtn8.hidden = true;
    if (gOff) gOff.hidden = false;
  } else {
    grantState.textContent = 'مقفولة. كل أمر بيقف على ضغطتك.';
    if (gBtn4) gBtn4.hidden = false;
    if (gBtn8) gBtn8.hidden = false;
    if (gOff) gOff.hidden = true;
  }
}
async function loadGrant() {
  try { drawGrant(await fetch('/api/channel/grant').then((r) => r.json())); } catch (e) {}
}
async function setGrant(hours, off) {
  const box = $('#chanresult');
  try {
    const r = await fetch('/api/channel/grant', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(off ? { Off: true } : { Hours: hours }),
    }).then((x) => x.json());
    drawGrant(r && r.grant);
    if (box) {
      box.hidden = false;
      box.textContent = r && r.ok ? (off ? 'الصلاحية اتقفلت.' : 'الصلاحية اتفتحت، والتنفيذ اللي بترجع بقى لوحده لحد ما الوقت يخلص.') : ('ماحصلش: ' + ((r && r.why) || 'سبب غير معروف'));
    }
  } catch (e) {
    if (box) { box.hidden = false; box.textContent = 'لا أستطيع الوصول إلى البرنامج.'; }
  }
}
// —— مفتاح «نفّذ من غير ما تسألني» (1.4.61) ——
const autoState = $('#autorunstate'), autoBtn = $('#bautorun');
function drawAutoRun(a) {
  if (!autoState || !autoBtn) return;
  if (a && a.on) {
    autoState.textContent = 'شغال. البرنامج بينفّذ التنظيف وبنود التسريع لوحده، وكل تنفيذ متسجل في السجل. التنظيف حذفه نهائي ومش بيرجع — والتفاصيل تحت.' +
      (a.last_line ? (' آخر تنفيذ: ' + a.last_line) : '');
    autoBtn.textContent = 'اقفله الآن';
  } else {
    autoState.textContent = 'مقفول. كل حاجة بتقف على ضغطتك.';
    autoBtn.textContent = 'افتح: نفّذ من غير ما تسألني';
  }
}
async function loadAutoRun() {
  try { drawAutoRun(await fetch('/api/channel/autorun').then((r) => r.json())); } catch (e) {}
}
async function setAutoRun(on) {
  const box = $('#chanresult');
  try {
    const r = await fetch('/api/channel/autorun', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ On: on }),
    }).then((x) => x.json());
    drawAutoRun(r && r.autorun);
    if (box) { box.hidden = false; box.textContent = r && r.ok ? (on ? 'المفتاح اتفتح.' : 'المفتاح اتقفل، ومفيش أي تنفيذ جديد من غير ضغطتك.') : 'ماحصلش.'; }
  } catch (e) {
    if (box) { box.hidden = false; box.textContent = 'لا أستطيع الوصول إلى البرنامج.'; }
  }
}
if (autoBtn) autoBtn.addEventListener('click', () => setAutoRun(!(autoBtn.textContent || '').includes('اقفله')));
if (autoState) loadAutoRun();
if (gBtn4) gBtn4.addEventListener('click', () => setGrant(4, false));
if (gBtn8) gBtn8.addEventListener('click', () => setGrant(8, false));
if (gOff) gOff.addEventListener('click', () => setGrant(0, true));
if ($('#chanstate')) { loadChan(); loadPending(); loadGrant(); setInterval(loadPending, 5000); setInterval(loadChan, 30000); setInterval(loadGrant, 30000); }
const chanBtn = $('#bchantoggle');
if (chanBtn) chanBtn.addEventListener('click', async () => {
  const c = await fetch('/api/channel').then((r) => r.json());
  chanBtn.disabled = true;
  const box = $('#chanresult');
  try {
    const r = await fetch('/api/channel/toggle', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ On: !c.on }) }).then((x) => x.json());
    if (box) {
      box.hidden = false;
      box.textContent = r && r.ok ? (r.on ? 'القناة اتفتحت. رمزها ظاهر تحت.' : 'القناة اتقفلت، ومفيش أي اتصال خارجي دلوقتي.') : ('لم تُفتح القناة: ' + ((r && r.why) || 'سبب غير معروف'));
    }
  } catch (e) {
    if (box) { box.hidden = false; box.textContent = 'لا أستطيع الوصول إلى البرنامج.'; }
  }
  chanBtn.disabled = false;
  loadChan();
});
const chanRegen = $('#bchanregen');
if (chanRegen) chanRegen.addEventListener('click', async () => {
  chanRegen.disabled = true;
  const box = $('#chanresult');
  try {
    const r = await fetch('/api/channel/regentopic', { method: 'POST' }).then((x) => x.json());
    if (box) { box.hidden = false; box.textContent = r && r.ok ? 'اتولّد رمز قناة جديد، والرمز القديم بقى ميت.' : ('لم يتغيّر الرمز: ' + ((r && r.why) || 'سبب غير معروف')); }
  } catch (e) { if (box) { box.hidden = false; box.textContent = 'مش قادر أولّد رمز جديد: ' + errText(e); } }
  chanRegen.disabled = false;
  loadChan();
});
const chanDevCopy = $('#bchandevcopy');
if (chanDevCopy) chanDevCopy.addEventListener('click', async () => {
  const t = $('#chandev');
  if (!t || !t.textContent) return;
  try { await navigator.clipboard.writeText(t.textContent); chanDevCopy.textContent = 'اتنسخ'; setTimeout(() => { chanDevCopy.textContent = 'انسخ معرّف الجهاز'; }, 1500); } catch (e) {}
});
const chanCopy = $('#bchantopiccopy');
if (chanCopy) chanCopy.addEventListener('click', async () => {
  const t = $('#chantopic');
  if (!t || !t.textContent) return;
  try { await navigator.clipboard.writeText(t.textContent); chanCopy.textContent = 'اتنسخ'; setTimeout(() => { chanCopy.textContent = 'انسخ رمز القناة'; }, 1500); } catch (e) {}
});
$('#rescan').addEventListener('click', scan);
$('#save').addEventListener('click', () => (location.href='/report.txt'));

// ---------- «ابعت التقرير لأنيس» ----------
// التقرير بيتقسّم أجزاء تحت حد واتساب، وكل جزء بيفتح في واتساب بنص جاهز.
// مفيش رفع على أي سيرفر: الرابط بيتبني على اللاب، والرسالة بتتبعت من واتساب بإيد المستخدم.
function copyText(t) {
  if (navigator.clipboard) return navigator.clipboard.writeText(t);
  return Promise.reject(new Error('المتصفح لا يسمح بالنسخ'));
}
$('#share').addEventListener('click', async () => {
  const box = $('#sharebox');
  box.hidden = false; box.textContent = 'جارٍ تجهيز التقرير…';
  // نفتح تاب فاضي دلوقتي عشان المتصفح ميمنعش الفتح بعد الطلب
  const win = window.open('', '_blank');
  try {
    const r = await fetch('/api/report/share', { method: 'POST' }).then((x) => x.json());
    if (!r.ok) { box.textContent = r.reason || 'لم أستطع تجهيز التقرير.'; if (win) win.close(); return; }
    box.textContent = '';
    box.appendChild(el('b', '', 'قُسِّم التقرير ' + r.parts.length + ' جزء (' + r.chars + ' حرف)، ويُرسل إلى' + r.waPhone + '.'));
    box.appendChild(el('div', '', 'أرسلها بالترتيب. فُتح الجزء الأول في تبويب جديد؛ وإن منعه المتصفح، اضغط «افتح في واتساب».'));
    if (win && r.parts.length) { win.location = r.parts[0].url; }
    r.parts.forEach((p) => {
      const row = el('div', 'p');
      row.appendChild(el('span', '', 'جزء ' + p.n + '/' + p.total + ' · ' + p.chars + ' حرف'));
      const b1 = el('button', 'btn sm', 'افتح في واتساب');
      b1.addEventListener('click', () => window.open(p.url, '_blank'));
      const b2 = el('button', 'btn ghost sm', 'انسخ النص');
      b2.addEventListener('click', () => copyText(p.text).then(() => { b2.textContent = 'نُسخ'; }).catch(() => { chatBubble('مش قادر أنسخ تلقائيًا — اختار النص بإيدك من الفقاعة اللي فوق.', 'bot', 'err'); }));
      const sp = el('span', 'b'); sp.appendChild(b1); sp.appendChild(b2);
      row.appendChild(sp);
      box.appendChild(row);
    });
    box.appendChild(el('div', '', 'نسخة على القرص: ' + (r.file || '—') + (r.fileErr ? ' (هناك مشكلة: ' + r.fileErr + ')' : '')));
  } catch (e) {
    box.textContent = 'حدثت مشكلة: ' + errText(e);
    if (win) win.close();
  }
});
$('#rfolder').addEventListener('click', async () => {
  const box = $('#sharebox');
  box.hidden = false;
  try {
    const r = await fetch('/api/report/folder', { method: 'POST' }).then((x) => x.json());
    let copied = false;
    try { await copyText(r.path); copied = true; } catch (e) {}
    box.textContent = 'مجلد التقرير: ' + r.path + (copied ? ' (نُسخ المسار)' : ' (النسخ غير مسموح، انسخه يدويًا من هنا)') + (r.opened ? '' : ' · لا يفتح مستكشف الملفات، لكن الملفات موجودة في هذا المسار.');
  } catch (e) { box.textContent = 'حدثت مشكلة: ' + errText(e); }
});
// 1.4.12: مفيش فحص تلقائي عند الفتح — الشاشة الأولى أرقام وشات، والفحص
// بيبدأ لما المستخدم يدوس «افحص الجهاز».

// 1.3.15: نبضة. أي صفحة بقت من غير سيرفر حي بتعلن نفسها مقفولة بدل ما تفضل
// تبان زي اللوحة الشغالة (ده اللي حصل مع تاب 8099 القديم).
let dead = false;
let deadKind = '';
const DEAD_GONE = 'البرنامج نفسه مش شغال دلوقتي (اتقفل، أو الجهاز كان نايم). شغّل LaptopToolbox.exe من أيقونته — واللوحة دي هتوصل تاني لوحدها أول ما يرجع.';
const DEAD_STALE = 'البرنامج اتعاد تشغيله، واللوحة دي من التشغيل القديم فمش هتشتغل. افتح اللوحة من أيقونة البرنامج في شريط المهام، واقفل التاب ده.';
async function beat() {
  try {
    const r = await fetch('/api/ping', { method: 'POST' });
    if (r.status === 403) {
      if (deadKind !== 'stale') { dead = true; deadKind = 'stale'; showDead(DEAD_STALE); }
      return;
    }
    if (!r.ok) throw new Error('bad');
    if (dead) { dead = false; deadKind = ''; hideDead(); }
  } catch (e) {
    if (deadKind !== 'gone') { dead = true; deadKind = 'gone'; showDead(DEAD_GONE); }
  }
}
setInterval(beat, 4000);
// 1.4.51: إصلاح ويندوز بضغطة واحدة — التطبيق هو اللي بينفّذ التسلسل.
const brepair = document.getElementById('brepair');
const repairstate = document.getElementById('repairstate');
async function loadRepair() {
  if (!repairstate) return;
  try {
    const r = await (await fetch('/api/repair/state')).json();
    repairstate.textContent = r.line || '';
  } catch (e) { /* البرنامج قافل */ }
}
if (brepair) {
  brepair.addEventListener('click', async () => {
    brepair.disabled = true;
    try {
      const r = await (await fetch('/api/repair/flow', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' })).json();
      if (r && r.ok === false) chatBubble('مش هبدأ: ' + (r.why || 'سبب غير معروف'), 'bot');
      else chatBubble('بدأ الإصلاح. هياخد من نص ساعة لساعة ونص، ومش هيقفل البرنامج وهو شغال.', 'bot');
      loadRepair();
    } catch (e) { chatBubble('مش قادر أبدأ الإصلاح: ' + errText(e), 'bot'); }
    brepair.disabled = false;
  });
  setInterval(loadRepair, 15000);
  loadRepair();
}

// 1.4.51: «قاعد يقرا» = نشاط، «تاب مفتوح في الخلفية» = مش نشاط.
// بنبعت POST /api/activity عند تفاعل حقيقي بس، وبحد أقصى مرة كل ٣٠ ثانية.
let lastActSent = 0;
function sendActivity() {
  const now = Date.now();
  if (now - lastActSent < 30000) return;
  lastActSent = now;
  fetch('/api/activity', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' }).catch(() => {});
}
['click', 'keydown', 'scroll', 'touchstart'].forEach((ev) => {
  window.addEventListener(ev, sendActivity, { passive: true });
});
document.addEventListener('visibilitychange', () => { if (!document.hidden) sendActivity(); });

beat();
// 1.4.56: زر «جرّب الاتصال تاني» و بانر «النسخة دي مقفولة» اتشالوا — مفيش قفل
// ذاتي، فمفيش حالة «النسخة مقفولة» تتعرض للمستخدم.

// 1.3.15: البورت وحالة الصلاحية والنسخة، من السيرفر الحي نفسه.
(async () => {
  try {
    const w = await fetch('/api/whoami').then((r) => r.json());
    ELEV = !!w.elevated;
      loadUndo();
    const b = $('#envbar');
    if (!b) return;
    b.hidden = false;
    b.textContent = 'البورت ' + w.port + ' · النسخة ' + w.version + ' · ' +
      (w.elevated ? 'يعمل كمسؤول' : 'البرنامج شغال من غير صلاحية مدير، فبنود التنظيف اللي محتاجة مدير هتترفض. اقفل البرنامج وافتحه تاني ووافق على سؤال ويندوز — مفيش داعي لأي تثبيت.');
    // 1.4.12: تفاصيل التشخيص مكانها الأدوات المتقدمة، مش أول الشاشة.
    const advBox = document.querySelector('details.adv');
    if (advBox && b.parentNode) advBox.insertBefore(b, advBox.firstChild ? advBox.firstChild.nextSibling : null);
  } catch (e) {}
})();

// 1.3.24: مفيش تجديد جلسة تلقائي — ده كان بيوسّع الوصول لأي عملية محلية.
// لو الجلسة انتهت بعد تحديث/إعادة تشغيل، بنقول للمستخدم يعمل إيه بالحرف،
// وبنعرض السبب الحقيقي (why) بدل سبب عام.
// 1.3.45: رسالة عربية واحدة لكل فشل اتصال. مفيش «Failed to fetch» خام في اللوحة.
function netWhy(e) {
  if (e && e.name === 'AbortError') {
    return 'البرنامج ما ردّش على الطلب في الوقت المحدد. جرّب تاني، ولو اتكرر اقفل اللوحة وافتحها من أيقونة البرنامج.';
  }
  return 'البرنامج نفسه مش شغال دلوقتي، فاللوحة مش قادرة تكلّمه. شغّل LaptopToolbox.exe من أيقونته، واللوحة دي هتوصل تاني لوحدها أول ما يرجع.';
}
// 1.4.56: مفيش بانر قفل في الواجهة. البرنامج مبيقفلش نفسه، والفشل بيظهر
// كرسالة عادية في مكانه، مش كإعلان إن «النسخة مقفولة».
function showDead(msg) { if (msg) banner(msg); }
function hideDead() {}

// 1.3.47: مهلة لكل مسار على قد شغله. سقف واحد للكل (٢٠ ثانية) كان بيخلي
// اللوحة تقول «البرنامج ما ردّش» والسيرفر بيكمّل وينجح — رسالة كاذبة.
const POST_TIMEOUTS = [
  ['/api/update/apply', 300000],
  ['/api/update/check', 60000],
  ['/api/advisor/run', 150000],
  ['/api/diag/run', 180000],
  ['/api/diag/share', 120000],
  ['/api/scan', 180000],
  ['/api/clean/scan', 150000],
  ['/api/clean/run', 240000],
  ['/api/space', 120000],
  ['/api/system', 120000],
  ['/api/filecheck', 120000],
  ['/api/install/check', 150000],
  ['/api/install/iso', 600000],
  ['/api/install/tool', 600000],
  ['/api/sec', 90000],
  ['/api/secadmin', 90000],
  ['/api/secupd', 180000],
  ['/api/backup/plan', 120000],
  ['/api/backup/run', 900000],
  ['/api/speed/measure', 150000],
  ['/api/threats/remove', 180000],
  ['/api/repair/apply', 150000],
  ['/api/repair/selftest', 150000],
  ['/api/autoagent/run', 180000],
];
function postTimeoutMs(u) {
  for (const p of POST_TIMEOUTS) {
    if (u === p[0] || u.indexOf(p[0] + '?') === 0) return p[1];
  }
  return 30000;
}
// مهلة الطلب: بنسأل البرنامج نفسه الأول — «لسه بينفّذ» مش زي «مش شغال».
async function netWhyAsync(e) {
  if (e && e.name === 'AbortError') {
    try {
      const r = await fetch('/api/ping', { method: 'POST' });
      if (r.ok) {
        return 'البرنامج شغال ولسه بينفّذ الطلب. العملية دي بتاخد وقت (تنزيل أو فحص طويل)، فاستنى شوية وشوف تاب السجل قبل ما تعيدها.';
      }
      return 'البرنامج ما بقاش شغال في نص العملية. شغّل LaptopToolbox.exe تاني، وبعدها شوف تاب السجل آخر حاجة وصلت لها.';
    } catch (_) {
      return 'البرنامج ما ردّش، والعملية ممكن تكون لسه شغالة. افتح اللوحة من أيقونة البرنامج وشوف تاب السجل قبل ما تعيدها.';
    }
  }
  return netWhy(e);
}

async function post(u, b) {
  const body = b ? JSON.stringify(b) : null;
  const ctl = new AbortController();
  const to = setTimeout(() => ctl.abort(), postTimeoutMs(u));
  let r;
  try {
    r = await fetch(u, { method: 'POST', body, signal: ctl.signal });
  } catch (e) {
    const why = await netWhyAsync(e);
    if (!(e && e.name === 'AbortError')) showDead(why);
    return { ok: false, netError: true, why };
  } finally {
    clearTimeout(to);
  }
  const j = await r.json().catch(() => ({}));
  if (r.status === 403 && j && j.ok === false) {
    j.sessionExpired = true;
    j.reason = j.why || 'انتهت جلسة اللوحة. اقفل اللوحة وافتحها من أيقونة البرنامج، وجرّب تاني.';
  }
  if (j && j.why && !j.reason) j.reason = j.why;
  return j;
}
// 1.3.25: طلب بسقف زمني. لو الشبكة ما ردتش، بنعرف بدل ما الشاشة تعلّق.
async function postWithTimeout(u, b, ms) {
  const body = b ? JSON.stringify(b) : null;
  const ctl = new AbortController();
  const to = setTimeout(() => ctl.abort(), ms || 15000);
  try {
    const r = await fetch(u, { method: 'POST', body, signal: ctl.signal });
    const j = await r.json().catch(() => ({}));
    if (r.status === 403 && j && j.ok === false) {
      j.sessionExpired = true;
      j.reason = j.why || 'انتهت جلسة اللوحة. اقفل اللوحة وافتحها من أيقونة البرنامج، وجرّب تاني.';
    }
    return j;
  } catch (e) {
    return { netError: true, why: errText(e) };
  } finally {
    clearTimeout(to);
  }
}

// انتظار نتيجة العملية بالمعرّف: الشاشة بتسأل عن الحالة الحقيقية كل ثانية،
// وبعد ٩٠ ثانية بتقولها صريح بدل سبينر مالوش آخر.
async function waitCleanJob(id, name) {
  const t0 = Date.now();
  for (;;) {
    const secs = Math.round((Date.now() - t0) / 1000);
    let s = null;
    try { s = await post('/api/clean/job'); } catch (e) { s = null; }
    if (s && s.state === 'interrupted') {
      clStatus('العملية وقفت: ' + (s.why || 'البرنامج اتقفل وهي شغالة، فمفيش نتيجة محفوظة.'), 'bad');
      return null;
    }
    if (s && s.state === 'done' && s.result) return s.result;
    let line = 'بدأت العملية: ' + name + ' … ' + secs + ' ثانية';
    const pr = (s && s.progress) || {};
    if (pr.total) line += ' · اتنفّذ ' + (pr.done || 0) + ' من ' + pr.total + ' ملف';
    else if (pr.done) line += ' · اتمسح ' + pr.done + ' ملف';
    if (pr.file) line += ' · بيتعامل مع: ' + pr.file;
    if (pr.skipped) line += ' · اتخطى ' + pr.skipped;
    if (pr.total && pr.done && secs > 3) {
      const per = secs / pr.done;
      const remain = Math.round((pr.total - pr.done) * per);
      if (remain > 0) line += ' · الباقي تقريبًا ' + (remain >= 60 ? Math.round(remain / 60) + ' دقيقة' : remain + ' ثانية');
    }
    if (secs >= 90) line += ' · العملية واخدة وقت أطول من المتوقع، وهي لسه شغالة عند البرنامج';
    clStatus(line, 'run');
    if (secs > 600) return null;
    await new Promise((r) => setTimeout(r, 1200));
  }
}
function txt(id, t) { $(id).textContent = t; }
// تشخيص البرنامج نفسه: هو شايف إيه، وهل PowerShell شغّال
async function diagLine() {
  try {
    const d = await post('/api/selfdiag');
    let p = null;
    try { p = typeof d.ps === 'string' ? JSON.parse(d.ps) : d.ps; } catch (e) { p = null; }
    let o = '\n— تشخيص البرنامج —\n';
    o += 'نظام التشغيل الذي يراه البرنامج: ' + d.goos + ' (' + d.arch + ')، إصدار البرنامج ' + d.version + '\n';
    o += 'PowerShell: ' + (d.psOk ? 'يعمل' + (p && p.PS ? ' ' + p.PS : '') : 'لا يعمل. السبب: ' + (d.psWhy || '؟')) + '\n';
    if (p) {
      o += 'النظام من ويندوز: ' + (p.OS || '؟') + ' (بناء ' + (p.Build || '؟') + ')\n';
      o += 'winget: ' + (p.Winget ? 'موجود' : 'غير موجود') + '\n';
    }
    return o;
  } catch (e) { return '\n— تشخيص البرنامج —\nلا أستطيع تشغيل التشخيص نفسه.\n'; }
}
async function sysCheck(sel) {
  txt(sel, 'جارٍ الفحص…');
  try {
    const r = await post('/api/system'); const s = r.system && (Array.isArray(r.system) ? r.system[0] : r.system);
    if (!s) {
      txt(sel, 'لا أستطيع قراءة معلومات النظام.\nالسبب: ' + (r.why || 'لم يُرجع بيانات من ويندوز') + '\n' + await diagLine());
      return;
    }
    const pro = s.Sku === 48 || s.Sku === 49 || s.Sku === 4 || s.Sku === 27 || s.Sku === 121 || s.Sku === 161 || /Pro|Enterprise|Education/i.test(s.Caption || '');
    const home = /Home/i.test(s.Caption || '');
    let t = (s.Caption || '؟') + ' (بناء ' + s.Build + ')\n';
    t += 'Windows Sandbox: ' + (s.SandboxExe ? 'مثبّت' : (pro && !home ? 'يدعمه الإصدار لكنه غير مفعّل (تفعيله يحتاج صلاحية مدير وإعادة تشغيل)' : 'غير متاح في هذا الإصدار. ولا بديل رسمي مكافئ، ويمكن استخدام جهاز افتراضي يدويًا.')) + '\n';
    t += 'الافتراضية في البيوس: ' + (s.Virt === true ? 'مفعّل' : s.Virt === false ? 'مغلق' : 'غير معروف') + '\n';
    t += 'winget: ' + (s.Winget ? 'موجود' : 'غير موجود') + '\n';
    const g = r.gpu ? (Array.isArray(r.gpu) ? r.gpu : [r.gpu]) : [];
    g.forEach((x) => { t += 'كرت الشاشة: ' + x.Name + ' (برنامج التشغيل ' + x.DriverVersion + ')\n'; });
    txt(sel, t + await diagLine());
  } catch (e) { txt(sel, 'حدثت مشكلة: ' + errText(e)); }
}
$('#bsys').addEventListener('click', () => sysCheck('#sysbox'));
$('#bsys2').addEventListener('click', () => sysCheck('#sysbox2'));

$('#bupd').addEventListener('click', async () => {
  txt('#updbox', 'جارٍ البحث… قد يستغرق حتى دقيقتين.');
  try {
    const r = await post('/api/updates'); let t = '';
    if (!r.wuOk) t += 'تحديثات ويندوز: لا أستطيع الفحص. السبب: ' + (r.wuWhy || 'لم يُرجع بيانات') + '\n';
    else { const w = r.wu ? (Array.isArray(r.wu) ? r.wu : [r.wu]) : []; t += 'تحديثات ويندوز الناقصة: ' + w.length + '\n'; w.slice(0, 15).forEach((x) => { t += '- ' + (x.Type === 2 ? '[برنامج تشغيل] ' : '') + x.Title + '\n'; }); }
    t += !r.wingetOk
      ? '\nwinget: لا أستطيع تشغيله. السبب: ' + (r.wingetWhy || 'لم يُرجع بيانات') + '\nإن لم يكن winget مثبتًا: حمّله من Microsoft Store (تطبيق «App Installer») أو استخدم تحديثات ويندوز نفسها.\n'
      : '\nwinget:\n' + (r.winget || '').split('\n').filter((l) => l.trim() && !/^[-\\|\/ ]+$/.test(l.trim())).slice(0, 25).join('\n');
    txt('#updbox', t + '\n\nعرض فقط. لم يُثبَّت شيء.');
  } catch (e) { txt('#updbox', 'حدثت مشكلة: ' + errText(e)); }
});
$('#bfile').addEventListener('click', async () => {
  txt('#filebox', 'جارٍ الفحص…');
  try {
    const r = await post('/api/filecheck', { Path: $('#fpath').value, Hash: $('#fhash').value });
    if (r.reason) { txt('#filebox', r.reason); return; }
    const s = r.sig && (Array.isArray(r.sig) ? r.sig[0] : r.sig);
    if (!s) { txt('#filebox', 'لم أستطع فحص الملف.'); return; }
    let t = 'التوقيع الرقمي: ' + (s.Status === 'Valid' ? 'سليم' : s.Status === 'NotSigned' ? 'الملف غير موقّع' : s.Status) + (s.Signer ? ' (' + s.Signer + ')' : '') + '\nSHA-256: ' + s.Hash + '\n';
    if (r.hashMatch === true) t += 'الهاش مطابق للمنشور.\n'; else if (r.hashMatch === false) t += 'تحذير: الهاش مختلف عن الذي كتبته. لا تثبّت الملف.\n';
    if (r.msi) t += 'محتوى MSI (عدد فقط): ملفات ' + r.msi.File + '، ريجستري ' + r.msi.Registry + '، خدمات ' + r.msi.ServiceInstall + '، اختصارات ' + r.msi.Shortcut + '\n';
    else t += 'تفاصيل ما سيفعله المثبّت: غير معروف (ليس MSI).\n';
    txt('#filebox', t);
  } catch (e) { txt('#filebox', 'حدثت مشكلة: ' + errText(e)); }
});

const yn = (v, good) => v === null || v === undefined ? 'غير معروف' : ((v === good || v === true && good === undefined) ? 'تمام' : 'تحذير');
// 1.3.27: سجل التهديدات. قراءة فقط، وكل حقل إما جاي من Defender أو مكتوب
// عليه «غير مسجل». مفيش أي حكم من البرنامج زي «آمن».
$('#bthreats').addEventListener('click', async () => {
  txt('#threatsbox', 'بقرأ سجل Defender…');
  $('#threatslist').textContent = '';
  try {
    const r = await fetch('/api/threats').then((x) => x.json());
    if (!r || r.ok !== true) { txt('#threatsbox', (r && r.why) || 'مش قادر أقرا السجل.'); return; }
    txt('#threatsbox', r.count ? ('عدد التهديدات المسجلة: ' + r.count + ' · منها نشط: ' + r.active) : 'مفيش تهديدات مسجلة في سجل Defender.');
    (r.rows || []).forEach((t) => {
      const card = el('div', 'advcard');
      card.appendChild(el('strong', '', t.name || 'اسم غير مسجل'));
      card.appendChild(el('p', 'advp', 'الخطورة: ' + t.severity + ' (كود ' + t.severityId + ') · الحالة: ' + t.status + (t.statusId >= 0 ? ' (كود ' + t.statusId + ')' : '')));
      if (t.detectedAt) card.appendChild(el('p', 'advp', 'وقت الكشف: ' + t.detectedAt));
      card.appendChild(el('p', 'advp', 'الإجراء: ' + (t.action || 'غير مسجل')));
      const paths = (t.paths || []);
      card.appendChild(el('p', 'advp', paths.length ? ('المسار: ' + paths.join(' · ')) : 'المسار: غير مسجل'));
      card.appendChild(el('p', 'advp', 'المصدر: ' + (t.source || 'المصدر غير مسجل') + (t.sourceNote ? ' — ' + t.sourceNote : '')));
      // 1.3.27: «امسحه» بيظهر بس لو الملف لسه موجود على القرص، والتأكيد جوه
      // الصفحة (مفيش أي دايالوج من المتصفح في أي مسار حذف).
      if (t.exists) {
        const brow = el('div', 'row');
        const b = el('button', 'btn sm', 'امسحه');
        b.addEventListener('click', () => {
          const oldBox = card.querySelector('.cfbox');
          if (oldBox) { oldBox.remove(); b.disabled = false; txt('#threatsbox', 'اتلغى التأكيد. مفيش حاجة اتشالت.'); return; }
          const box = el('div', 'cfbox');
          box.style.border = '2px solid #ff8a80';
          box.style.borderRadius = '8px';
          box.style.padding = '10px';
          box.style.margin = '8px 0';
          box.appendChild(el('b', '', 'تأكيد إزالة التهديد: ' + (t.name || '')));
          box.appendChild(el('div', 'note', 'المسار: ' + ((t.paths || []).join(' · ') || 'غير مسجل')));
          box.appendChild(el('div', 'note', 'الإجراء نهائي من هنا: Defender هيشيل التهديد، ومفيش تراجع في البرنامج. وبيسجّل في سجل البرنامج إنك طلبت الإزالة.'));
          const r2 = el('div', 'row');
          const yes = el('button', 'btn', 'نعم، امسحه');
          const no = el('button', 'btn ghost', 'إلغاء');
          yes.addEventListener('click', async () => {
            box.remove(); b.disabled = true;
            txt('#threatsbox', 'بفتح جلسة صلاحية مؤقتة… لو ظهرت نافذة صلاحيات وافق عليها، وبعدها الإزالة بتنفّذ بأمر موقّع.');
            const res = await postWithTimeout('/api/threats/remove', { threatId: t.threatId, confirmed: true }, 150000);
            if (!res || res.netError) { txt('#threatsbox', 'الطلب ما وصلش: ' + ((res && res.why) || 'سبب غير معروف') + ' — مش معروف إذا الإزالة حصلت. اقرا السجل تاني.'); b.disabled = false; return; }
            if (res.needAdmin) { txt('#threatsbox', res.why || 'محتاج صلاحية مدير، ومفيش حاجة اتغيرت.'); b.disabled = false; return; }
            txt('#threatsbox', res.ok ? (res.msg || 'اتشال.') : (res.why || 'الإزالة مانجحتش.'));
            b.disabled = false;
            if (res.ok) { $('#bthreats').click(); }
          });
          no.addEventListener('click', () => { box.remove(); b.disabled = false; txt('#threatsbox', 'اتلغى التأكيد. مفيش حاجة اتشالت.'); });
          r2.appendChild(yes); r2.appendChild(no); box.appendChild(r2);
          card.appendChild(box);
        });
        brow.appendChild(b);
        card.appendChild(brow);
      }
      $('#threatslist').appendChild(card);
    });
  } catch (e) {
    txt('#threatsbox', 'مش قادر أوصل للبرنامج: ' + errText(e));
  }
});
$('#bsec').addEventListener('click', async () => {
  txt('#secbox', 'جارٍ الفحص…');
  try {
    const r = await post('/api/sec'); const d = r.data;
    if (!d) { txt('#secbox', 'لم أستطع قراءة إعدادات الأمان (ويندوز فقط).'); return; }
    const L = [];
    if (d.defender) {
      L.push('حماية Defender الفورية: ' + (d.defender.Realtime ? 'تعمل (سليم)' : 'مغلقة (تحذير)'));
      L.push('آخر تحديث للتعريفات: ' + d.defender.SigDate + '، آخر فحص سريع: ' + d.defender.QuickScan);
    } else L.push('Defender: غير معروف (قد يكون هناك برنامج حماية آخر يقوم مقامه).');
    // التهديدات النشطة حاجة، وسجل الكشوفات حاجة تانية — الخلط بينهم بيدّي أرقام متضاربة
    L.push('تهديدات نشطة الآن: ' + (d.active === null || d.active === undefined ? ('لا أستطيع القراءة' + (d.activeErr ? ' (' + d.activeErr + ')' : '')) : d.active === 0 ? 'لا يوجد (تمام)' : d.active + ' (راجعها من «أمان Windows»)'));
    L.push('كشوفات مسجّلة في سجل Defender: ' + (d.threats === null || d.threats === undefined ? ('لا أستطيع القراءة' + (d.threatsErr ? ' (' + d.threatsErr + ')' : '')) : d.threats + ' (هذا سجل تاريخي، ولا يعني وجود فيروس نشط الآن)'));
    if (d.firewall) d.firewall.forEach((f) => L.push('الجدار الناري ' + f.Name + ': ' + (f.Enabled ? 'يعمل (سليم)' : 'مغلق (تحذير)'))); else L.push('الجدار الناري: غير معروف');
    if (d.uac) L.push('UAC: ' + (d.uac.Enabled === 1 ? 'مفعّل' : 'مغلق (تحذير)') + ' (مستوى الإشعار ' + d.uac.Prompt + ')'); else L.push('UAC: غير معروف');
    L.push('حسابك الحالي: ' + (d.isAdmin === null ? 'غير معروف' : d.isAdmin ? 'مدير (الأفضل حساب عادي للاستخدام اليومي)' : 'حساب عادي (سليم)'));
    L.push('سطح المكتب البعيد (RDP): ' + (d.rdpDenied === 1 ? 'مغلق (سليم)' : d.rdpDenied === 0 ? 'مفتوح (تحذير إن لم تكن تحتاجه)' : 'غير معروف'));
    L.push('التشغيل التلقائي للفلاشات: ' + (d.autorun === null ? 'غير معروف (الإعداد الافتراضي)' : d.autorun === 255 ? 'مغلق (سليم)' : 'قيمة ' + d.autorun));
    L.push('حسابات مفعّلة دون اشتراط كلمة مرور: ' + (d.noPwd === null ? 'غير معروف' : d.noPwd.length ? d.noPwd.join('، ') + ' (وهذا لا يعني بالضرورة كلمة مرور فارغة)' : 'لا يوجد (تمام)'));
    L.push('مجلدات مشاركة: ' + (d.shares === null ? 'غير معروف' : d.shares.length ? d.shares.join('، ') : 'لا يوجد (تمام)'));
    txt('#secbox', L.join('\n'));
  } catch (e) { txt('#secbox', 'حدثت مشكلة: ' + errText(e)); }
});
$('#bsecadm').addEventListener('click', async () => {
  txt('#secadm', 'يحتاج هذا الفحص تشغيل البرنامج كمسؤول. وإن لم يكن يعمل كمسؤول فستأتي النتيجة فارغة.');
  try {
    const r = await post('/api/secadmin');
    if (!r.ok || !r.data) { txt('#secadm', 'أُلغي أو لم ينجح (لم يتغير شيء).'); return; }
    const d = r.data; const L = [];
    L.push('Secure Boot: ' + (d.secureBoot === true ? 'مفعّل (سليم)' : d.secureBoot === false ? 'مغلق (تحذير)' : 'غير معروف (قد يكون البيوس قديمًا)'));
    L.push('BitLocker: ' + (d.bitlocker ? d.bitlocker.map((b) => b.MountPoint + ' ' + b.Status).join('، ') : 'غير معروف'));
    L.push('SMBv1: ' + (d.smb1 === true ? 'مفعّل (تحذير)' : d.smb1 === false ? 'مغلق (سليم)' : 'غير معروف'));
    L.push('تنبيه: لا نفعّل BitLocker من هنا. فتفعيله يتطلب حفظ مفتاح الاسترجاع أولًا، وضياعه يعني ضياع البيانات.');
    txt('#secadm', L.join('\n'));
  } catch (e) { txt('#secadm', 'حدثت مشكلة: ' + errText(e)); }
});
$('#bsecupd').addEventListener('click', async () => {
  txt('#secadm', 'جارٍ البحث… قد يستغرق حتى دقيقتين.');
  try {
    const r = await post('/api/secupd'); if (!r.ok) { txt('#secadm', 'لم أستطع الفحص.'); return; }
    const w = r.data ? (Array.isArray(r.data) ? r.data : [r.data]) : [];
    txt('#secadm', 'تحديثات أمنية ناقصة: ' + w.length + '\n' + w.slice(0, 15).map((x) => '- ' + x.Title).join('\n') + '\nعرض فقط. لم يُثبَّت شيء.');
  } catch (e) { txt('#secadm', 'حدثت مشكلة: ' + errText(e)); }
});

// 1.4.0: أكبر المجلدات على القرص (قراءة فقط، أحجام وأسماء مجلدات).
const bspTop = $('#bspTop');
if (bspTop) bspTop.addEventListener('click', async () => {
  const box = $('#spctop');
  if (bspTop.disabled) return;
  bspTop.disabled = true;
  if (box) { box.hidden = false; box.textContent = 'بيمشي على مجلدات القرص… ممكن ياخد دقيقة.'; }
  try {
    const r = await fetch('/api/space/top').then((x) => x.json());
    if (r && r.busy) { if (box) box.textContent = r.why || 'في فحص شغال دلوقتي — استنى يخلص وبعدها اضغط تاني.'; return; }
    if (!r || !r.items) { if (box) box.textContent = (r && r.why) || 'مقدرتش أقرا مجلدات القرص.'; return; }
    if (box) {
      box.textContent = '';
      const head = el('div', '');
      head.appendChild(el('b', '', 'أكبر المجلدات على قرص النظام'));
      // 1.4.1: لو قراءة المساحة فشلت، بنقول «مش مقروء» — مش صفر كأنه رقم مقيس.
      const spaceLine = (r.free_ok === false)
        ? 'المساحة الفاضية مش مقروءة دلوقتي — قراءة فقط، مفيش أي حذف من هنا.'
        : ('الفاضي ' + gshort(r.free) + ' من ' + gshort(r.total) + ' — قراءة فقط، مفيش أي حذف من هنا.');
      head.appendChild(el('div', 'note', spaceLine));
      box.appendChild(head);
      r.items.forEach((it) => {
        const row = el('div', 'row');
        row.style.margin = '2px 0';
        row.appendChild(el('b', '', it.name));
        row.appendChild(el('span', 'note', gshort(it.bytes) + (it.partial ? ' (قياس جزئي)' : '')));
        box.appendChild(row);
      });
    }
  } catch (e) { if (box) box.textContent = 'مقرتش أقرا المجلدات. جرّب تاني.'; }
  finally { bspTop.disabled = false; }
});
$('#bsp').addEventListener('click', async () => {
  txt('#spbox', 'جارٍ قياس الأحجام… قد يستغرق دقيقة.');
  try {
    const r = await post('/api/space'); const G = 1024 * 1024 * 1024; const f = (b) => b >= G ? (b / G).toFixed(1) + ' جيجابايت' : Math.round(b / 1048576) + ' ميجابايت';
    const L = [];
    if (r.freeOk) L.push('قرص النظام: فارغ ' + f(r.free) + ' من ' + f(r.total) + (r.free < 2 * G ? '  ⚠ أقل من 2 جيجابايت: سيُرفض التثبيت والتحديث' : ''), '');
    if (!r.consumers || !r.consumers.length) L.push('لم أجد مجلدات يمكن قياسها (ويندوز فقط).');
    (r.consumers || []).forEach((c) => L.push('- ' + c.name + ': ' + f(c.bytes) + (c.partial ? '+ (قياس جزئي)' : '') + '\n   ' + c.note));
    L.push('', 'لا تُقاس هنا كل العناصر المستهلكة للمساحة (مثل ملفات البرامج). ولم يُحذف شيء.');
    txt('#spbox', L.join('\n'));
  } catch (e) { txt('#spbox', 'حدثت مشكلة: ' + errText(e)); }
});

// 1.3.32: أي حجم بيتعرض بوحدته — 129 بايت مابقتش «0.0 ميجا».
const fmtG = (b) => {
  const n = Number(b) || 0;
  const grp = (v) => String(v).replace(/\B(?=(\d{3})+(?!\d))/g, '\u066C');
  if (n < 1024) return grp(n) + ' بايت';
  if (n < 1048576) return (n / 1024).toFixed(1) + ' كيلوبايت';
  if (n < 1073741824) return (n / 1048576).toFixed(1) + ' ميجابايت';
  return (n / 1073741824).toFixed(2) + ' جيجابايت';
};
let clState = null;
// 1.3.21: صندوق حالة ثابت في أول قسم التنظيف. المشكلة اللي سبكي شافها: الناتج
// كان بيتكتب جوه سطر البند، وإعادة رسم القايمة بعد التنفيذ بتمسحه، فمفيش رسالة.
let clTimer = null;
function clStatus(t, kind) {
  const b = document.getElementById('clstat');
  if (!b) return;
  b.hidden = false;
  b.textContent = t;
  b.style.fontWeight = kind === 'run' ? '600' : '400';
  b.style.color = kind === 'bad' ? '#ff8a80' : (kind === 'ok' ? '#9ae6b4' : '');
}
// 1.3.25: «بدأت العملية» بتظهر فورًا قبل أي طلب شبكة، ومؤشر التقدّم بيعدّ
// الملفات اللي خلصت من السيرفر — عشان ما يبقاش فيه سكوت ولا تخمين.
function clStart(name) {
  const t0 = Date.now();
  const cr = document.getElementById('clcancelrow');
  if (cr) cr.hidden = false;
  clStatus('بدأت العملية: ' + name + ' … 0 ثانية', 'run');
  if (clTimer) clearInterval(clTimer);
  clTimer = setInterval(async () => {
    const s = Math.round((Date.now() - t0) / 1000);
    let line = 'بدأت العملية: ' + name + ' … ' + s + ' ثانية';
    try {
      const pr = await post('/api/clean/progress');
      if (pr && pr.running && pr.total) line += ' · اتنفّذ ' + (pr.done || 0) + ' من ' + pr.total + ' ملف';
      else if (pr && pr.running && pr.done) line += ' · اتمسح ' + pr.done + ' ملف';
      if (pr && pr.running && pr.folder) line += ' · الفولدر: ' + pr.folder;
    } catch (e) {}
    if (s >= 20) line += ' (ما تقفلش اللوحة)';
    clStatus(line, 'run');
  }, 1000);
}
function clStop() {
  if (clTimer) { clearInterval(clTimer); clTimer = null; }
  const cr = document.getElementById('clcancelrow');
  if (cr) cr.hidden = true;
}
// 1.3.25: إلغاء العملية — بيوقف عند أقرب ملف، والنتيجة تقول اتمسح كام.
(function () {
  const b = document.getElementById('clcancel');
  if (!b) return;
  b.addEventListener('click', async () => {
    b.disabled = true;
    clStatus('جارٍ الإلغاء… البرنامج هيوقف عند أقرب ملف ويقول اتمسح كام.', 'run');
    try {
      const r = await post('/api/clean/cancel');
      if (!r || !r.ok) clStatus('الإلغاء ما وصلش للسيرفر: ' + ((r && r.why) || 'سبب غير معروف'), 'bad');
    } catch (e) {
      clStatus('الإلغاء ما وصلش للسيرفر.', 'bad');
    }
    setTimeout(() => { b.disabled = false; }, 3000);
  });
})();

// جدول سلة المحذوفات: قرص / مستخدم (SID) / عدد الملفات / الحجم / اتمسح / فشل / السبب.
function renderRecycleTable(rows) {
  const t = el('table', 'rtbl');
  const head = el('tr', '');
  ['القرص', 'المستخدم (SID)', 'ملفات', 'الحجم', 'اتمسح', 'فشل', 'السبب'].forEach((h) => head.appendChild(el('th', '', h)));
  t.appendChild(head);
  rows.forEach((x) => {
    const tr = el('tr', '');
    [x.drive || '', x.sid || '(كل المستخدمين)', String(x.files || 0), fmtG(x.bytes || 0),
      String(x.deleted || 0), String(x.failed || 0), x.reason || ''].forEach((v) => tr.appendChild(el('td', '', v)));
    t.appendChild(tr);
  });
  return t;
}

// 1.3.34: كارت نتيجة بعد كل عملية — أرقام مقاسة من السيرفر، مش سطر في السجل.
// 1.3.53: البند اللي محتاج مدير بيسأل قبل المحاولة، مش بعد ما يفشل.
// الرسالة بتقول بالحرف إيه اللي هيحصل: نسخة مرفوعة تنفّذ البند ده بالتحديد.
function clAskAdmin(d, it, b, c) {
  const old = d.querySelector('.cfbox.admin');
  if (old) old.remove();
  const box = el('div', 'cfbox admin');
  box.appendChild(el('p', '', 'البند «' + (it.name || '') + '» محتاج صلاحية مدير. البرنامج هيفتح نسخة مرفوعة تنفّذ البند ده بالتحديد وترجّع النتيجة هنا، ومش هتعمل أي حاجة تانية.'));
  const go = el('button', 'btn', 'شغّل كمسؤول ونفّذ البند');
  const no = el('button', 'btn ghost', 'إلغاء');
  const st = el('span', 'note', '');
  no.addEventListener('click', () => { box.remove(); c.textContent = 'اتلغى. مفيش حاجة اتنفّذت.'; });
  go.addEventListener('click', async () => {
    if (go.disabled) return;
    go.disabled = true; st.textContent = 'بيفتح نافذة الصلاحيات…';
    try {
      const r = await post('/api/clean/elevate-retry', { ID: it.id });
      if (r.sessionExpired) { st.textContent = 'انتهت جلسة اللوحة. اقفلها وافتحها من أيقونة البرنامج.'; go.disabled = false; return; }
      if (r.already) { st.textContent = 'البرنامج شغال كمسؤول بالفعل. اضغط «امسح» تاني.'; go.disabled = false; return; }
      if (!r.ok) { st.textContent = 'الرفع فشل: ' + (r.why || 'سبب غير مسجّل'); go.disabled = false; return; }
      box.remove();
      clStatus('اترفعت الصلاحية. النسخة المرفوعة بتنفّذ البند ده بالتحديد، والنتيجة هتظهر في اللوحة الجديدة.', 'ok');
      c.textContent = 'اتنفّذ من النسخة المرفوعة.';
    } catch (e) { st.textContent = 'الرفع فشل: ' + errText(e); go.disabled = false; }
  });
  box.appendChild(go); box.appendChild(no); box.appendChild(st);
  d.appendChild(box);
}

function cleanResultCard(it, res) {
  const box = $('#clresult');
  if (!box) return;
  box.textContent = '';
  box.hidden = false;
  box.appendChild(el('b', '', 'نتيجة العملية: ' + (it.name || res.item || '')));
  const row = el('div', 'stat');
  const mk = (k, v, sub, zero) => {
    const d = el('div');
    d.appendChild(el('span', 'k', k));
    d.appendChild(el('span', 'v' + (zero ? ' zero' : ''), v));
    if (sub) d.appendChild(el('span', 's', sub));
    return d;
  };
  const deleted = res.deleted || 0, failed = res.failed || 0, left = res.left || 0;
  row.appendChild(mk('ملفات اتمسحت', String(deleted), 'من البند ده في العملية دي', deleted === 0));
  row.appendChild(mk('مساحة اتحررت', fmtG(res.freed || 0), (res.freeBefore != null && res.freeAfter != null) ? ('الفارغة: ' + fmtG(res.freeBefore) + ' ← ' + fmtG(res.freeAfter)) : '', !res.freed));
  row.appendChild(mk('فشل', String(failed), failed ? 'السبب تحت' : 'مفيش فشل مسجّل', failed === 0));
  if (left) row.appendChild(mk('اتساب', String(left), 'مغلق أو حديث — البرنامج بيسيبه بقصد', false));
  box.appendChild(row);
  const fails = res.fails || [];
  if (fails.length) {
    box.appendChild(el('div', 'note', 'أسباب الفشل:'));
    fails.slice(0, 8).forEach((f) => box.appendChild(el('div', 'note', '• ' + f)));
    if (fails.length > 8) box.appendChild(el('div', 'note', 'وفي ' + (fails.length - 8) + ' سبب تاني في السجل.'));
  } else if (failed > 0) {
    box.appendChild(el('div', 'note', 'فيه ' + failed + ' ملف فشل من غير سبب مسجّل — ده نقص في التسجيل ولازم يتحل.'));
  }
}

function drawClean(r) {
  clState = r;
  $('#clfree').textContent = r.freeOk ? 'المساحة الفارغة في النظام الآن: ' + fmtG(r.free) + ' من ' + fmtG(r.total) : 'لم أستطع قراءة المساحة الفارغة.';
  const box = $('#clitems'); box.textContent = '';
  // 1.3.32: جدول بالتصميم الجديد — كل بند صف، وتفاصيله في صف تحته.
  // الأرقام كلها من السيرفر؛ اللي مقاسش بيتكتب «مش مقاس» مش صفر.
  const cell = (cls, child) => { const td = el('td', cls); if (typeof child === 'string') td.textContent = child; else if (child) td.appendChild(child); return td; };
  let clSum = 0, clKnown = 0, clApplies = 0, clStrong = 0;
  (r.items || []).forEach((it) => {
    if (it.exists && it.known) { clSum += it.bytes || 0; clKnown++; }
    if (it.applies) clApplies++;
    if (it.strong) clStrong++;
    const tr = el('tr', it.strong ? 'hot' : '');
    tr.appendChild(cell('', it.name));
    tr.appendChild(cell('path', it.path || '—'));
    const sizeTxt = !it.exists ? '—' : (it.known ? ((it.partial ? '≥ ' : '') + fmtG(it.bytes)) : 'مش مقاس');
    tr.appendChild(cell('num', sizeTxt));
    tr.appendChild(cell('', !it.exists ? el('span', 'pill muted', 'غير موجود') : (it.strong ? el('span', 'pill warn', 'يحتاج قرارك') : el('span', 'pill ok', 'جاهز'))));
    // 1.3.35: العمود پيل قصير بس (نعم/لا) — سبب الرفض بينزل في صف التفاصيل
    // تحت البند، عشان الصفوف تفضل بارتفاع ثابت والجدول ما يقصش على 1366.
    const apTd = el('td', 'ap');
    apTd.appendChild(it.applies ? el('span', 'pill ok', 'نعم') : el('span', 'pill bad', 'لا'));
    tr.appendChild(apTd);
    const actTd = el('td', 'ac');
    tr.appendChild(actTd);
    box.appendChild(tr);
    const detTr = el('tr', 'det');
    detTr.hidden = true;
    const d = el('td');
    d.colSpan = 6;
    detTr.appendChild(d);
    box.appendChild(detTr);
    const tgl = el('button', 'btn sm ghost', 'تفاصيل');
    tgl.addEventListener('click', () => { detTr.hidden = !detTr.hidden; tgl.textContent = detTr.hidden ? 'تفاصيل' : 'إخفاء'; });
    actTd.appendChild(tgl);
    if (!it.applies && it.why_not) d.appendChild(el('p', 'note', 'ليه لأ: ' + it.why_not));
    // 1.3.46: التفصيل الخام من ويندوز (إنجليزي) مش بيتعرض للمستخدم — بيتسجل في السجل.
    if (it.detail && /[\u0600-\u06FF]/.test(it.detail)) d.appendChild(el('p', 'note', 'التفصيل: ' + it.detail));
    if (it.table && it.table.length) d.appendChild(renderRecycleTable(it.table));
    d.appendChild(el('p', 'note', it.note));
    if (it.exists) {
      // النص بيتبع حالة الصلاحية الفعلية: لو البرنامج مرفوع، مالناش حق نقول «محتاج مدير».
      const needAdmin = it.admin && ELEV === false;
      const b = el('button', 'btn sm' + (it.strong ? '' : ' ghost'), needAdmin ? 'امسح (محتاج صلاحية مدير)' : 'امسح');
      if (needAdmin) d.appendChild(el('p', 'note', 'البند ده محتاج صلاحية مدير: هيُطلب منك تأكيد قبل ما البرنامج يفتح نسخة مرفوعة تنفّذه.'));
      const c = el('span', 'note', '');
      b.addEventListener('click', () => {
        if (b.disabled) { clStatus('العملية السابقة لسه شغالة. استنى لما تخلص، ولو زادت عن دقيقة اقفل اللوحة وافتحها من الأيقونة.', 'run'); return; }
        if (needAdmin) { clAskAdmin(d, it, b, c); return; }
        // 1.3.25: التأكيد جوه الصفحة نفسها. مفيش دايالوج من المتصفح، عشان الدوسة
        // ما تطلعش ساكتة أبدًا لو المتصفح بلع النافذة.
        // 1.3.37: صندوق التأكيد جوه صف التفاصيل، والصف مخفي افتراضيًا. لازم نفتحه
        // الأول — غير كده الدوسة بتحط الصندوق في صف 0×0 والمستخدم مش شايف حاجة.
        detTr.hidden = false;
        tgl.textContent = 'إخفاء';
        const oldBox = d.querySelector('.cfbox');
        if (oldBox) { oldBox.remove(); clStatus('اتلغى التأكيد. مفيش حاجة اتشالت.', ''); return; }
        const amount = (it.known && it.bytes) ? ('الحجم: ' + fmtG(it.bytes) + (it.partial ? ' (قياس غير مكتمل)' : '')) : 'الحجم: غير معروف قبل التنفيذ';
        const nfiles = (it.table && it.table.length) ? ('عدد الملفات: ' + it.table.reduce((a, x) => a + (x.files || 0), 0)) : '';
        const noUndo = it.id === 'recycle'
          ? 'سلة المحذوفات مفيش رجوع فيها: الملفات هتتشال نهائيًا من سلة قرص النظام بس، ومفيش لمس لسلة أي قرص تاني.'
          : 'هذا إجراء نهائي: الملفات هتتشال نهائيًا، ومفيش تراجع في قسم التنظيف.';
        const box = el('div', 'cfbox');
        box.style.border = '2px solid #ff8a80';
        box.style.borderRadius = '8px';
        box.style.padding = '10px';
        box.style.margin = '8px 0';
        box.appendChild(el('b', '', 'تأكيد الحذف النهائي: ' + it.name));
        box.appendChild(el('div', 'note', (it.path ? 'الموقع: ' + it.path + ' · ' : '') + amount + (nfiles ? ' · ' + nfiles : '')));
        // 1.3.28: نص السجل دقيق: السجل بيتقفل عند ٥٠٠٠ اسم، فلو العدد المتوقع
        // أكبر بنقوله بالأرقام بدل الوعد المطلق «بأسماء ما حُذف».
        const nAll = (it.table && it.table.length) ? it.table.reduce((a, x) => a + (x.files || 0), 0) : 0;
        const logLine = nAll > 5000
          ? ('السجل فيه أول ٥٠٠٠ اسم من أصل ' + nAll + '.')
          : (nAll > 0 ? ('السجل هيسجّل أسماء كل الملفات اللي هتتشال (' + nAll + ').') : 'السجل هيسجّل أسماء الملفات اللي هتتشال، لحد ٥٠٠٠ اسم.');
        box.appendChild(el('div', 'note', noUndo + ' ' + logLine));
        const row2 = el('div', 'row');
        const yes = el('button', 'btn', 'نعم، امسح نهائيًا');
        const no = el('button', 'btn ghost', 'إلغاء');
        yes.addEventListener('click', async () => {
        box.remove();
        b.disabled = true; c.textContent = 'جارٍ التنفيذ…';
        clStart(it.name);
        try {
          let res = await postWithTimeout('/api/clean/run', { ID: it.id, Confirmed: true }, 15000);
          if (!res || res.netError) {
            clStop();
            clStatus('الطلب ما وصلش للسيرفر في ١٥ ثانية: ' + ((res && res.why) || 'سبب غير معروف') + ' — مش معروف إذا العملية بدأت. افتح اللوحة من أيقونة البرنامج وشوف آخر عملية قبل ما تبدأ من الأول.', 'bad');
            c.textContent = 'الطلب ما وصلش.'; b.disabled = false; return;
          }
          if (!res.ok && res.sessionExpired) {
            // الجلسة انتهت (بعد تحديث أو إعادة تشغيل). مفيش تجديد تلقائي بالتصميم.
            clStop();
            const why = res.why || res.reason || 'انتهت جلسة اللوحة.';
            clStatus('انتهت جلسة اللوحة: ' + why + ' اقفل اللوحة وافتحها من أيقونة البرنامج، وجرّب تاني.', 'bad');
            c.textContent = 'انتهت جلسة اللوحة. اقفل اللوحة وافتحها من أيقونة البرنامج، وجرّب تاني. السبب: ' + why;
            b.disabled = false;
            return;
          }
          if (!res.ok && res.needAdmin) {
            clStop(); clStatus('محتاج صلاحية مدير: ' + (res.why || res.reason || ''), 'bad');
            c.textContent = '';
            c.appendChild(el('b', '', res.why || res.reason || 'محتاج صلاحية مدير.'));
            c.appendChild(el('div', 'note', res.instruction || ''));
            if (res.fails && res.fails.length) c.appendChild(el('div', 'note', 'أسباب الفشل: ' + res.fails.slice(0, 6).join('؛ ')));
            const afterTakeown = (res.fails || []).some((f) => String(f).indexOf('رغم أخذ الملكية') >= 0);
            if (afterTakeown) {
              c.appendChild(el('div', 'note', 'الرفع مش هيفيد هنا: الملفات اترفضت بعد ما أخدنا ملكيتها ووسّعنا الصلاحية. دي حماية من ويندوز نفسه على ملفات محمية.'));
            }
            const er = el('button', 'btn sm', 'شغّلني كمسؤول وأعد المحاولة');
            er.hidden = afterTakeown;
            er.addEventListener('click', async () => {
              if (er.disabled) return;
              er.disabled = true; er.textContent = 'جارٍ فتح نافذة الصلاحيات…';
              try {
                const r2 = await post('/api/clean/elevate-retry', { ID: it.id });
                if (r2.sessionExpired) { er.disabled = false; er.textContent = 'شغّلني كمسؤول وأعد المحاولة'; clStatus('انتهت جلسة اللوحة. اقفل اللوحة وافتحها من الأيقونة وجرّب تاني.', 'bad'); return; }
                if (r2.already) { er.disabled = false; er.textContent = 'البرنامج شغال كمسؤول بالفعل، جرّب البند تاني'; return; }
                if (!r2.ok) { er.disabled = false; er.textContent = 'شغّلني كمسؤول وأعد المحاولة'; clStatus('الرفع فشل: ' + (r2.why || 'سبب غير مسجّل'), 'bad'); return; }
                clStatus('اترفعت الصلاحية. النسخة المرفوعة هتنفّذ البند لوحدها، والنتيجة هتظهر في اللوحة الجديدة.', 'ok');
              } catch (e) {
                er.disabled = false; er.textContent = 'شغّلني كمسؤول وأعد المحاولة';
                clStatus('الرفع فشل: ' + errText(e), 'bad');
              }
            });
            c.appendChild(er);
            const cp = el('button', 'btn sm', 'انسخ التعليمات');
            cp.addEventListener('click', () => copyText(res.instruction || '').then(() => { cp.textContent = 'نُسخت'; }).catch(() => { chatBubble('مش قادر أنسخ تلقائيًا — اختار التعليمات بإيدك من اللي فوق.', 'bot', 'err'); }));
            c.appendChild(cp);
            b.disabled = false;
            return;
          }
          if (res.cancelled) {
            clStop();
            clStatus('اتلغى: ' + it.name + ' — اتمسح ' + (res.deleted || 0) + ' ملف قبل الإلغاء، وفشل ' + (res.failed || 0) + '. ' + (res.reason || ''), 'bad');
            if (res.table && res.table.length) { const st = document.getElementById('clstat'); if (st) st.appendChild(renderRecycleTable(res.table)); }
            c.textContent = 'اتلغى بعد ' + (res.deleted || 0) + ' ملف.';
            b.disabled = false;
            return;
          }
          if (!res.ok) {
            clStop();
            const why = res.reason || res.why || 'لم ينجح، والسبب مش مسجّل.';
            const sk = (res.skipped && res.skipped.length) ? ' · اتخطى ' + res.skipped.length + ' ملف (خدوا أكتر من ٥ ثواني): ' + res.skipped.slice(0, 8).join('، ') : '';
            const fl = (res.fails && res.fails.length) ? ' · أسباب: ' + res.fails.join('؛ ') : '';
            clStatus('لم ينجح: ' + it.name + ' — ' + why + fl + sk, 'bad');
            const st = document.getElementById('clstat');
            if (st && res.table && res.table.length) st.appendChild(renderRecycleTable(res.table));
            c.textContent = why; b.disabled = false; return;
          }
          if (res.started) {
            const jr = await waitCleanJob(res.id, it.name);
            if (!jr) {
              clStop();
              clStatus('العملية واخدة وقت أطول من المتوقع، والبرنامج لسه شغال عليها. النتيجة بتتحفظ، وتقدر تقفل اللوحة وتفتحها من الأيقونة وتلاقيها.', 'run');
              c.textContent = 'العملية لسه شغالة.'; b.disabled = false; return;
            }
            res = jr;
          }
          const mf = res.manifest ? ' · سجل الحذف: ' + String(res.manifest).split(/[\\/]/).pop() : '';
          const fl = (res.fails && res.fails.length) ? ' · أقراص فشلت: ' + res.fails.join('؛ ') : '';
          const skl = (res.skipped && res.skipped.length) ? ' · اتخطى ' + res.skipped.length + ' ملف: ' + res.skipped.slice(0, 8).join('، ') : '';
          clStop();
          cleanResultCard(it, res);
          const line = 'تم: ' + it.name + ' · أُفرغ ' + fmtG(res.freed || 0) + ' (' + (res.deleted || 0) + ' ملف)' + (res.failed ? ' · فشل ' + res.failed + ' ملف' : '') + (res.left ? ' · ' + res.left + ' عنصر تُرك (مغلق أو حديث)' : '') + ' · المساحة قبل ' + fmtG(res.freeBefore) + ' وبعد ' + fmtG(res.freeAfter) + mf + fl + skl;
          c.textContent = 'تم. أُفرغ ' + fmtG(res.freed || 0) + ' (' + (res.deleted || 0) + ' ملف)';
          clStatus(line, 'ok');
          if (res.table && res.table.length) {
            const st = document.getElementById('clstat');
            if (st) st.appendChild(renderRecycleTable(res.table));
          }
          txt('#clres', 'آخر بند: ' + it.name + '، أُفرغ ' + fmtG(res.freed || 0) + '. المساحة الفارغة: ' + fmtG(res.freeBefore) + ' ← ' + fmtG(res.freeAfter) + '.');
          // 1.3.30: القايمة بتتحدّث بعد كل تنفيذ — إيه اللي اتمسح وإيه اللي متمسحش.
          // البنود اللي بتتشال كوحدة واحدة (Windows.old و~BT وDelivery Optimization)
          // مالهاش ملفات مسجّلة، فبنقولها صريح بدل أصفار كاذبة.
          if (res.unit) {
            CLEANLIST = { ok: true, unit: true, itemName: it.name, at: res.at || '', counts: {}, total: 0, logged: 0, rows: [], freed: res.freed || 0, ran: res.ok !== false, reason: res.reason || '' };
            cleanListRender();
          } else if (res.rowsTotal > 0) {
            cleanListLoad();
          } else if (CLEANLIST && CLEANLIST.ok && !CLEANLIST.unit) {
            // تنفيذ مسجّلش ولا ملف: القايمة اللي تحت هي آخر تنفيذ مسجّل، ومش بتتمسح.
            const s0 = $('#cleanlistsum');
            if (s0) s0.textContent = 'التنفيذ ده مسجّلش ملفات، فالقايمة اللي تحت هي آخر تنفيذ مسجّل.';
          }
          const again = await post('/api/clean/scan'); drawClean(again);
          const keep = document.getElementById('clres'); if (keep) keep.textContent = 'آخر بند: ' + it.name + '، أُفرغ ' + fmtG(res.freed || 0) + '. المساحة الفارغة: ' + fmtG(res.freeBefore) + ' ← ' + fmtG(res.freeAfter) + '.';
          const lv = document.getElementById('clc-last'), ls = document.getElementById('clc-lasts');
          if (lv) { lv.textContent = fmtG(res.freed || 0); lv.className = 'v' + ((res.freed || 0) ? '' : ' zero'); }
          if (ls) ls.textContent = it.name + ': اتمسح ' + (res.deleted || 0) + '، فشل ' + (res.failed || 0);
        } catch (e) {
          clStop();
          clStatus('حدثت مشكلة أثناء تنفيذ ' + it.name + ': ' + errText(e), 'bad');
          c.textContent = 'حدثت مشكلة: ' + errText(e); b.disabled = false;
        }
        });
        no.addEventListener('click', () => { box.remove(); clStatus('اتلغى الحذف. مفيش حاجة اتشالت.', ''); });
        row2.appendChild(yes); row2.appendChild(no);
        box.appendChild(row2);
        d.appendChild(box);
        // 1.3.37: نزوّد الصندوق جوه الشاشة، عشان لو البند في آخر الصفحة المستخدم
        // ما يدوسش على زرار ويطلع له صندوق برّه الشاشة.
        try { box.scrollIntoView({ block: 'nearest' }); } catch (e) {}
        // بنقول الحقيقة عن مكان الصندوق: لو مش ظاهر بنقول كده بدل «تحتها».
        const cf = d.querySelector('.cfbox');
        const shown = !!(cf && cf.getBoundingClientRect().height > 0);
        clStatus('مستني تأكيدك على ' + it.name + (shown
          ? ' — الأرقام في الصندوق الأحمر اللي فتح تحت البند.'
          : ' — الصندوق مش ظاهر على الشاشة دلوقتي. دوّس «تفاصيل» في صف البند عشان تشوفه.'), 'run');
      });
      actTd.appendChild(b); d.appendChild(c);
    }
  });
  // بطاقات الأرقام: بتتحرك من بيانات السيرفر بس.
  const fv = $('#clc-free'), fs = $('#clc-frees');
  if (fv) { fv.textContent = r.freeOk ? fmtG(r.free) : '—'; fv.className = 'v' + (r.freeOk ? '' : ' zero'); }
  if (fs) fs.textContent = r.freeOk ? ('من إجمالي ' + fmtG(r.total) + ' على القرص') : 'مش قادر أقرا المساحة الفارغة';
  const sv = $('#clc-sum'), ss = $('#clc-sums');
  if (sv) { sv.textContent = clKnown ? fmtG(clSum) : '—'; sv.className = 'v' + (clKnown ? '' : ' zero'); }
  if (ss) ss.textContent = clKnown ? ('من ' + clKnown + ' بند مقاس، منها ' + clApplies + ' قابل للتنفيذ') : 'مفيش بند اتقاس';
  const pl = $('#clpill');
  if (pl) {
    const n = (r.items || []).length;
    pl.textContent = n ? (n + ' بند، ' + clApplies + ' قابل للتنفيذ، ' + clStrong + ' يحتاج قرارك') : 'لسه مقاسش';
    pl.className = 'pill ' + (n ? (clApplies ? 'ok' : 'warn') : 'muted');
  }
}
// نتيجة آخر تحديث: بتتعرض مرة واحدة أول ما اللوحة تفتح (السيرفر بيمسحها بعد أول قراءة).
// R4: النص بيوصف اللي حصل فعلًا — مش «النسخة شغالة» في كل فشل.
function updLine(r) {
  if (r.ok) return 'آخر تحديث نجح' + (r.version ? ' (نسخة ' + r.version + ')' : '') + '.';
  const why = r.why || 'دون سبب مسجل';
  if (r.state === 'old_running') return 'آخر تحديث فشل: ' + why + ' عادت النسخة القديمة وهي تعمل.';
  if (r.state === 'new_running') return 'فشل آخر تحديث ولم أستطع إرجاع النسخة القديمة: ' + why + ' أغلق البرنامج وافتحه مرة أخرى، وإن لم يفتح فأرسل إلى أنيس وهو سيرسله لك.';
  return 'فشل آخر تحديث ولم أستطع إرجاع النسخة القديمة: ' + why + ' لا توجد نسخة تعمل الآن، افتح LaptopToolbox.exe مرة أخرى، وإن لم يفتح فأرسل إلى أنيس وهو سيرسله لك.';
}
async function showUpdResult() {
  try {
    const r = await fetch('/api/update/result').then((x) => x.json());
    if (r.none) return false;
    const line = updLine(r);
    const info = document.getElementById('updinfo'); if (info) info.textContent = line;
    const b = document.getElementById('updbanner');
    if (b) { b.hidden = false; b.textContent = line; if (!r.ok) { b.style.color = '#ff8a80'; b.style.fontWeight = '600'; } }
    return true;
  } catch (e) { return false; }
}
// 1.3.24: البند اللي اتنفّذ لوحده بعد رفع الصلاحية — اللوحة بتقرا نتيجته.
async function showAutoClean() {
  try {
    const s = await fetch('/api/clean/job').then((x) => x.json()).catch(() => null);
    if (!s || s.none) return false;
    const nm = (clState && (clState.items || []).find((x) => x.id === s.item) || {}).name || s.item;
    if (s.state === 'interrupted') {
      // 1.3.26: العملية اللي على القرص «جارية» من غير نبضة = البرنامج اتقفل وهي
      // شغالة. منقولش إنها شغالة ولا نخترع نتيجة.
      clStatus('العملية اللي كانت شغالة وقفت: ' + (s.why || 'البرنامج اتقفل وهي شغالة، فمفيش نتيجة محفوظة.'), 'bad');
      return false;
    }
    if (s.state === 'running') {
      const pr = s.progress || {};
      let line = 'بدأت العملية: ' + nm + ' … ' + (s.elapsed || 0) + ' ثانية';
      if (pr.total) line += ' · اتنفّذ ' + (pr.done || 0) + ' من ' + pr.total + ' ملف';
      if (pr.folder) line += ' · الفولدر: ' + pr.folder;
      if ((s.elapsed || 0) >= 90) line += ' · العملية واخدة وقت أطول من المتوقع';
      clStatus(line, 'run');
      setTimeout(showAutoClean, 2000);
      return true;
    }
    const r = s.result;
    if (!r) return false;
    const name = (clState && (clState.items || []).find((x) => x.id === r.item) || {}).name || r.item;
    const head = r.ok ? 'تم' : 'لم ينجح';
    let line = 'نتيجة آخر عملية — ' + name + ': ' + head;
    if (r.ok) line += ' · أُفرغ ' + fmtG(r.freed || 0) + ' (' + (r.deleted || 0) + ' ملف)';
    if (r.failed) line += ' · فشل ' + r.failed + ' ملف';
    if (r.logTruncated) line += ' · السجل فيه أول ' + (r.logged || 5000) + ' اسم من أصل ' + (r.deleted || 0);
    if (r.reason) line += ' · السبب: ' + r.reason;
    if (r.fails && r.fails.length) line += ' · ' + r.fails.slice(0, 4).join('؛ ');
    line += ' · المساحة قبل ' + fmtG(r.freeBefore) + ' وبعد ' + fmtG(r.freeAfter);
    clStatus(line, r.ok ? 'ok' : 'bad');
    const st = document.getElementById('clstat');
    if (st && r.table && r.table.length) st.appendChild(renderRecycleTable(r.table));
    return true;
  } catch (e) { return false; }
}
setTimeout(showAutoClean, 1500);
setTimeout(showAutoClean, 4500);
setTimeout(showUpdResult, 500);
setTimeout(showUpdResult, 2200); // R6: قراءة تانية بعد ثانية، عشان نتيجة النجاح ما تفوتش
// كشف تلقائي أول ما الصفحة تفتح — بعد ما المستخدم يقفل البرنامج ويفتحه كمسؤول
setTimeout(() => { post('/api/clean/scan').then(drawClean).catch(() => {}); }, 300);
// 1.3.25: زرار «شغّلني كمسؤول» ظاهر في قسم التنظيف من الأول، مش بعد ٧٦٠ فشل.
async function wireCleanElevate() {
  const b = document.getElementById('belevcl');
  const n = document.getElementById('elevnote');
  const hb = document.getElementById('helperbox');
  const hc = document.getElementById('bhelperclose');
  if (!b) return;
  if (ELEV) {
    // النسخة دي اتفتحت مرفوعة من المستخدم نفسه (مش البرنامج). بنقولها زي ما هي.
    b.textContent = 'البرنامج شغال كمسؤول';
    b.disabled = true;
    if (n) { n.hidden = false; n.textContent = 'البرنامج مفتوح كمسؤول، فبنود التنظيف المحتاجة مدير هتشتغل مباشرة.'; }
    return;
  }
  // 1.3.28: مفيش رفع للبرنامج نفسه. اللي بيترفع جلسة مؤقتة بتقفل لوحدها،
  // واللوحة تفضل غير مرفوعة.
  b.textContent = 'افتح جلسة صلاحية مؤقتة';
  if (n) { n.hidden = false; n.textContent = 'بنود كتير محتاجة صلاحية مدير. دوس هنا مرة واحدة ووافق على نافذة ويندوز: البرنامج بيفتح جلسة مساعدة مؤقتة تقفل لوحدها بعد ١٠ دقايق من غير شغل، واللوحة نفسها تفضل غير مرفوعة.'; }
  const refreshHelper = async () => {
    if (!hb) return;
    try {
      const st = await fetch('/api/helper/state').then((x) => x.json());
      if (!st || !st.active) { hb.hidden = true; if (hc) hc.hidden = true; b.textContent = 'افتح جلسة صلاحية مؤقتة'; b.disabled = false; return; }
      hb.hidden = false;
      const sec = st.remaining_sec || 0;
      const mm = Math.floor(sec / 60), ss = sec % 60;
      const end = new Date(Date.now() + sec * 1000);
      const hh = String(end.getHours()).padStart(2, '0'), mi = String(end.getMinutes()).padStart(2, '0');
      hb.textContent = 'الصلاحية شغالة لحد ' + hh + ':' + mi + ' (فاضل ' + mm + ':' + String(ss).padStart(2, '0') + ') · البنود اللي اتنفّذت فيها: ' + (st.items || 0);
      if (hc) hc.hidden = false;
      b.textContent = 'جلسة الصلاحية شغالة';
      b.disabled = true;
      setTimeout(refreshHelper, 5000);
    } catch (e) { hb.hidden = true; }
  };
  if (hc) {
    hc.addEventListener('click', async () => {
      hc.disabled = true;
      try {
        const r = await post('/api/helper/close');
        clStatus(r && r.ok ? 'اتقفلت الصلاحية.' : ('مش قادر أقفلها: ' + ((r && r.why) || 'سبب غير معروف')), r && r.ok ? 'ok' : 'bad');
      } catch (e) { clStatus('مش قادر أقفلها: ' + errText(e), 'bad'); }
      hc.disabled = false;
      refreshHelper();
    });
  }
  b.addEventListener('click', async () => {
    if (b.disabled) return;
    b.disabled = true; b.textContent = 'بانتظار موافقتك على نافذة ويندوز…';
    clStatus('بدأت العملية: فتح جلسة صلاحية مؤقتة…', 'run');
    try {
      const r = await post('/api/helper/start', { single: false });
      if (!r || !r.ok) {
        b.disabled = false; b.textContent = 'افتح جلسة صلاحية مؤقتة';
        clStatus('الجلسة ماقامتش: ' + ((r && r.why) || 'سبب غير مسجّل'), 'bad');
        // 1.4.32: مفيش «طريقة قديمة» تفتح نسخة مرفوعة تانية — البرنامج مرفوع
        // من أول لحظة، فالرسالة بتقول السبب وخلاص.
        return;
      }
      clStatus(r.msg || 'الصلاحية شغالة.', 'ok');
      refreshHelper();
    } catch (e) {
      b.disabled = false; b.textContent = 'افتح جلسة صلاحية مؤقتة';
      clStatus('الجلسة ماقامتش: ' + errText(e), 'bad');
    }
  });
  refreshHelper();
}
setTimeout(wireCleanElevate, 900);
setTimeout(wireCleanElevate, 2500);

$('#bclscan').addEventListener('click', async () => {
  // 1.3.34: مفيش شاشة تحميل واقفة. الفحص بيوري الوقت اللي عدّ فعلًا (مقاس)،
  // وبعد ما يخلص بيقول كم ثانية أخد — ومفيش سبينر قافل الشاشة.
  const btn = $('#bclscan');
  if (btn.disabled) return;
  btn.disabled = true;
  const t0 = Date.now();
  const secs = () => Math.round((Date.now() - t0) / 1000);
  clStatus('بدأ الفحص: بقياس البنود السبعة. الوقت اللي عدّ: 0 ثانية.', 'run');
  txt('#clfree', 'جارٍ القياس…');
  const iv = setInterval(() => { clStatus('الفحص شغال: بقياس البنود السبعة. الوقت اللي عدّ: ' + secs() + ' ثانية.', 'run'); }, 1000);
  try {
    const r = await post('/api/clean/scan');
    drawClean(r);
    clStatus('خلص الفحص في ' + secs() + ' ثانية. النتايج فوق في الجدول.', 'ok');
  } catch (e) {
    clStatus('الفحص فشل بعد ' + secs() + ' ثانية: ' + errText(e), 'bad');
  } finally {
    clearInterval(iv);
    btn.disabled = false;
  }
});

// — وضع التشخيص —
async function loadDiagLast() {
  try {
    const d = await post('/api/diag/last');
    if (d && d.summary) txt('#diagsum', 'آخر تشخيص: ' + d.summary + ' (' + d.at + ')');
  } catch (e) { /* مفيش تشخيص سابق */ }
}
$('#bdiag').addEventListener('click', async () => {
  txt('#diagbox', 'جارٍ تشغيل الفحوصات… قد يستغرق حتى دقيقتين (فحص التحديثات هو الأبطأ).');
  $('#bdiag').disabled = true;
  try {
    const r = await post('/api/diag/run');
    txt('#diagbox', r.text || r.summary || 'لم يُرجع نصًا.');
    txt('#diagsum', 'آخر تشخيص: ' + r.summary + ' (' + r.at + ')');
  } catch (e) { txt('#diagbox', 'لم يعمل التشخيص نفسه. حاول مرة أخرى.'); }
  $('#bdiag').disabled = false;
});
$('#bdiagshare').addEventListener('click', async () => {
  const box = $('#diagsharebox');
  box.textContent = 'جارٍ تجهيز الرسالة…';
  const win = window.open('', '_blank');
  try {
    const r = await fetch('/api/diag/share', { method: 'POST' }).then((x) => x.json());
    if (!r.ok) { box.textContent = 'لم أستطع تجهيز الرسالة.'; if (win) win.close(); return; }
    box.textContent = '';
    box.appendChild(el('b', '', 'هذا ما سيُرسل حرفيًا (' + (r.text || '').length + ' حرف، ' + r.parts.length + ' جزء). اقرأه أولًا، ثم افتح واتساب بنفسك:'));
    const pre = el('pre', 'out');
    pre.textContent = r.text || '';
    box.appendChild(pre);
    const openAll = el('button', 'btn sm', 'افتح الجزء الأول في واتساب');
    openAll.addEventListener('click', () => { if (r.parts.length) window.open(r.parts[0].url, '_blank'); });
    box.appendChild(openAll);
    r.parts.forEach((p) => {
      const row = el('div', 'p');
      row.appendChild(el('span', '', 'جزء ' + p.n + '/' + p.total + ' · ' + p.chars + ' حرف'));
      const b1 = el('button', 'btn sm', 'افتح في واتساب');
      b1.addEventListener('click', () => window.open(p.url, '_blank'));
      const b2 = el('button', 'btn ghost sm', 'انسخ النص');
      b2.addEventListener('click', () => copyText(p.text).then(() => { b2.textContent = 'نُسخ'; }).catch(() => { chatBubble('مش قادر أنسخ تلقائيًا — اختار النص بإيدك من الفقاعة اللي فوق.', 'bot', 'err'); }));
      const sp = el('span', 'b'); sp.appendChild(b1); sp.appendChild(b2);
      row.appendChild(sp);
      box.appendChild(row);
    });
  } catch (e) { box.textContent = 'حدثت مشكلة: ' + errText(e); if (win) win.close(); }
});

// 1.3.53: سجل العمليات — قراءة فقط، ومفيش مسارات ولا أسماء ملفات.
async function opsLogLoad() {
  const box = $('#opslog');
  if (!box) return;
  let r = null;
  try { r = await fetch('/api/ops/log').then((x) => x.json()); } catch (e) { r = null; }
  box.textContent = '';
  if (!r || r.ok === false) { box.textContent = 'مش قادر أقرا سجل العمليات دلوقتي.'; return; }
  const items = r.items || [];
  if (!items.length) { box.textContent = 'لسه مفيش عمليات مسجّلة. أول تنظيف أو إصلاح هيتسجل هنا.'; return; }
  const kindAr = { clean: 'تنظيف', repair: 'إصلاح', startup: 'بدء التشغيل' };
  items.forEach((e) => {
    const bits = [];
    bits.push((kindAr[e.kind] || e.kind) + ': ' + (e.item || '—'));
    if (e.freed_mb) bits.push('اتحرر ' + e.freed_mb + ' ميجابايت');
    if (e.deleted) bits.push(e.deleted + ' ملف اتمسح');
    if (e.failed) bits.push(e.failed + ' فشل');
    if (e.undo_id) bits.push('ليه تراجع');
    if (e.ok === false) bits.push('ما نجحش');
    const line = el('div', 'note', (e.at ? e.at + ' — ' : '') + bits.join(' · '));
    box.appendChild(line);
  });
}
const bops = $('#bopslog');
if (bops) bops.addEventListener('click', opsLogLoad);
opsLogLoad();

// — تحديث البرنامج —
let updPending = null;
// 1.3.50: زرار التثبيت ظاهر دايمًا (مقفول لحد ما يظهر تحديث)، مش مخفي.
// قبل كده كان بيظهر بس بعد فحص ناجح، وكان بيبان كأن التحديث مش موجود في البرنامج.
function setUpdInstallReady(ready) {
  const b = $('#bupdgo');
  if (!b) return;
  b.disabled = !ready;
  const hint = $('#updhint');
  if (hint) {
    hint.textContent = ready
      ? 'فيه تحديث جاهز للتثبيت. اضغط «ثبّت النسخة الجديدة» وهيتنزّل ويتحقق منه الأول.'
      : 'اضغط «ابحث عن تحديث» الأول. الزرار التاني بيفضل مقفول لحد ما يظهر تحديث فعلي.';
  }
}
// 1.4.32: البرنامج بيفتح مسؤول دايمًا، والتحديث الذاتي بقى شغال من النسخة المرفوعة.
// مفيش كارت «اقفل وحدّث» ولا أي مسار بيقفل النسخة المرفوعة.
$('#bupdchk').addEventListener('click', async () => {
  txt('#updinfo', 'جارٍ البحث عن تحديث…');
  setUpdInstallReady(false);
  try {
    const r = await post('/api/update/check');
    if (r.netError) { txt('#updinfo', r.why); setUpdInstallReady(false); return; }
    if (!r.ok && r.upToDate) {
      txt('#updinfo', r.why || 'أنت على أحدث إصدار.');
      const bn = document.getElementById('updbanner');
      if (bn) { bn.hidden = true; bn.textContent = ''; }
      return;
    }
    if (!r.ok) {
      // 1.3.45: سبب المانيفست منفصل عن «البرنامج مش شغال» — الاتنين عربي.
      txt('#updinfo', (r.stage === 'manifest' ? 'التحديث مش متاح دلوقتي — ' : 'لم أستطع التحقق من التحديث: ') + (r.why || 'السبب غير معروف'));
      return;
    }
    updPending = r;
    let t = 'هناك تحديث: ' + r.current + ' ← ' + r.version + '\n';
    t += 'الحجم: ' + (r.size / 1048576).toFixed(1) + ' ميجابايت\n';
    t += 'البصمة (SHA-256): ' + r.sha256 + '\n';
    if (r.notes) t += 'الجديد: ' + r.notes + '\n';
    txt('#updinfo', t);
    setUpdInstallReady(true);
  } catch (e) { txt('#updinfo', netWhy(e)); }
});
// ت٢: إشعار تحديث من الفحص اللي في الخلفية (كل ٦ ساعات). إشعار بس، مفيش تنزيل.
// 1.3.57: مسار البرنامج لو مش مكانه، ده أول حاجة المستخدم يشوفها.
function showPathWarn(msg) {
  const box = $('#pathbanner');
  if (!box) return;
  if (!msg) { box.hidden = true; box.textContent = ''; return; }
  box.hidden = false;
  box.textContent = msg;
}
async function pollUpdateNotice() {
  try {
    const n = await fetch('/api/update/notice').then((r) => r.json());
    showPathWarn(n && n.pathWarn);
    if (!n || !n.ok || !n.newer) return;
    const box = $('#updnotice');
    box.hidden = false;
    box.textContent = 'توجد نسخة أحدث (' + n.version + ') ظهرت بعد النسخة التي لديك (' + n.current + ')، ولا ينزّلها البرنامج تلقائيًا. اضغط «ابحث عن تحديث» لترى التفاصيل وتثبّتها بضغطة منك.';
  } catch (e) {}
}
pollUpdateNotice();
setInterval(pollUpdateNotice, 600000);
// النسخة اللي عندك معروضة في تاب التحديث نفسه، مش مستنية فحص.
(async () => {
  try {
    const n = await fetch('/api/update/notice').then((r) => r.json());
    if (n && n.current) txt('#updcur', n.current);
    showPathWarn(n && n.pathWarn);
  } catch (e) {}
})();

// 1.4.19: مفيش window.confirm في أي مسار. المتصفح لما يحجب الدايالوج،
// الزرار كان بيبقى ميّت من غير أي رسالة. التأكيد بقى صف أزرار في الصفحة.
function updConfirmRow(p) {
  const box = $('#updinfo');
  if (!box) return;
  box.textContent = 'تثبيت النسخة ' + p.version + '؟ هيتنزّل من ' + (p.host || '؟') +
    '، والبصمة ' + String(p.sha256 || '').slice(0, 24) + '… البرنامج هيقفل لحظة ويفتح على الجديدة، ولو مافتحتش بيرجع للقديمة.';
  const row = document.createElement('div');
  row.className = 'row';
  const yes = document.createElement('button');
  yes.className = 'btn';
  yes.textContent = 'نزّل وثبّت';
  const no = document.createElement('button');
  no.className = 'btn ghost';
  no.textContent = 'إلغاء';
  const done = () => { if (row.parentNode) row.parentNode.removeChild(row); };
  yes.addEventListener('click', async () => {
    yes.disabled = true;
    no.disabled = true;
    done();
    txt('#updinfo', 'جارٍ التنزيل والتحقق…');
    try {
      const r = await post('/api/update/apply');
      txt('#updinfo', r.ok ? r.why : ('لم يعمل: ' + (r.why || 'السبب غير معروف')));
    } catch (e) { txt('#updinfo', 'لم يبدأ التثبيت: ' + errText(e)); }
  });
  no.addEventListener('click', () => { done(); txt('#updinfo', 'اتلغى التثبيت. النسخة الحالية زي ما هي.'); });
  row.appendChild(yes);
  row.appendChild(no);
  box.appendChild(row);
}

$('#bupdgo').addEventListener('click', async () => {
  if (!updPending) { txt('#updinfo', 'اضغط «ابحث عن تحديث» الأول.'); return; }
  updConfirmRow(updPending);
});
loadDiagLast();

// — المستشار —
const advLevelClass = { 'خطر': 'adv-hi', 'متوسط': 'adv-md', 'منخفض': 'adv-lo', 'غير معروف': 'adv-un' };
const badv = $('#badv');
if (badv) badv.addEventListener('click', async () => {
  txt('#advinfo', 'جارٍ الفحص…');
  $('#advcards').textContent = '';
  try {
    const r = await post('/api/advisor/run');
    if (!r || !r.ok) { txt('#advinfo', 'لم يعمل الفحص. حاول مرة أخرى.'); return; }
    txt('#advinfo', 'آخر فحص: ' + r.at + ' — عدد النتائج: ' + r.count + '. ' + (r.note || ''));
    if (!r.count) { txt('#advcards').textContent = 'لا توجد ملاحظات الآن: الأرقام المقروءة داخل الحدود المعروفة.'; return; }
    r.findings.forEach((f) => {
      const card = el('div', 'advcard');
      const head = el('div', 'advhead');
      head.appendChild(el('span', 'advlv ' + (advLevelClass[f.level] || ''), f.level));
      head.appendChild(el('strong', '', f.title));
      card.appendChild(head);
      card.appendChild(el('p', 'advp', 'ما وجدته: ' + f.found));
      card.appendChild(el('p', 'advp', 'لماذا يهم: ' + f.why));
      card.appendChild(el('p', 'advp', 'الخطوة المقترحة: ' + f.step));
      card.appendChild(el('p', 'advp', 'الثقة: ' + f.confidence));
      const row = el('div', 'row');
      if (f.tab) {
        const b = el('button', 'btn ghost sm', 'افتح التاب المناسب');
        b.addEventListener('click', () => { const t = document.querySelector('.tab[data-tab="' + f.tab + '"]'); if (t) t.click(); });
        row.appendChild(b);
      }
      if (!f.unknown) {
        const d = el('button', 'btn ghost sm', 'نفّذت الخطوة');
        d.addEventListener('click', async () => {
          try { await post('/api/advisor/done', { id: f.id }); d.textContent = 'سُجّل'; d.disabled = true; } catch (e) { d.textContent = 'لم يُسجَّل'; }
        });
        row.appendChild(d);
      }
      card.appendChild(row);
      $('#advcards').appendChild(card);
    });
  } catch (e) { txt('#advinfo', 'لم أستطع الوصول إلى البرنامج.'); }
});

// — المساعد المستقل —
// يشخّص ويقترح فقط. كل بند بيتنفّذ بضغطة موافقة عليه لوحده، والتنفيذ بيتسجل بالمساحة قبل وبعد.
async function aaLoad() {
  const box = $('#aacards');
  try {
    const r = await fetch('/api/autoagent').then((x) => x.json());
    const sw = $('#aaswitch');
    if (sw) sw.checked = !!r.enabled;
    let line = 'الحالة: ' + (r.enabled ? 'مفتوح' : 'مقفول');
    line += ' — آخر دورة: ' + (r.lastRun ? new Date(r.lastRun).toLocaleString('ar-EG') : 'لسه مافيش');
    line += ' — عدد الاقتراحات: ' + (r.count || 0);
    if (r.stop) line += ' — ' + r.stop;
    if (r.reason) line += ' — ' + r.reason;
    line += ' — السقف: ٥٠٠ ميجابايت للبند، و٦٠ ثانية للفحص.';
    txt('#aainfo', line);
    box.textContent = '';
    if (!r.count) {
      box.appendChild(el('div', 'note', 'مفيش اقتراحات دلوقتي. اضغط «افحص الآن» لو عايز فحصًا فوريًا.'));
      return;
    }
    r.proposals.forEach((p) => {
      const card = el('div', 'advcard');
      card.appendChild(el('strong', '', p.title));
      card.appendChild(el('p', 'advp', 'ما وجدته: ' + p.found));
      card.appendChild(el('p', 'advp', 'هيتغيّر إيه: ' + p.change));
      card.appendChild(el('p', 'advp', 'المتوقع: ' + p.gain));
      card.appendChild(el('p', 'advp', 'الحالة: ' + p.state + (p.why ? ' — ' + p.why : '')));
      const row = el('div', 'row');
      if (p.state === 'مقترح' || p.state === 'مرفوض') {
        // 1.3.26: مفيش تنفيذ من هنا. البند بيتنفّذ من قسم «تنظيف» بمسار واحد:
        // تأكيد جوه الصفحة + عملية بمعرّف + عدّاد + إلغاء.
        const ok = el('button', 'btn sm', 'افتحه في قسم التنظيف');
        ok.addEventListener('click', () => {
          const t = document.querySelector('.tab[data-tab="clean"]');
          if (t) t.click();
          txt('#aainfo', '«' + p.title + '» بيتنفّذ من قسم التنظيف — فيه التأكيد والعدّاد وزرار الإلغاء.');
        });
        row.appendChild(ok);
        const no = el('button', 'btn ghost sm', 'مش عايز');
        no.addEventListener('click', async () => {
          no.disabled = true;
          try { await post('/api/autoagent/reject', { id: p.id }); } catch (e) { txt('#aainfo', 'مش قادر أسجّل الرفض: ' + errText(e)); }
          aaLoad();
        });
        row.appendChild(no);
      }
      card.appendChild(row);
      box.appendChild(card);
    });
  } catch (e) {
    txt('#aainfo', 'مش قادر أقرأ حالة التشخيص التلقائي: ' + errText(e));
  }
}
const aaSw = $('#aaswitch');
if (aaSw) aaSw.addEventListener('change', async () => {
  try {
    const r = await post('/api/autoagent/toggle', { on: aaSw.checked });
    txt('#aainfo', 'التشخيص التلقائي بقى ' + (r && r.enabled ? 'مفتوح' : 'مقفول') + '.');
  } catch (e) { txt('#aainfo', 'مش قادر أغيّر الإعداد: ' + errText(e)); }
});
const aaRun = $('#aarun');
if (aaRun) aaRun.addEventListener('click', async () => {
  txt('#aainfo', 'جارٍ الفحص…');
  try { await post('/api/autoagent/run'); } catch (e) { txt('#aainfo', 'الفحص مافشلش يوصل للبرنامج: ' + errText(e)); return; }
  aaLoad();
});

// — عنوان التحديث: لو البناء مش فيه عنوان مدمج، اللوحة تقول ده بصراحة —
async function checkUpdateURL() {
  const b = $('#updbanner');
  if (!b) return;
  try {
    const r = await fetch('/api/update/urlcheck').then((x) => x.json());
    if (!r || r.set) return;
    b.hidden = false;
    b.textContent = r.msg;
  } catch (e) {
    b.hidden = false;
    b.textContent = 'مش قادر أتأكد من عنوان التحديث: ' + errText(e);
  }
}
checkUpdateURL();

// — ملف الإعدادات: لو تالف، كارت وقرار منه، ومفيش إصلاح تلقائي —
async function checkConfigHealth() {
  const b = $('#cfgbanner');
  if (!b) return;
  try {
    const r = await fetch('/api/config/health').then((x) => x.json());
    if (!r || !r.broken) return;
    b.hidden = false;
    b.textContent = r.why + ' — ' + (r.note || '');
    const btn = el('button', 'btn sm', 'أعد بناء الإعدادات بالافتراضي');
    btn.addEventListener('click', async () => {
      // 1.4.19: تأكيد في الصفحة. دايالوج المتصفح لو اتحجب بيخلّي الزرار ميّت.
      if (b.dataset.confirm !== '1') {
        b.dataset.confirm = '1';
        btn.textContent = 'متأكد؟ هيتعمل نسخة .bad والإعدادات ترجع للافتراضي';
        return;
      }
      delete b.dataset.confirm;
      btn.disabled = true;
      try {
        const res = await post('/api/config/rebuild', { confirmed: true });
        if (!res || !res.ok) { b.textContent = 'ماتعملش: ' + ((res && res.why) || 'سبب غير معروف'); btn.disabled = false; return; }
        b.textContent = res.msg || 'اتعمل.';
      } catch (e) { b.textContent = 'مش قادر أوصل للبرنامج: ' + errText(e); btn.disabled = false; }
    });
    b.appendChild(btn);
  } catch (e) {
    b.hidden = false;
    b.textContent = 'مش قادر أتأكد من ملف الإعدادات: ' + errText(e);
  }
}
checkConfigHealth();

// 1.4.32: مفيش زرار رفع صلاحية — البرنامج بيفتح مسؤول دايمًا (مانيفست requireAdministrator).
// فاضل بس تسجيل بدء التشغيل.
const bstartup = $('#bstartup');
if (bstartup) bstartup.addEventListener('click', async () => {
  const box = $('#elevbox'); box.hidden = false; box.textContent = 'بسجّل البرنامج مع بدء ويندوز…';
  bstartup.disabled = true;
  try {
    const r = await fetch('/api/startup/register', { method: 'POST' }).then((x) => x.json());
    box.textContent = r.ok ? 'اتسجّل فعلًا، وقرأت المفتاح بعد الكتابة ولقيته موجود.' : (r.why || 'التسجيل ما ثبتش.');
  } catch (e) { box.textContent = 'مش قادر أكلّم البرنامج: ' + errText(e); }
  bstartup.disabled = false;
});

// ===== 1.3.30: قايمة الملفات — إيه اللي اتمسح وإيه اللي متمسحش =====
let CLEANLIST = null;
let CLEANFILTER = 'all';

function cleanListRow(r) {
  const tr = el('tr');
  const st = el('td', '', ({ deleted: 'اتمسح', failed: 'فشل', skipped: 'اتخطى' })[r.status] || 'غير معروف');
  if (r.status === 'failed') st.style.color = '#ff8a80';
  else if (r.status === 'skipped') st.style.color = '#f0dcb0';
  tr.appendChild(st);
  tr.appendChild(el('td', '', r.name || ''));
  tr.appendChild(el('td', '', r.sizeOk ? fmtG(r.size) : 'مش متقاس'));
  tr.appendChild(el('td', '', r.reason || '—'));
  const td = el('td');
  const sp = el('span', '', r.path || '');
  sp.setAttribute('dir', 'ltr');
  sp.style.fontSize = '11px';
  td.appendChild(sp);
  tr.appendChild(td);
  return tr;
}

function cleanListRender() {
  const box = $('#cleanlistbox');
  const sum = $('#cleanlistsum');
  if (!box || !sum) return;
  box.textContent = '';
  if (!CLEANLIST || !CLEANLIST.ok) {
    sum.textContent = (CLEANLIST && CLEANLIST.why) || 'مفيش قايمة محفوظة لسه.';
    box.textContent = '—';
    $('#cleanlistfilter').hidden = true;
    return;
  }
  if (CLEANLIST.unit) {
    // بند بيتشال كوحدة واحدة: مفيش ملفات بتتسجّل، فمفيش قايمة — والمساحة هي النتيجة.
    const res1 = CLEANLIST.ran === false
      ? ('مقدرتش أنفّذ: ' + (CLEANLIST.reason || 'سبب غير معروف') + '.')
      : ('أُفرغ ' + fmtG(CLEANLIST.freed || 0) + '.');
    sum.textContent = 'البند ده بيتشال كوحدة واحدة، مفيش قايمة ملفات. النتيجة: ' + res1;
    box.textContent = 'القايمة بتتسجّل للبنود اللي بتتشال ملف ملف (السلة والمجلدات المؤقتة).';
    $('#cleanlistfilter').hidden = true;
    return;
  }
  const rows = CLEANLIST.rows || [];
  const f = CLEANFILTER;
  const shown = f === 'all' ? rows : rows.filter((r) => r.status === f);
  const d = (CLEANLIST.counts || {}).deleted || 0;
  const fl = (CLEANLIST.counts || {}).failed || 0;
  const sk = (CLEANLIST.counts || {}).skipped || 0;
  sum.textContent = 'اتمسح ' + d + ' · فشل ' + fl + ' · اتخطى ' + sk
    + ' — آخر تنفيذ: ' + (CLEANLIST.itemName || CLEANLIST.item || '') + ' · ' + (CLEANLIST.at || '')
    + (CLEANLIST.truncated ? (' · القايمة فيها أول ' + CLEANLIST.logged + ' صف من أصل ' + CLEANLIST.total) : '');
  $('#cleanlistfilter').hidden = false;
  if (!shown.length) { box.textContent = 'مفيش صفوف في الفلتر ده.'; return; }
  const t = el('table', 'tbl');
  const hr = el('tr');
  ['الحالة', 'الاسم', 'الحجم', 'السبب', 'المسار'].forEach((h) => hr.appendChild(el('th', '', h)));
  t.appendChild(hr);
  const cap = 800;
  shown.slice(0, cap).forEach((r) => t.appendChild(cleanListRow(r)));
  box.appendChild(t);
  if (shown.length > cap) {
    box.appendChild(el('div', 'note', 'بيتعرض أول ' + cap + ' صف من ' + shown.length + '. احفظ القايمة عشان تشوفهم كلهم في إكسل.'));
  }
}

async function cleanListLoad() {
  try {
    const r = await fetch('/api/clean/results').then((x) => x.json());
    CLEANLIST = r || { ok: false, why: 'رد غير مفهوم من البرنامج' };
  } catch (e) {
    CLEANLIST = { ok: false, why: 'مش قادر أقرا القايمة: ' + errText(e) };
  }
  cleanListRender();
}

document.querySelectorAll('#cleanlistfilter .btn').forEach((b) => b.addEventListener('click', () => {
  CLEANFILTER = b.dataset.f || 'all';
  document.querySelectorAll('#cleanlistfilter .btn').forEach((x) => x.classList.toggle('on', x === b));
  cleanListRender();
}));

$('#bcleanlistsave').addEventListener('click', async () => {
  const b = $('#bcleanlistsave');
  if (b.disabled) return;
  b.disabled = true;
  const old = b.textContent;
  b.textContent = 'بكتب الملف…';
  try {
    const r = await post('/api/clean/save-list', {});
    b.textContent = old;
    b.disabled = false;
    txt('#cleanlistsum', r.ok ? (r.msg || 'اتحفظت.') : ('مقدرتش أحفظ: ' + (r.why || 'سبب غير معروف')));
  } catch (e) {
    b.textContent = old;
    b.disabled = false;
    txt('#cleanlistsum', 'مقدرتش أحفظ: ' + errText(e));
  }
});

/* ===== 1.3.32: هيكل محراب — صف العنوان وعدّاد الصلاحية (6.11) ===== */
const MIH = {
  health: { k: 'الأدوات', t: 'صحة الجهاز', d: 'فحص واحد يقول حالة الجهاز: المعالج والذاكرة والقرص والبطارية. كل رقم مقيس مكتوب جنبه اتقاس منين، واللي مش مقيس بيقول ليه.' },
  advisor: { k: 'الأدوات', t: 'المستشار', d: 'اقتراح واحد في المرة، بسببه وبأثره، ومفيش تنفيذ من غير ضغطة منك.' },
  accel: { k: 'الأدوات', t: 'التسريع', d: 'بنود التسريع: إيه اللي هيتغير، وإيه اللي مش هيتغير، وإزاي ترجع خطوة لورا.' },
  space: { k: 'الأدوات', t: 'المساحة', d: 'مساحة كل قرص، وإيه اللي واخدها، من غير ما يمسح حاجة من نفسه.' },
  clean: { k: 'الأدوات', t: 'التنظيف', d: 'سلة المحذوفات والملفات المؤقتة. يفحص كل مسار قبل ما يمسح، ومش بيحذف حاجة من غير إذنك.' },
  sec: { k: 'الأدوات', t: 'الأمان', d: 'التهديدات اللي Windows Defender سجّلها على الجهاز، وحالة الحماية الأساسية.' },
  tools: { k: 'الأدوات', t: 'التحديثات والفحص', d: 'أدوات البرنامج: التحديث والفحص والتقارير. كل أداة بتفتح لوحدها وبتقول نتيجتها.' },
  install: { k: 'الأدوات', t: 'تثبيت ويندوز', d: 'تجهيز تسطيب ويندوز بخطوات واضحة، وقبل أي خطوة بتشوف إيه اللي هيحصل.' },
  remote: { k: 'الأدوات', t: 'التحكم من الهاتف', d: 'التحكم من الموبايل بكود جلسة، والجلسة بتقفل لوحدها.' },
  autoagent: { k: 'الأدوات', t: 'تشخيص تلقائي', d: 'وكيل يفحص ويشخّص ويقترح، والتنفيذ بموافقتك في كل خطوة.' },
  ai: { k: 'الأدوات', t: 'المحرك المحلي', d: 'موديل مفتوح على جهازك: البرنامج بيدوّر على سيرفر شغال، بيعرض موديلاته، وبيكلّمه من هنا. مفيش حاجة بتطلع من الجهاز.' },
  update: { k: 'الأدوات', t: 'تحديث البرنامج', d: 'النسخة اللي عندك، والنسخة الجديدة لما تبقى موجودة، والتثبيت بضغطة منك.' },
  log: { k: 'الأدوات', t: 'السجل', d: 'كل حدث: إمتى، إيه، والنتيجة. والفلترة فوق الجدول.' },
  approvals: { k: 'الأدوات', t: 'الموافقات', d: 'كل أمر مستني ضغطتك في مكان واحد: نفّذ أو الغِ. البند بيختفي أول ما تخلص منه.' },
};

function mihrabHeader(tab) {
  const m = MIH[tab] || MIH.health;
  const k = $('#hkick'), t = $('#htitle'), d = $('#hdesc');
  if (k) k.textContent = m.k;
  if (t) t.innerHTML = '';
  if (t) { t.appendChild(document.createTextNode(m.t)); const s = el('span', 'dm'); s.setAttribute('aria-hidden', 'true'); t.appendChild(s); }
  if (d) d.textContent = m.d;
  document.title = m.t + ' · رعاية اللاب توب';
}

const hhmm = (d) => String(d.getHours()).padStart(2, '0') + ':' + String(d.getMinutes()).padStart(2, '0');
const gshort = (b) => b >= 1073741824 ? (b / 1073741824).toFixed(0) + ' جيجا' : (b / 1048576).toFixed(0) + ' ميجا';

let SHELL = null;
async function shellPoll() {
  try {
    const r = await fetch('/api/shell');
    const j = await r.json();
    if (!j || !j.ok) return;
    SHELL = j;
    const v = $('#verline');
    if (v) v.textContent = 'الإصدار ' + (j.version || '؟');
    // 1.4.16: كارت الجهاز كان في الشريط الجانبي — اتشال مع التابات.
    // سطر الأرقام فوق هو اللي بيعرض المساحة، فمفيش حاجة تتكرر هنا.
    const live = $('#devlive');
    if (live) live.style.opacity = (typeof j.freeC === 'number') ? '1' : '.35';
    drawSess(j.sess || {});
  } catch (e) { /* الشبكة المحلية مش بترد: الشريط بيفضل على آخر حالة معروفة */ }
}

function drawSess(s) {
  const chip = $('#sesschip'), txt = $('#sesstxt');
  if (!chip || !txt) return;
  if (!s || !s.active) { chip.hidden = true; return; }
  chip.hidden = false;
  if (typeof s.remaining_sec !== 'number') {
    txt.textContent = 'الصلاحية شغالة · الوقت الباقي مش مقروء';
    chip.classList.add('is-soon');
    return;
  }
  const end = new Date(Date.now() + s.remaining_sec * 1000);
  const soon = s.remaining_sec <= 300;
  chip.classList.toggle('is-soon', soon);
  txt.textContent = soon
    ? ('الصلاحية شغالة لحد · ' + hhmm(end) + ' باقي ' + Math.max(0, Math.ceil(s.remaining_sec / 60)) + ' دقايق')
    : ('الصلاحية شغالة لحد ' + hhmm(end));
}

document.querySelectorAll('.tab').forEach((b) => b.addEventListener('click', () => mihrabHeader(b.dataset.tab)));

const bSess = $('#bsessclose');
if (bSess) bSess.addEventListener('click', async () => {
  // 1.4.19: دوسة أولى = تحذير على الزرار نفسه، دوسة تانية = تنفيذ.
  if (busy && bSess.dataset.confirm !== '1') {
    bSess.dataset.confirm = '1';
    bSess.textContent = 'فيه عملية شغالة — دوس تاني عشان تقفلها';
    return;
  }
  delete bSess.dataset.confirm;
  bSess.disabled = true;
  try {
    const r = await post('/api/helper/close');
    if (r && r.ok === false) { chatBubble('مقدرتش أقفل الجلسة: ' + (r.why || r.reason || 'سبب غير معروف'), 'bot', 'err'); }
  } catch (e) {
    chatBubble('مقدرتش أقفل الجلسة: ' + errText(e), 'bot', 'err');
  } finally { bSess.disabled = false; shellPoll(); }
});

mihrabHeader((document.querySelector('.tab.on') || {}).dataset ? document.querySelector('.tab.on').dataset.tab : 'health');
shellPoll();
setInterval(shellPoll, 30000);

// ---- 1.4.3: تحديثات البرامج (winget) — تنفيذ حقيقي مش عرض ----
let wgBusy = false;
async function wgLoad() {
  const box = $('#wgbox');
  if (box) box.textContent = 'بقرا قايمة winget…';
  try {
    const r = await fetch('/api/winget/list').then((x) => x.json());
    if (!r || !r.ok) { if (box) box.textContent = (r && r.why) || 'مقدرتش أقرا قايمة التحديثات.'; return; }
    const items = r.items || [];
    if (box) {
      box.textContent = '';
      if (!items.length) { box.textContent = 'مفيش برنامج محتاج تحديث دلوقتي — دي قراءة من winget على الجهاز.'; return; }
      box.appendChild(el('div', 'note', 'القراءة دي عرض. اللي بيتنفّذ هو زرار «حدّث» جنب كل بند.'));
      items.forEach((it) => {
        const row = el('div', 'row');
        row.style.margin = '4px 0';
        row.appendChild(el('b', '', it.name));
        row.appendChild(el('span', 'note', (it.version || '؟') + ' ← ' + (it.available || '؟')));
        const b = el('button', 'btn sm', 'حدّث');
        b.addEventListener('click', () => wgUpgrade(it.id, b, row));
        row.appendChild(b);
        box.appendChild(row);
      });
    }
  } catch (e) { if (box) box.textContent = 'مقدرتش أقرا قايمة التحديثات: ' + errText(e); }
}
async function wgUpgrade(id, btn, row) {
  if (wgBusy) return;
  wgBusy = true;
  btn.disabled = true;
  btn.textContent = 'بينفّذ…';
  const note = el('div', 'note', 'بينفّذ الترقية… ممكن تاخد دقايق.');
  row.appendChild(note);
  try {
    const r = await postWithTimeout('/api/winget/upgrade', { id: id }, 20 * 60 * 1000);
    if (r && r.updated) {
      note.textContent = 'اتحدّث: ' + (r.before || '؟') + ' ← ' + (r.after || '؟') + '. ' + (r.undo || '');
      btn.textContent = 'اتحدّث';
    } else {
      note.textContent = ((r && r.why) || 'الترقية ما تمّتش') + (r && r.after ? (' — النسخة دلوقتي ' + r.after) : '');
      btn.textContent = 'حدّث';
      btn.disabled = false;
    }
  } catch (e) {
    note.textContent = 'مقدرتش أنفّذ الترقية: ' + errText(e);
    btn.textContent = 'حدّث';
    btn.disabled = false;
  } finally { wgBusy = false; }
}
// 1.4.5: رام الجهاز بتتقرا وقت العرض. لو القراءة مش متاحة بنقول «مش مقروءة»،
// ومفيش أي رقم جهاز مكتوب ثابت في الصفحة.
async function isoRamNote() {
  const box = $('#isoram');
  if (!box) return;
  try {
    const r = await fetch('/api/install/check').then((x) => x.json());
    const ram = r && r.data && typeof r.data.RAM === 'number' ? r.data.RAM : 0;
    if (!ram) { box.textContent = 'الترقية لويندوز ١١ محتاجة ٤ جيجا رام على الأقل. رام جهازك مش مقروءة دلوقتي — مش هكتب رقم مش مقروء.'; return; }
    const gb = ram / 1073741824;
    const enough = gb >= 4;
    box.textContent = 'الترقية لويندوز ١١ محتاجة ٤ جيجا رام على الأقل. رام جهازك ' + gb.toFixed(1) + ' جيجا — ' +
      (enough ? 'فوق الحد، والاختيار ليك بين ١٠ و١١.' : 'أقل من الحد، فالأنسب إنك تفضل على ويندوز ١٠.');
  } catch (e) {
    box.textContent = 'الترقية لويندوز ١١ محتاجة ٤ جيجا رام على الأقل. مقدرتش أقرا رام جهازك — مش هكتب رقم مش مقروء.';
  }
}
const bwglist = $('#bwglist');
if (bwglist) bwglist.addEventListener('click', wgLoad);

// ---- 1.4.3: نسخة ويندوز من غير فلاشة ----
let isoPath = '';
let isoDrive = '';
let isoPoll = null;
function isoMsg(id, t) { const b = $(id); if (b) { b.hidden = !t; b.textContent = t || ''; } }
async function isoOffers() {
  isoMsg('#isomsg', 'بسأل مايكروسوفت عن اللغات…');
  try {
    const r = await fetch('/api/iso/offers?win=10').then((x) => x.json());
    if (!r || !r.ok) {
      isoMsg('#isomsg', ((r && r.why) || 'مقدرتش أجيب اللغات') + ' — تقدر تنزّل النسخة من صفحة مايكروسوفت الرسمية، وبعدها البرنامج يقرا الملف ويتحقق منه.');
      return;
    }
    const sel = $('#isosel');
    if (sel) {
      sel.textContent = '';
      (r.skus || []).forEach((k) => {
        const o = document.createElement('option');
        o.value = k.id;
        o.textContent = k.language;
        if (k.language === 'Arabic') o.selected = true;
        sel.appendChild(o);
      });
    }
    const row = $('#isorow'); if (row) row.hidden = false;
    isoMsg('#isomsg', 'اختار اللغة واضغط «نزّل النسخة».');
  } catch (e) { isoMsg('#isomsg', 'مقدرتش أوصل مايكروسوفت: ' + errText(e)); }
}
async function isoDownload() {
  const sel = $('#isosel');
  const sku = sel ? sel.value : '';
  if (!sku) { isoMsg('#isomsg', 'اختار اللغة الأول.'); return; }
  isoMsg('#isomsg', 'بأطلب رابط التنزيل من مايكروسوفت…');
  try {
    const destEl = $('#isodest');
    const dest = destEl ? destEl.value.trim() : '';
    const r = await post('/api/iso/download', { sku: sku, lang: (sel.options[sel.selectedIndex] || {}).text || '', Dest: dest, Edition: '10' });
    if (!r || !r.ok) {
      isoMsg('#isomsg', ((r && r.why) || 'مقدرتش أبدأ التنزيل') + (r && r.open_page ? ' — افتح الصفحة الرسمية من الزرار فوق.' : ''));
      return;
    }
    isoPath = r.path || '';
    isoMsg('#isomsg', 'التنزيل بدأ. الملف: ' + isoPath + ' (المكان: ' + (r.dir || '') + ')');
    const p = $('#isoprog'); if (p) p.hidden = false;
    if (isoPoll) clearInterval(isoPoll);
    isoPoll = setInterval(isoProgress, 2000);
  } catch (e) { isoMsg('#isomsg', 'مقدرتش أبدأ التنزيل: ' + errText(e)); }
}
async function isoProgress() {
  const p = $('#isoprog');
  try {
    const r = await fetch('/api/iso/progress').then((x) => x.json());
    const st = (r && r.state) || {};
    if (p) {
      const mb = (b) => (Math.round((b || 0) / 1048576) + ' ميجا');
      if (st.active) p.textContent = 'بينزّل: ' + mb(st.got) + ' من ' + (st.total ? mb(st.total) : '؟') + '.';
      else if (st.err) p.textContent = st.err;
      else if (st.done) p.textContent = 'خلص التنزيل: ' + mb(st.got) + '. البصمة sha256: ' + st.sha256;
      else p.textContent = 'مفيش تنزيل جاري.';
    }
    if (st.done && !st.active) {
      if (isoPoll) { clearInterval(isoPoll); isoPoll = null; }
      isoPath = st.path || isoPath;
      const hr = $('#isohashrow'); if (hr) hr.hidden = false;
      const res = $('#isores'); if (res) { res.hidden = false; res.textContent = 'البصمة اللي حسبها البرنامج من الملف: ' + st.sha256 + ' — قارنها بالبصمة المنشورة على صفحة مايكروسوفت.'; }
      const pr = $('#isopreprow'); if (pr) pr.hidden = false;
    }
  } catch (e) { /* poll هادي */ }
}
async function isoCompare() {
  const h = $('#isohash');
  const expect = h ? h.value : '';
  try {
    const r = await fetch('/api/iso/verify?expect=' + encodeURIComponent(expect)).then((x) => x.json());
    const box = $('#isores');
    if (box) {
      box.hidden = false;
      if (!r || !r.ok) { box.textContent = (r && r.why) || 'مقدرتش أقرا الملف.'; return; }
      box.textContent = (r.match ? '✔ ' : '✘ ') + r.match_note + ' البصمة: ' + r.sha256 + ' (' + Math.round((r.size || 0) / 1048576) + ' ميجا).';
    }
  } catch (e) { isoMsg('#isores', 'مقدرتش أقارن: ' + errText(e)); }
}
async function isoPrepare() {
  isoMsg('#isoprepbox', 'بحمّل النسخة كقرص وبفحص توقيع setup.exe…');
  try {
    const r = await post('/api/iso/prepare', { path: isoPath, Confirmed: true });
    if (!r || !r.ok) { isoMsg('#isoprepbox', (r && r.why) || 'مقدرتش أحمّل النسخة.'); return; }
    const p = r.prepare || {};
    isoDrive = p.drive || '';
    isoMsg('#isoprepbox', 'النسخة اتحمّلت كقرص ' + isoDrive + ': · توقيع setup.exe: ' + p.status + ' · الموقّع: ' + p.signer + ' · البناء: ' + p.build);
    const rr = $('#isorunrow'); if (rr) rr.hidden = false;
  } catch (e) { isoMsg('#isoprepbox', 'مقدرتش أحمّل النسخة: ' + errText(e)); }
}
async function isoRun() {
  isoMsg('#isorunbox', 'بشغّل setup…');
  try {
    const r = await post('/api/iso/run', { drive: isoDrive, Confirmed: true });
    if (!r || !r.ok) { isoMsg('#isorunbox', (r && r.why) || 'setup ما اشتغلش.'); return; }
    isoMsg('#isorunbox', 'setup اشتغل. كمّل خطواته على الشاشة — إحنا مش بنعملها بدالك.');
  } catch (e) { isoMsg('#isorunbox', 'setup ما اشتغلش: ' + errText(e)); }
}
const bisolang = $('#bisolang'); if (bisolang) bisolang.addEventListener('click', isoOffers);
// 1.4.5: الافتراضي ويندوز ١٠، فالزرار بيفتح صفحة ١٠ — مش ١١.
const bisoopen = $('#bisoopen'); if (bisoopen) bisoopen.addEventListener('click', () => window.open('https://www.microsoft.com/en-us/software-download/windows10ISO', '_blank'));
const bisodl = $('#bisodl'); if (bisodl) bisodl.addEventListener('click', isoDownload);
const bisocmp = $('#bisocmp'); if (bisocmp) bisocmp.addEventListener('click', isoCompare);
const bisoprep = $('#bisoprep'); if (bisoprep) bisoprep.addEventListener('click', isoPrepare);
const bisorun = $('#bisorun'); if (bisorun) bisorun.addEventListener('click', isoRun);

// 1.4.16: مفيش قائمة جانبية ولا زرار يفتحها — كل الأقسام أزرار في الشات.

// 1.4.57: تاب «الموافقات» — كل أمر مستني ضغطة في مكان واحد.
// البند بيختفي أول ما يتنفّذ أو يتلغي، والقايمة بتتحدّث كل ٥ ثواني وهي مفتوحة.
let apprTimer = null;

async function apprDecide(id, hash, approve) {
  try {
    const r = await fetch('/api/channel/decide', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ID: id, Hash: hash, Approve: !!approve }),
    }).then((x) => x.json());
    if (!r || r.ok !== true) {
      chatBubble((approve ? 'مقدرتش أنفّذ: ' : 'مقدرتش ألغي: ') + ((r && r.why) || 'رد غير متوقع من البرنامج'), 'bot');
    } else {
      chatBubble(approve ? 'اتنفّذ الأمر.' : 'اتلغى الأمر.', 'bot');
    }
  } catch (e) {
    chatBubble('مقدرتش أوصل للبرنامج: ' + errText(e), 'bot');
  }
  apprLoad();
}

async function apprLoad() {
  const box = $('#apprlist');
  if (!box) return;
  let items = [];
  try {
    const r = await fetch('/api/channel/pending').then((x) => x.json());
    items = (r && r.items) || [];
  } catch (e) {
    box.textContent = 'مش قادر أقرا الأوامر المستنية: ' + errText(e);
    return;
  }
  if (!items.length) {
    box.textContent = 'مفيش أوامر مستنية.';
    return;
  }
  box.textContent = '';
  items.forEach((it) => {
    const row = document.createElement('div');
    row.className = 'apprrow';
    const name = document.createElement('div');
    name.className = 'note';
    name.textContent = (it.title || it.cmd || 'أمر') + (it.preview ? ' — ' + it.preview : '');
    row.appendChild(name);
    if (it.content) {
      const det = document.createElement('div');
      det.className = 'note';
      det.textContent = it.content;
      row.appendChild(det);
    }
    const btns = document.createElement('div');
    btns.className = 'row';
    const ok = document.createElement('button');
    ok.className = 'btn';
    ok.textContent = 'نفّذ';
    ok.addEventListener('click', () => apprDecide(it.id, it.hash, true));
    const no = document.createElement('button');
    no.className = 'btn ghost';
    no.textContent = 'إلغاء';
    no.addEventListener('click', () => apprDecide(it.id, it.hash, false));
    btns.appendChild(ok);
    btns.appendChild(no);
    row.appendChild(btns);
    box.appendChild(row);
  });
}

(function apprWire() {
  const b = $('#bapprrefresh');
  if (b) b.addEventListener('click', apprLoad);
  // تحديث دوري بس والتاب مفتوح — مفيش نداءات في الخلفية.
  setInterval(() => {
    const sec = $('#approvals');
    if (sec && !sec.hidden) apprLoad();
  }, 5000);
})();
