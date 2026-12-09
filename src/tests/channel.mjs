// قناة أوامر أنيس: اختبار على نفس المسار اللي المستخدم بيمشي عليه.
// بيشغّل البرنامج الحقيقي، بيوقّع أمر بمفتاح الاختبار، بيبعته على موضوع ntfy
// الحقيقي، وبيستنى البرنامج نفسه ينفّذه ويبعت النتيجة. أي فحص هنا يقدر يفشل.
// الاستخدام: node tests/channel.mjs [مسار-النسخة] [مسار-المفتاح]
import http from 'node:http';
import crypto from 'node:crypto';
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const BIN = process.argv[2] || '/tmp/ltb-test';
const KEYFILE = process.argv[3] || process.env.LTB_KEY || '';
if (!KEYFILE) {
  console.error('لازم مسار مفتاح التوقيع: node tests/channel.mjs <النسخة> <المفتاح>');
  process.exit(1);
}
// الموضوع القديم الثابت اتشال من الكود. القناة مقفولة في النسخة دي،
// ولو رجعت في نسخة جاية الموضوع هيبقى مشتق من سر الاقتران وخاص بكل جهاز.
const IN_TOPIC = process.env.LTB_IN_TOPIC || '';
const OUT_TOPIC = process.env.LTB_OUT_TOPIC || '';
if (!IN_TOPIC || !OUT_TOPIC) {
  console.error('لازم LTB_IN_TOPIC و LTB_OUT_TOPIC في البيئة. مفيش موضوع ثابت في الكود.');
  process.exit(1);
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const fails = [];
const ok = (name, cond, detail) => {
  console.log((cond ? '✔ ' : '✘ ') + name + (detail ? ' — ' + detail : ''));
  if (!cond) fails.push(name);
};

const req = (o) => new Promise((res, rej) => {
  const r = http.request({ host: '127.0.0.1', port: o.port, path: o.path, method: o.method || 'GET', headers: o.headers || {} }, (rs) => {
    let b = ''; rs.on('data', (d) => (b += d)); rs.on('end', () => res({ status: rs.statusCode, body: b, headers: rs.headers }));
  });
  r.on('error', rej); if (o.body) r.write(o.body); r.end();
});

// ---- توقيع الأوامر بنفس صيغة البرنامج ----
const seed = Buffer.from(fs.readFileSync(KEYFILE, 'utf8').trim(), 'base64');
const pkcs8 = Buffer.concat([Buffer.from('302e020100300506032b657004220420', 'hex'), seed]);
const priv = crypto.createPrivateKey({ key: pkcs8, format: 'der', type: 'pkcs8' });

function canonical(c) {
  const w = (k, v) => k + ':' + Buffer.byteLength(v, 'utf8') + ':' + v + '\n';
  return 'ltb-cmd-v1\n' + w('id', c.id) + w('cmd', c.cmd) + w('arg', c.arg || '') + w('data', c.data || '') +
    w('sha256', (c.sha256 || '').toLowerCase()) + w('size', String(c.size || 0)) + w('dev', c.dev || '') + w('ver', c.ver || '') + w('issued', c.issued) + w('expires', c.expires);
}
function sign(c) {
  const msg = canonical(c);
  c.sig = crypto.sign(null, Buffer.from(msg, 'utf8'), priv).toString('base64');
  return c;
}
let DEV = '';
function newCmd(cmd, arg = '', data = '', extra = {}) {
  const now = Date.now();
  return sign({
    id: crypto.randomBytes(16).toString('hex'),
    cmd, arg, data,
    sha256: extra.sha256 || '',
    size: extra.size || 0,
    dev: DEV,
    ver: '1.3.1',
    issued: new Date(now - 1000).toISOString().replace(/\.\d{3}Z$/, 'Z'),
    expires: new Date(now + 4 * 60000).toISOString().replace(/\.\d{3}Z$/, 'Z'),
  });
}
async function publish(topic, obj) {
  const body = Buffer.from(JSON.stringify(obj)).toString('base64');
  const r = await fetch('https://ntfy.sh/' + topic, { method: 'POST', body });
  return r.status;
}
async function results(since = '10m') {
  const r = await fetch('https://ntfy.sh/' + OUT_TOPIC + '/json?poll=1&since=' + since);
  const txt = await r.text();
  const out = [];
  for (const line of txt.split('\n')) {
    const t = line.trim(); if (!t) continue;
    let e; try { e = JSON.parse(t); } catch { continue; }
    if (e.event !== 'message' || !e.message) continue;
    try { out.push(JSON.parse(e.message)); } catch {}
  }
  return out;
}
async function waitResult(id, ms = 70000, pred = null) {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    const rs = await results('10m');
    const hit = rs.filter((x) => x.id === id && (!pred || pred(x)));
    if (hit.length) return hit[hit.length - 1];
    await sleep(3000);
  }
  return null;
}

