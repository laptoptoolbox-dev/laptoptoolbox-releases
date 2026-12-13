// اختبار من الآخر للآخر بكروم حقيقي على عنوان الشبكة (مش 127.0.0.1):
//  ١) من غير تجاهل الشهادة: المتصفح لازم يعرض تحذير الشهادة (ده اللي المستخدم بيشوفه أول مرة)
//  ٢) بتجاهل الشهادة: الدخول بالكود، شاشة التحكم، كادرات، أمر بيوصل لطبقة التنفيذ
//  ٣) ١٠٠ ثانية سكوت من غير أوامر والاتصال لازم يفضل شغال
//  ٤) قطع الاتصال من الصفحة → لازم يرجع لوحده من غير شاشة كود
// الاستخدام: node tests/e2e.mjs [مسار-النسخة]
import http from 'node:http';
import net from 'node:net';
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const BIN = process.argv[2] || '/tmp/ltb-test';
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const fails = [];
const ok = (n, c, d) => { console.log((c ? '✔ ' : '✘ ') + n + (d ? ' — ' + d : '')); if (!c) fails.push(n); };
const J = (s) => { try { return JSON.parse(s); } catch { return null; } };
const req = (o) => new Promise((res, rej) => {
  const r = http.request({ host: '127.0.0.1', port: o.port, path: o.path, method: o.method || 'GET', headers: o.headers || {} }, (rs) => {
    let b = ''; rs.on('data', (d) => (b += d)); rs.on('end', () => res({ status: rs.statusCode, body: b, headers: rs.headers }));
  });
  r.on('error', rej); if (o.body) r.write(o.body); r.end();
});

