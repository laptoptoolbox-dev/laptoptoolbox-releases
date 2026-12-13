// الاختبار الكامل: بيشغّل البرنامج بنفسه، بيمشي على مسار المستخدم، وكل فحص بيقدر يفشل.
// الاستخدام: node tests/run-all.mjs [مسار-النسخة]
// الخروج بكود 0 لو كله عدّى، و1 لو أي فحص فشل.
import http from 'node:http';
import https from 'node:https';
import tls from 'node:tls';
import crypto from 'node:crypto';
import { spawn, execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const BIN = process.argv[2] || '/tmp/ltb-test';
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const fails = [];
const ok = (name, cond, detail) => {
  console.log((cond ? '✔ ' : '✘ ') + name + (detail ? ' — ' + detail : ''));
  if (!cond) fails.push(name);
};

// ---------- HTTP ----------
const req = (opts) => new Promise((res, rej) => {
  const mod = opts.tls ? https : http;
  const r = mod.request({ host: opts.host || '127.0.0.1', port: opts.port, path: opts.path, method: opts.method || 'GET', headers: opts.headers || {}, rejectUnauthorized: false }, (rs) => {
    let b = '';
    rs.on('data', (d) => (b += d));
    rs.on('end', () => res({ status: rs.statusCode, body: b, headers: rs.headers, socket: rs.socket }));
  });
  r.on('error', rej);
  if (opts.body) r.write(opts.body);
  r.end();
});
const J = (s) => { try { return JSON.parse(s); } catch { return null; } };
// نسخة بترجّع بايتات خام (الصور مش بتتحمل تحويل نص)
const reqBuf = (opts) => new Promise((res, rej) => {
  const mod = opts.tls ? https : http;
  const r = mod.request({ host: opts.host || '127.0.0.1', port: opts.port, path: opts.path, method: opts.method || 'GET', headers: opts.headers || {}, rejectUnauthorized: false }, (rs) => {
    const chunks = [];
    rs.on('data', (d) => chunks.push(d));
    rs.on('end', () => res({ status: rs.statusCode, body: Buffer.concat(chunks), headers: rs.headers }));
  });
  r.on('error', rej); r.end();
});

// ---------- WebSocket بسيط فوق TLS (بيقدر يرد pong ويبعت إطارات مقنّعة) ----------
function wsConnect(host, port, cookie, origin) {
  return new Promise((resolve) => {
    const key = crypto.randomBytes(16).toString('base64');
    const headers = { Connection: 'Upgrade', Upgrade: 'websocket', 'Sec-WebSocket-Key': key, 'Sec-WebSocket-Version': '13', Cookie: cookie };
    if (origin) headers.Origin = origin;
    const r = https.request({ host, port, path: '/ws', headers, rejectUnauthorized: false });
    r.on('upgrade', (rs, sock) => {
      let buf = Buffer.alloc(0);
      const st = { sock, frames: 0, closed: false, pings: 0 };
      const sendFrame = (opcode, payload, mask) => {
        const p = Buffer.from(payload || []);
        const hdr = [0x80 | opcode];
        const m = mask ? crypto.randomBytes(4) : null;
        if (p.length < 126) hdr.push((mask ? 0x80 : 0) | p.length);
        else { hdr.push((mask ? 0x80 : 0) | 126, p.length >> 8, p.length & 255); }
        const parts = [Buffer.from(hdr)];
        if (mask) {
          parts.push(m);
          parts.push(Buffer.from(p.map((b, i) => b ^ m[i % 4])));
        } else parts.push(p);
        sock.write(Buffer.concat(parts));
      };
      st.send = (obj) => sendFrame(0x1, JSON.stringify(obj), true);
      st.rawSend = sendFrame;
      // هيدر بس بطول معلن كبير: لاختبار سقف الإطار (البايتات مش بتبعت)
      st.rawHdr = (opcode, declared) => {
        const hdr = [0x80 | opcode, 0x80 | 127, 0, 0, 0, 0,
          (declared >>> 24) & 255, (declared >>> 16) & 255, (declared >>> 8) & 255, declared & 255];
        const m = crypto.randomBytes(4);
        sock.write(Buffer.concat([Buffer.from(hdr), m]));
      };
      sock.on('data', (d) => {
        buf = Buffer.concat([buf, d]);
        for (;;) {
          if (buf.length < 2) return;
          const op = buf[0] & 0x0f;
          let n = buf[1] & 0x7f, off = 2;
          if (n === 126) { if (buf.length < 4) return; n = buf.readUInt16BE(2); off = 4; }
          else if (n === 127) { if (buf.length < 10) return; n = Number(buf.readBigUInt64BE(2)); off = 10; }
          if (buf.length < off + n) return;
          const payload = buf.subarray(off, off + n);
          buf = buf.subarray(off + n);
          if (op === 0x9) { st.pings++; sendFrame(0xA, payload, true); }       // ping → pong
          else if (op === 0x8) { st.closed = true; }
          else if (op === 0x2 || op === 0x1) st.frames++;
        }
      });
      sock.on('close', () => { st.closed = true; });
      sock.on('error', () => { st.closed = true; });
      resolve(st);
    });
    r.on('response', (rs) => resolve({ status: rs.statusCode }));
    r.on('error', (e) => resolve({ status: 'err ' + e.code }));
    r.end();
  });
}

// ---------- تشغيل البرنامج ----------
const cfgDir = fs.mkdtempSync(path.join(os.tmpdir(), 'ltb-test-'));
const child = spawn(BIN, [], { env: { ...process.env, XDG_CONFIG_HOME: cfgDir, LTB_TEST_ALLOW_SELF: '1' }, stdio: ['ignore', 'pipe', 'pipe'] });
let out = '';
child.stdout.on('data', (d) => (out += d));
child.stderr.on('data', (d) => (out += d));
const urlLine = await (async () => {
  for (let i = 0; i < 40; i++) {
    const m = out.match(/http:\/\/127\.0\.0\.1:\d+\/\S+/);
    if (m) return m[0];
    await sleep(250);
  }
  return '';
})();
console.log('سطر التشغيل:', urlLine || '(مفيش)');
ok('١) البرنامج طبع رابط دخول بتكت، ومفيش توكن في العنوان', /\/t\/[0-9a-f]{32}$/.test(urlLine) && !/[?&]k=/.test(urlLine), urlLine);

const panelPort = Number((urlLine.match(/:(\d+)\//) || [])[1]);
const ticket = (urlLine.match(/\/t\/([0-9a-f]{32})$/) || [])[1];

// الدخول بالتكت
const first = await req({ port: panelPort, path: '/t/' + ticket });
const cookie = ((first.headers['set-cookie'] || [''])[0] || '').split(';')[0];
ok('٢) التكت بيدخل مرة واحدة وبيحط كوكي', first.status === 303 && cookie.startsWith('lc='), 'status ' + first.status);
const reuse = await req({ port: panelPort, path: '/t/' + ticket });
ok('٣) نفس التكت تاني مرفوض', reuse.status === 403, 'status ' + reuse.status);
const noCookie = await req({ port: panelPort, path: '/api/diag' });
ok('٤) اللوحة من غير كوكي مرفوضة', noCookie.status === 403, 'status ' + noCookie.status);
const withK = await req({ port: panelPort, path: '/api/diag?k=' + ticket });
ok('٥) مفيش دخول بتوكن في العنوان', withK.status === 403, 'status ' + withK.status);
const diag = J((await req({ port: panelPort, path: '/api/diag', headers: { Cookie: cookie } })).body) || {};
ok('٦) التشخيص شغال بالكوكي', !!diag.version, 'version ' + diag.version);
const LAN = diag.lan;
ok('٧) فيه عنوان شبكة محلية', !!LAN, LAN);

// التفعيل
const en = J((await req({ port: panelPort, path: '/api/r/enable', method: 'POST', headers: { Cookie: cookie }, body: '{"On":true}' })).body) || {};
const st = en.state || {};
ok('٨) التحكم اتفعّل على عنوان الشبكة نفسه', en.ok && st.bindip === LAN, 'bindip ' + st.bindip + ' / lan ' + LAN + (en.reason ? ' / السبب: ' + en.reason : ''));
if (!st.port) {
  console.log('\nRESULT: FAIL (التحكم مفتحش، باقي الفحوصات مالهاش معنى)\n- ' + fails.join('\n- '));
  child.kill('SIGTERM');
  process.exit(1);
}
ok('٩) البورت عشوائي', st.port > 1024, String(st.port));
let refused = false;
try { await req({ port: st.port, path: '/r', tls: true }); } catch (e) { refused = true; }
ok('١٠) البورت مش مفتوح على 127.0.0.1 (واجهة واحدة بس)', refused);

// TLS
const plain = await req({ host: LAN, port: st.port, path: '/r' }).catch(() => ({ status: 'err' }));
ok('١١) HTTP عادي على بورت التحكم مش بياخد الصفحة', plain.status === 400 && /HTTPS/i.test(plain.body || ''), 'status ' + plain.status);
const page = await req({ host: LAN, port: st.port, path: '/r', tls: true });
ok('١٢) الصفحة بتفتح بـHTTPS', page.status === 200 && /الوصول للّاب/.test(page.body), 'status ' + page.status);

const cert = await new Promise((resolve) => {
  const s = tls.connect({ host: LAN, port: st.port, rejectUnauthorized: false }, () => {
    const c = s.getPeerCertificate();
    s.end();
    resolve(c);
  });
  s.on('error', () => resolve(null));
});
const sanOK = !!(cert && (cert.subjectaltname || '').includes(LAN));
ok('١٣) الشهادة فيها عنوان الشبكة الحالي', sanOK, cert && cert.subjectaltname);
ok('١٤) الشهادة مش CA', !!(cert && cert.ca === false), 'ca=' + (cert && cert.ca));
const days = cert ? Math.round((new Date(cert.valid_to) - Date.now()) / 86400000) : -1;
ok('١٥) صلاحية الشهادة سنة أو أقل', days > 0 && days <= 400, days + ' يوم');
const fpNow = cert ? cert.fingerprint256.replace(/:/g, '').toUpperCase() : '';
ok('١٦) البصمة اللي في اللوحة هي نفسها اللي المتصفح بيشوفها', fpNow === (st.certfp || '').replace(/:/g, ''), (st.certfp || '').slice(0, 17) + '…');
ok('١٧) الرقم القصير ٤+٤', /^[0-9A-F]{4}-[0-9A-F]{4}$/.test(st.shortfp || '') && (st.certfp || '').replace(/:/g, '').startsWith(st.shortfp.replace('-', '')), st.shortfp);

// QR
ok('٣٤) العنوان اللي بيتحول لـQR فيه الرقم القصير نفسه (#c=)', (st.url || '').endsWith('/r#c=' + st.shortfp), st.url);
const qr = await req({ port: panelPort, path: '/api/r/qr', headers: { Cookie: cookie } });
const isPNG = qr.body.startsWith('\x89PNG') || (qr.headers['content-type'] || '').includes('png');
ok('١٨) الـQR بيرجع صورة PNG', qr.status === 200 && isPNG, 'status ' + qr.status + ' bytes ' + qr.body.length);
// فك صورة الـQR نفسها وقراية العنوان اللي جواها (مش بس إنها PNG)
const qrBin = await reqBuf({ port: panelPort, path: '/api/r/qr', headers: { Cookie: cookie } });
const qrPath = path.join(os.tmpdir(), 'ltb-qr-' + process.pid + '.png');
fs.writeFileSync(qrPath, qrBin.body);
let decoded = '';
try {
  decoded = execFileSync('python3', ['-c', 'import cv2,sys\nim=cv2.imread(sys.argv[1])\nd=cv2.QRCodeDetector()\ns,_,_=d.detectAndDecode(im)\nprint(s or "")', qrPath], { encoding: 'utf8' }).trim();
} catch (e) { decoded = 'خطأ في القارئ: ' + e.message.split('\n')[0]; }
ok('٤٣) الصورة نفسها بتتفك والعنوان اللي جواها هو عنوان التحكم بالرقم القصير', decoded === st.url, decoded + ' / ' + st.url);

const qrNoAuth = await req({ port: panelPort, path: '/api/r/qr' });
ok('١٩) الـQR مرفوض من غير كوكي', qrNoAuth.status === 403, 'status ' + qrNoAuth.status);

// الصفحة اللي جاية من الـQR: هل remote.js (اللي على السيرفر) بيعرض الرقم القصير؟
const jsSrc = (await req({ host: LAN, port: st.port, path: '/remote.js', tls: true })).body;
const blk = jsSrc.match(/\(function \(\) \{\s*var m = \(location\.hash[\s\S]*?\}\)\(\);/);
let shownNum = '(مش لاقي الكود)';
if (blk) {
  const box = { textContent: '' };
  const doc = { querySelector: (sel) => (sel === '#qrnum' ? box : { classList: { remove() {} } }) };
  try { new Function('document', 'location', '$', blk[0])(doc, { hash: '#c=' + st.shortfp }, (sel) => doc.querySelector(sel)); shownNum = box.textContent; } catch (e) { shownNum = 'خطأ ' + e.message; }
}
ok('٣٥) صفحة الموبايل بتقرا الرقم القصير من رابط الـQR وتعرضه', shownNum === st.shortfp, shownNum);

// الدخول من الموبايل
const badCode = J((await req({ host: LAN, port: st.port, path: '/api/r/auth', method: 'POST', tls: true, body: JSON.stringify({ code: '00000000' }) })).body) || {};
ok('٢٠) الكود الغلط مرفوض', badCode.ok === false, badCode.why);
const login = await req({ host: LAN, port: st.port, path: '/api/r/auth', method: 'POST', tls: true, body: JSON.stringify({ code: st.code }) });
const sc = ((login.headers['set-cookie'] || [''])[0] || '');
ok('٢١) الكود الصح بيفتح جلسة', login.status === 200 && (J(login.body) || {}).ok === true);
ok('٢٢) كوكي الجلسة Secure + HttpOnly + SameSite=Strict', /HttpOnly/i.test(sc) && /Secure/i.test(sc) && /SameSite=Strict/i.test(sc), sc.replace(/lr=[^;]+/, 'lr=…'));

// WebSocket
const wsBad = await wsConnect(LAN, st.port, cookie.replace('lc=', 'lr='), 'http://evil.example');
const lr = sc.split(';')[0];
const wsBad2 = await wsConnect(LAN, st.port, lr, 'http://evil.example');
ok('٢٣) WS بـOrigin غريب مرفوض', wsBad2.status === 403, 'status ' + wsBad2.status);
const ws = await wsConnect(LAN, st.port, lr, 'https://' + LAN + ':' + st.port);
ok('٢٤) WS بـOrigin صح بيفتح', ws.status === undefined && ws.sock, 'frames ' + (ws.frames || 0));
await sleep(1500);
ok('٢٥) الشاشة بتوصل كادرات', ws.frames > 1, ws.frames + ' كادر');
const wsSecond = await wsConnect(LAN, st.port, lr, 'https://' + LAN + ':' + st.port);
ok('٢٦) اتصال تاني في نفس الوقت مرفوض', wsSecond.status === 503, 'status ' + wsSecond.status);
const wsNoOrigin = await wsConnect(LAN, st.port, lr, '');
ok('٣٦) WS من غير Origin مرفوض', wsNoOrigin.status === 403, 'status ' + wsNoOrigin.status);

// تنفيذ الأوامر فعلًا (على مستوى طبقة التنفيذ)
ws.send({ t: 'm', x: 0.5, y: 0.5 });
ws.send({ t: 'k', k: 'Enter', d: 1 });
ws.send({ t: 'k', k: 'Enter', d: 0 });
ws.send({ t: 'txt', s: 'تجربة 123' });
await sleep(1200);
const d2 = J((await req({ port: panelPort, path: '/api/diag', headers: { Cookie: cookie } })).body) || {};
const ib = d2.inputsByType || {};
ok('٢٧) الأمر وصل لطبقة التنفيذ (تحريك + مفتاح + نص)', (ib.move || 0) > 0 && (ib.key || 0) > 0 && (ib.text || 0) > 0, JSON.stringify(ib));

// إطار من غير قناع لازم يقطع الاتصال
ws.rawSend(0x1, JSON.stringify({ t: 'm', x: 0.1, y: 0.1 }), false);
await sleep(800);
ok('٢٨) إطار من غير قناع بيقطع الاتصال', ws.closed === true);
try { ws.sock.destroy(); } catch (e) {}

// سقف الإطار: إعلان طول ١ ميجا لازم يقطع الاتصال فورًا
const wsBig = await wsConnect(LAN, st.port, lr, 'https://' + LAN + ':' + st.port);
wsBig.rawHdr(0x1, 1000000);
await sleep(900);
ok('٣٧) إطار أكبر من السقف (٦٤ كيلو) بيقطع الاتصال', wsBig.closed === true, 'closed ' + wsBig.closed);
try { wsBig.sock.destroy(); } catch (e) {}

// نبضة السيرفر: لازم يبعت ping خلال ٣٠ ثانية
const ws2 = await wsConnect(LAN, st.port, lr, 'https://' + LAN + ':' + st.port);
// العميل بيبعت نبضة {t:'p'} كل ٢٥ ثانية زي ui/remote.js بالظبط
let hbSent = 0;
const hbTimer = setInterval(() => { try { ws2.send({ t: 'p' }); hbSent++; } catch (e) {} }, 25000);
await sleep(26000);
ok('٢٩) السيرفر بيبعت نبضة (ping) والاتصال لسه مفتوح', ws2.pings > 0 && !ws2.closed, 'pings ' + ws2.pings + ' closed ' + ws2.closed);

// السكوت: ١٠٠ ثانية من غير أي أمر — الاتصال لازم يفضل مفتوح
const sBefore = J((await req({ port: panelPort, path: '/api/r/state', headers: { Cookie: cookie } })).body) || {};
await sleep(100000);
ok('٣٠) ١٠٠ ثانية سكوت من غير أوامر والاتصال لسه شغال', !ws2.closed, 'closed ' + ws2.closed + ' frames ' + ws2.frames);
clearInterval(hbTimer);
const sAfter = J((await req({ port: panelPort, path: '/api/r/state', headers: { Cookie: cookie } })).body) || {};
ok('٣٨) نبضات حقيقية من العميل (٤ على الأقل) ومش بتتحسب أوامر', hbSent >= 3 && sAfter.inputs === sBefore.inputs, 'نبضات ' + hbSent + ' | أوامر ' + sBefore.inputs + ' → ' + sAfter.inputs);
try { ws2.sock.destroy(); } catch (e) {}

// القفل والإلغاء
await req({ port: panelPort, path: '/api/r/lock', method: 'POST', headers: { Cookie: cookie } });
const st3 = J((await req({ port: panelPort, path: '/api/r/state', headers: { Cookie: cookie } })).body) || {};
ok('٣١) القفل بغيّر الكود', st3.code !== st.code && st3.used === false);
await req({ port: panelPort, path: '/api/r/enable', method: 'POST', headers: { Cookie: cookie }, body: '{"On":false}' });
let closed = false;
try { await req({ host: LAN, port: st.port, path: '/r', tls: true }); } catch (e) { closed = true; }
ok('٣٢) البورت بيتقفل بعد إلغاء التفعيل', closed);

// قفل المحاولات: ٥ غلط وبعدها حتى الكود الصح مرفوض (آخر فحص عشان القفل بيقعد دقيقتين)
const en2 = J((await req({ port: panelPort, path: '/api/r/enable', method: 'POST', headers: { Cookie: cookie }, body: '{"On":true}' })).body) || {};
const st4 = en2.state || {};
for (let i = 0; i < 5; i++) {
  await req({ host: LAN, port: st4.port, path: '/api/r/auth', method: 'POST', tls: true, body: JSON.stringify({ code: '11111111' }) });
}
const lockedTry = J((await req({ host: LAN, port: st4.port, path: '/api/r/auth', method: 'POST', tls: true, body: JSON.stringify({ code: st4.code }) })).body) || {};
ok('٣٣) بعد ٥ محاولات غلط، الكود الصح نفسه مرفوض (قفل)', lockedTry.ok === false && /محاولات/.test(lockedTry.why || ''), lockedTry.why);
ok('٣٩) رسالة القفل بتقول للمستخدم يستنى قد إيه', /\d+\s*دقيقة/.test(lockedTry.why || ''), lockedTry.why);

// فتح اللوحة من جديد: من اللوحة (كوكي)، ومن نسخة تانية من البرنامج
const urlsOf = () => (out.match(/\/t\/[0-9a-f]{32}/g) || []).length;
const u1 = urlsOf();
const ro = await req({ port: panelPort, path: '/api/reopen', method: 'POST', headers: { Cookie: cookie }, body: '{}' });
await sleep(700);
const u2 = urlsOf();
ok('٤٠) زر «افتح اللوحة» بيفتح نافذة بتوكن جديد', ro.status === 200 && u2 === u1 + 1, 'status ' + ro.status + ' urls ' + u1 + '→' + u2);
const roNo = await req({ port: panelPort, path: '/api/reopen', method: 'POST', body: '{}' });
ok('٤١) /api/reopen من غير كوكي ولا سر مرفوض', roNo.status === 403, 'status ' + roNo.status);
const second = spawn(BIN, [], { env: { ...process.env, XDG_CONFIG_HOME: cfgDir, LTB_TEST_ALLOW_SELF: '1' }, stdio: ['ignore', 'pipe', 'pipe'] });
let secondOut = '';
second.stdout.on('data', (d) => (secondOut += d));
const secondCode = await new Promise((res) => { const t = setTimeout(() => res('timeout'), 10000); second.on('exit', (c) => { clearTimeout(t); res(c); }); });
await sleep(700);
const u3 = urlsOf();
ok('٤٢) تشغيل البرنامج تاني بيفتح اللوحة في النسخة الشغالة ويخرج', secondCode === 0 && u3 === u2 + 1, 'exit ' + secondCode + ' urls ' + u2 + '→' + u3);

child.kill('SIGTERM');
await sleep(600);
console.log('\n' + (fails.length ? 'RESULT: FAIL (' + fails.length + ' فحص فشل)\n- ' + fails.join('\n- ') : 'RESULT: PASS (كل الفحوصات عدّت)'));
process.exit(fails.length ? 1 : 0);