// ---- تشغيل البرنامج ----
const cfg = fs.mkdtempSync(path.join(os.tmpdir(), 'ltb-ch-'));
const app = spawn(BIN, [], { env: { ...process.env, LTB_TEST_ALLOW_SELF: '1', XDG_CONFIG_HOME: cfg }, stdio: ['ignore', 'pipe', 'pipe'] });
let out = '';
app.stdout.on('data', (d) => (out += d));
app.stderr.on('data', (d) => (out += d));
let url = '';
for (let i = 0; i < 40; i++) {
  const m = out.match(/http:\/\/127\.0\.0\.1:\d+\/\S+/);
  if (m) { url = m[0]; break; }
  await sleep(250);
}
if (!url) { console.log('RESULT: FAIL (البرنامج مفتحش)'); app.kill('SIGTERM'); process.exit(1); }
const port = Number((url.match(/:(\d+)\//) || [])[1]);
const ticket = (url.match(/\/t\/([0-9a-f]{32})$/) || [])[1];
const f = await req({ port, path: '/t/' + ticket });
const cookie = ((f.headers['set-cookie'] || [''])[0] || '').split(';')[0];
const H = { Cookie: cookie, 'Content-Type': 'application/json' };
const J = (s) => { try { return JSON.parse(s); } catch { return null; } };

// 1) حالة القناة ظاهرة في الـ API اللي الواجهة بتقراه
const st = J((await req({ port, path: '/api/channel', headers: H })).body) || {};
ok('القناة ظاهرة والواجهة بتقراها', st.on === true, JSON.stringify(st.on));
DEV = st.dev || '';
ok('الجهاز ليه معرّف ظاهر للقناة', typeof DEV === 'string' && DEV.length >= 16, DEV);
ok('قايمة الأوامر المسموحة بالظبط ٧', (st.cmds || []).length === 7, (st.cmds || []).join(' | '));

// 2) أمر قراءة (ping) بيتبعت موقّع → بيتنفّذ ويبعت نتيجة
const ping = newCmd('ping');
ok('الأمر اتبعت على القناة', (await publish(IN_TOPIC, ping)) === 200);
const rp = await waitResult(ping.id);
ok('أمر ping اتنفّذ ورجّع نتيجة', !!rp && rp.ok === true, JSON.stringify(rp));
ok('النتيجة فيها النسخة والبصمة والملخص', !!rp && rp.v === '1.3.1' && typeof rp.h === 'string' && rp.h.length >= 8 && typeof rp.summary === 'string' && rp.summary.length > 3, JSON.stringify(rp));
const raw = JSON.stringify(rp || {});
ok('النتيجة مفيهاش مسار جهاز', !/\\\\|[A-Za-z]:\\\\|\/home\/|\/Users\//.test(raw), raw);

// 3) أمر تغيير (config) مبيتنفّذش لوحده: بيقف مستني موافقة
const cfgCmd = newCmd('config', 'updateManifest', 'https://example.test/manifest.txt');
await publish(IN_TOPIC, cfgCmd);
let pend = null;
for (let i = 0; i < 12; i++) {
  const p = J((await req({ port, path: '/api/channel/pending', headers: H })).body) || {};
  pend = (p.items || []).find((x) => x.id === cfgCmd.id);
  if (pend) break;
  await sleep(3000);
}
ok('أمر التغيير وقف مستني موافقة', !!pend, JSON.stringify(pend));
ok('معاينة الأمر بتوريه بالحرف', !!pend && /updateManifest/.test(pend.preview || ''), pend && pend.preview);
const rq = await waitResult(cfgCmd.id, 20000);
ok('أمر التغيير مبيتنفّذش قبل الموافقة', !!rq && /مستني موافقة/.test(rq.summary || ''), JSON.stringify(rq));

// 4) الرفض: بيتسجل ومفيش تنفيذ
const pendHash = pend.hash;
const badHash = J((await req({ port, path: '/api/channel/decide', method: 'POST', headers: H, body: JSON.stringify({ ID: cfgCmd.id, Hash: 'deadbeef', Approve: true }) })).body) || {};
ok('موافقة ببصمة غلط مرفوضة', badHash.ok === false, JSON.stringify(badHash));
const rej = J((await req({ port, path: '/api/channel/decide', method: 'POST', headers: H, body: JSON.stringify({ ID: cfgCmd.id, Hash: pendHash, Approve: false }) })).body) || {};
ok('الرفض اتنفّذ', rej.rejected === true, JSON.stringify(rej));
const rr = await waitResult(cfgCmd.id, 30000, (x) => x.ok === false && /رفض/.test(x.summary || ''));
ok('الرفض مبلّغ على القناة', !!rr && rr.ok === false && /رفض/.test(rr.summary || ''), JSON.stringify(rr));

// 5) الموافقة: بيتنفّذ فعلًا
const cfg2 = newCmd('config', 'updateManifest', 'https://example.test/m2.txt');
await publish(IN_TOPIC, cfg2);
let pend2 = null;
for (let i = 0; i < 12; i++) {
  const p = J((await req({ port, path: '/api/channel/pending', headers: H })).body) || {};
  pend2 = (p.items || []).find((x) => x.id === cfg2.id);
  if (pend2) break;
  await sleep(3000);
}
ok('الأمر التاني وصل للانتظار', !!pend2);
const ap = J((await req({ port, path: '/api/channel/decide', method: 'POST', headers: H, body: JSON.stringify({ ID: cfg2.id, Hash: pend2.hash, Approve: true }) })).body) || {};
ok('الموافقة نفّذت الأمر', ap.ok === true, JSON.stringify(ap));
const cfgJson = fs.existsSync(path.join(cfg, 'LaptopToolbox', 'config.json')) ? JSON.parse(fs.readFileSync(path.join(cfg, 'LaptopToolbox', 'config.json'), 'utf8')) : {};
ok('الإعداد اتغيّر فعلًا على القرص', (cfgJson.updateManifest || '') === 'https://example.test/m2.txt', cfgJson.updateManifest);

// 6) أمر بتوقيع غلط أو مش مسموح: مفيش نتيجة
const bad = newCmd('ping'); bad.sig = Buffer.alloc(64).toString('base64');
await publish(IN_TOPIC, bad);
const badCmd = newCmd('rm');
await publish(IN_TOPIC, badCmd);
await sleep(18000);
const rb = await waitResult(bad.id, 5000);
const rc = await waitResult(badCmd.id, 5000);
ok('أمر بتوقيع غلط اترفض', !rb);
ok('أمر مش مسموح اترفض', !rc);

// 7) القفل: قناة مقفولة = مفيش تنفيذ
await req({ port, path: '/api/channel/toggle', method: 'POST', headers: H, body: JSON.stringify({ On: false }) });
const st2 = J((await req({ port, path: '/api/channel', headers: H })).body) || {};
ok('زرار القفل بيقفل القناة', st2.on === false);
const locked = newCmd('ping');
await publish(IN_TOPIC, locked);
await sleep(18000);
ok('مفيش تنفيذ والقناة مقفولة', !(await waitResult(locked.id, 5000)));

app.kill('SIGTERM');
console.log(fails.length ? 'RESULT: FAIL (' + fails.length + ') ' + fails.join(' | ') : 'RESULT: PASS');
process.exit(fails.length ? 1 : 0);