// ---------- تشغيل البرنامج ----------
const cfgDir = fs.mkdtempSync(path.join(os.tmpdir(), 'ltb-e2e-'));
const app = spawn(BIN, [], { env: { ...process.env, XDG_CONFIG_HOME: cfgDir, LTB_TEST_ALLOW_SELF: '1' }, stdio: ['ignore', 'pipe', 'pipe'] });
let out = '';
app.stdout.on('data', (d) => (out += d));
app.stderr.on('data', (d) => (out += d));
let url = '';
for (let i = 0; i < 40; i++) {
  const m = out.match(/http:\/\/127\.0\.0\.1:\d+\/\S+/);
  if (m) { url = m[0]; break; }
  await sleep(250);
}
const panelPort = Number((url.match(/:(\d+)\//) || [])[1]);
const ticket = (url.match(/\/t\/([0-9a-f]{32})$/) || [])[1];
const f = await req({ port: panelPort, path: '/t/' + ticket });
const cookie = ((f.headers['set-cookie'] || [''])[0] || '').split(';')[0];
const diag = J((await req({ port: panelPort, path: '/api/diag', headers: { Cookie: cookie } })).body) || {};
const LAN = diag.lan;
const en = J((await req({ port: panelPort, path: '/api/r/enable', method: 'POST', headers: { Cookie: cookie }, body: '{"On":true}' })).body) || {};
const st = en.state || {};
if (!st.port) { console.log('RESULT: FAIL (التحكم مفتحش: ' + (en.reason || '؟') + ')'); app.kill('SIGTERM'); process.exit(1); }
const PAGE = 'https://' + LAN + ':' + st.port + '/r';
// نفس العنوان اللي بيتحول لـQR (فيه الرقم القصير) — ده اللي الموبايل بيفتحه بعد المسح
const QRPAGE = st.url || PAGE;
console.log('الصفحة:', PAGE);

// ---------- بروكسي محلي ----------
// عشان نقدر نقطع الاتصال فعلًا (زي ما الواي فاي بيقطع على الموبايل) من غير ما نلمس البرنامج:
// كروم بيعدي من البروكسي ده، ولما نقطع السوكيتات الصفحة بتفقد الاتصال بجد وبعدين بترجع لوحدها.
function startProxy(targetHost, targetPort) {
  const socks = new Set();
  const srv = net.createServer((c) => {
    let head = Buffer.alloc(0);
    const onData = (d) => {
      head = Buffer.concat([head, d]);
      const i = head.indexOf('\r\n\r\n');
      if (i < 0) return;
      c.removeListener('data', onData);
      const m = head.subarray(0, i).toString().split('\r\n')[0].match(/^CONNECT\s+(\S+):(\d+)/i);
      if (!m) { try { c.end('HTTP/1.1 400 Bad\r\n\r\n'); } catch (e) {} return; }
      const u = net.connect(Number(m[2]), m[1].replace(/^\[|\]$/g, ''), () => {
        try { c.write('HTTP/1.1 200 Connection established\r\n\r\n'); } catch (e) {}
        const rest = head.subarray(i + 4);
        if (rest.length) u.write(rest);
        c.pipe(u); u.pipe(c);
      });
      socks.add(c); socks.add(u);
      c.on('error', () => {}); u.on('error', () => {});
      const kill = () => { try { c.destroy(); } catch (e) {} try { u.destroy(); } catch (e) {} socks.delete(c); socks.delete(u); };
      c.on('close', kill); u.on('close', kill);
    };
    c.on('data', onData);
    c.on('error', () => {});
  });
  return new Promise((res) => {
    srv.listen(0, '127.0.0.1', () => res({
      port: srv.address().port,
      cut: () => { for (const s of [...socks]) { try { s.destroy(); } catch (e) {} } socks.clear(); return socks.size; },
      count: () => socks.size,
    }));
  });
}

// ---------- كروم ----------
function launchChrome(extra) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'chrome-'));
  const port = 9500 + Math.floor(Math.random() * 400);
  const p = spawn('google-chrome', ['--headless=new', '--no-sandbox', '--disable-gpu', '--hide-scrollbars',
    '--user-data-dir=' + dir, '--window-size=412,900', '--remote-debugging-port=' + port, ...extra, 'about:blank'], { stdio: 'ignore' });
  return { proc: p, port, dir };
}
const cdpGet = (port, p) => new Promise((res, rej) => {
  const r = http.request({ port, path: p }, (rs) => { let b = ''; rs.on('data', (d) => (b += d)); rs.on('end', () => res(b)); });
  r.on('error', rej); r.end();
});
async function attach(port) {
  let list = null;
  for (let i = 0; i < 40; i++) {
    try { list = J(await cdpGet(port, '/json/list')); } catch (e) {}
    if (list && list.length) break;
    await sleep(250);
  }
  if (!list || !list.length) return null;
  const ws = new WebSocket(list[0].webSocketDebuggerUrl);
  await new Promise((res, rej) => { ws.onopen = res; ws.onerror = rej; });
  let id = 0; const wait = new Map();
  ws.onmessage = (ev) => { const m = JSON.parse(ev.data); if (m.id && wait.has(m.id)) { wait.get(m.id)(m); wait.delete(m.id); } };
  const send = (method, params = {}) => new Promise((res) => { const i = ++id; wait.set(i, res); ws.send(JSON.stringify({ id: i, method, params })); });
  const ev = async (expr) => { const r = await send('Runtime.evaluate', { expression: expr, awaitPromise: true, returnByValue: true }); return r.result && r.result.result ? r.result.result.value : undefined; };
  await send('Page.enable'); await send('Runtime.enable');
  return { ws, send, ev };
}

// ---------- ١) مسار تحذير الشهادة ----------
const cA = launchChrome([]);
const A = await attach(cA.port);
const navA = await A.send('Page.navigate', { url: PAGE });
await sleep(2500);
const locA = await A.ev('location.href');
const titleA = await A.ev('document.title');
const bodyA = await A.ev('document.body ? document.body.innerText.slice(0,200) : ""');
const interstitial = /^chrome-error:/.test(String(locA)) || /Privacy|خصوصية|ERR_CERT/i.test(String(bodyA) + String(titleA)) || !!(navA.result && navA.result.errorText);
ok('١) كروم بيعرض تحذير الشهادة أول مرة (من غير تجاهل)', interstitial, 'loc=' + locA + ' err=' + ((navA.result && navA.result.errorText) || ''));
try { A.ws.close(); } catch (e) {}
try { cA.proc.kill('SIGKILL'); } catch (e) {}

// ---------- ٢) المسار الكامل بتجاهل الشهادة (زي ما المستخدم بيعمل Proceed) ----------
const proxy = await startProxy(LAN, st.port);
const cB = launchChrome(['--ignore-certificate-errors', '--proxy-server=http://127.0.0.1:' + proxy.port]);
const B = await attach(cB.port);
await B.send('Page.navigate', { url: QRPAGE });
await sleep(2500);
const qrNum = await B.ev("document.querySelector('#qrnum') ? document.querySelector('#qrnum').textContent : ''");
ok('٢-ب) الصفحة اللي جاية من الـQR بتعرض الرقم القصير', qrNum === st.shortfp, qrNum + ' / ' + st.shortfp);
const has = await B.ev("!!document.querySelector('#code') && !!document.querySelector('#go')");
ok('٢) صفحة الدخول ظهرت', has);
const hint = await B.ev("document.body.innerText.includes('Advanced') || document.body.innerText.includes('Proceed')");
ok('٣) الصفحة بتقول للمستخدم يعمل إيه مع تحذير الشهادة', hint);
await B.ev("document.querySelector('#code').value='123456'; document.querySelector('#go').click();");
await sleep(400);
const e6 = await B.ev("document.querySelector('#err').textContent");
ok('٤) كود ٦ أرقام مرفوض من الصفحة', /٨/.test(String(e6)), e6);
await B.ev("document.querySelector('#code').value='" + st.code + "'; document.querySelector('#err').textContent=''; document.querySelector('#go').click();");
let state = '', shown = false;
for (let i = 0; i < 25; i++) {
  await sleep(300);
  shown = await B.ev("!document.querySelector('#remote').classList.contains('hide')");
  state = await B.ev("document.querySelector('#state') ? document.querySelector('#state').textContent : ''");
  if (shown && state === 'متصل') break;
}
ok('٥) الدخول بالكود الصح فتح شاشة التحكم والاتصال «متصل»', shown && state === 'متصل', 'state=' + state);
const f1 = await B.ev("document.querySelector('#cv').width + 'x' + document.querySelector('#cv').height");
await sleep(1500);
const f2 = await B.ev("document.querySelector('#cv').width + 'x' + document.querySelector('#cv').height");
ok('٦) الشاشة بتوصل (الكانفس اتظبط)', /\d+x\d+/.test(String(f1)), f1);
const before = J((await req({ port: panelPort, path: '/api/diag', headers: { Cookie: cookie } })).body) || {};
await B.ev("document.querySelector('#rclick').click();");
await sleep(1200);
const after = J((await req({ port: panelPort, path: '/api/diag', headers: { Cookie: cookie } })).body) || {};
const ib = after.inputsByType || {};
ok('٧) أمر من الصفحة وصل لطبقة التنفيذ', (ib.buttonDown || 0) > 0, JSON.stringify(ib));

// ---------- ٣) السكوت ----------
console.log('… هستنى ١٠٠ ثانية من غير أي أمر');
await sleep(100000);
const state2 = await B.ev("document.querySelector('#state') ? document.querySelector('#state').textContent : ''");
const stillRemote = await B.ev("!document.querySelector('#remote').classList.contains('hide')");
ok('٨) بعد ١٠٠ ثانية سكوت الاتصال لسه شغال', stillRemote && state2 === 'متصل', 'state=' + state2);

// ---------- ٤) الرجوع التلقائي بعد قطع الاتصال ----------
// قطع حقيقي للسوكيت (زي ما الواي فاي بيقطع): بنقطع الاتصال من البروكسي اللي كروم ماشي عليه
const had = proxy.count();
proxy.cut();
let sawRetry = false, stCut = '';
for (let i = 0; i < 25; i++) {
  await sleep(300);
  stCut = await B.ev("document.querySelector('#state') ? document.querySelector('#state').textContent : ''");
  if (/بحاول|مشكلة/.test(String(stCut))) { sawRetry = true; break; }
}
let back = false, st3 = '';
for (let i = 0; i < 40; i++) {
  await sleep(500);
  st3 = await B.ev("document.querySelector('#state') ? document.querySelector('#state').textContent : ''");
  const onRemote = await B.ev("!document.querySelector('#remote').classList.contains('hide')");
  if (onRemote && st3 === 'متصل') { back = true; break; }
}
ok('٩) الاتصال اتقطع فعلًا ورجع لوحده من غير شاشة كود', had > 0 && sawRetry && back, 'سوكيتات ' + had + ' قطع=' + stCut + ' رجع=' + st3);

try { B.ws.close(); } catch (e) {}
try { cB.proc.kill('SIGKILL'); } catch (e) {}
await req({ port: panelPort, path: '/api/r/enable', method: 'POST', headers: { Cookie: cookie }, body: '{"On":false}' }).catch(() => {});
app.kill('SIGTERM');
await sleep(500);
console.log('\n' + (fails.length ? 'RESULT: FAIL (' + fails.length + ' فحص فشل)\n- ' + fails.join('\n- ') : 'RESULT: PASS (كل الفحوصات عدّت)'));
process.exit(fails.length ? 1 : 0);
