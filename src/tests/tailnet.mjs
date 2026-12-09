// اختبار الوضع الخارجي (Tailscale) من الآخر للآخر على البرنامج الحقيقي:
// نفس الـHTTP handlers اللي الموبايل بيكلمها، ونفس المستمع، ونفس السجل.
// اللي متفوّض: (١) باينري tailscale وهمي بيرجّع JSON بنفس شكل Tailscale الحقيقي،
// (٢) الاستماع على 127.0.0.1 بدل عنوان 100.x لأن جهاز الاختبار مالوش عنوان tailnet،
// (٣) السماح بالاتصال من نفس الجهاز (استثناء موجود في بناء الاختبار بس).
// الاستخدام: node tests/tailnet.mjs [مسار-النسخة]
import http from 'node:http';
import https from 'node:https';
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
  const mod = o.tls ? https : http;
  const r = mod.request({ host: o.host || '127.0.0.1', port: o.port, path: o.path, method: o.method || 'GET', headers: o.headers || {}, rejectUnauthorized: false }, (rs) => {
    let b = ''; rs.on('data', (d) => (b += d)); rs.on('end', () => res({ status: rs.statusCode, body: b, headers: rs.headers }));
  });
  r.on('error', rej);
  if (o.body) r.write(o.body);
  r.end();
});

// ---------- باينري tailscale وهمي ----------
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'ltb-ts-'));
const statusPath = path.join(dir, 'status.json');
const whoisPath = path.join(dir, 'whois.json');
const downFlag = path.join(dir, 'down');
const tsScript = path.join(dir, 'tailscale');
const STATUS = {
  Version: '1.90.1-t123', TUN: true, BackendState: 'Running',
  TailscaleIPs: ['100.101.102.103'],
  Self: { ID: 'nLAPTOP123CNTRL', NodeID: 4242, HostName: 'devuser-laptop', OS: 'windows', UserID: 111, TailscaleIPs: ['100.101.102.103'], Online: true },
  Peer: {
    'nodekey:bbbb': { ID: 'nPHONE456CNTRL', NodeID: 5151, HostName: 'devuser-phone', OS: 'iOS', UserID: 111, TailscaleIPs: ['127.0.0.1'], Online: true },
    'nodekey:cccc': { ID: 'nOTHER789CNTRL', NodeID: 6161, HostName: 'someone-else', OS: 'android', UserID: 222, TailscaleIPs: ['127.0.0.9'], Online: true },
  },
  User: { '111': { ID: 111, LoginName: 'devuser@example.com' } }, Health: [],
};
fs.writeFileSync(statusPath, JSON.stringify(STATUS));
fs.writeFileSync(whoisPath, JSON.stringify({ Node: { ID: 5151, StableID: 'nPHONE456CNTRL', Name: 'devuser-phone', User: 111, Hostinfo: { Hostname: 'devuser-phone', OS: 'iOS' } }, UserProfile: { ID: 111, LoginName: 'devuser@example.com' } }));
fs.writeFileSync(tsScript, `#!/bin/sh
if [ "$1" = status ] && [ "$2" = --json ]; then
  if [ -f "${downFlag}" ]; then echo "tailscaled is not running" >&2; exit 1; fi
  cat "${statusPath}"; exit 0
fi
if [ "$1" = whois ] && [ "$2" = --json ] && [ -n "$3" ]; then cat "${whoisPath}"; exit 0; fi
echo bad-args >&2; exit 9
`, { mode: 0o700 });

// ---------- تشغيل البرنامج ----------
const cfgDir = fs.mkdtempSync(path.join(os.tmpdir(), 'ltb-e2e-'));
const app = spawn(BIN, [], {
  env: { ...process.env, XDG_CONFIG_HOME: cfgDir, LTB_TS_BIN: tsScript, LTB_BIND_IP: '127.0.0.1', LTB_TEST_ALLOW_SELF: '1' },
  stdio: ['ignore', 'pipe', 'pipe'],
});
let out = '';
app.stdout.on('data', (d) => (out += d));
app.stderr.on('data', (d) => (out += d));
let url = '';
for (let i = 0; i < 60; i++) {
  const m = out.match(/http:\/\/127\.0\.0\.1:\d+\/\S+/);
  if (m) { url = m[0]; break; }
  await sleep(250);
}
if (!url) { console.log('RESULT: FAIL (البرنامج مفتحش)'); app.kill('SIGTERM'); process.exit(1); }
const panelPort = Number((url.match(/:(\d+)\//) || [])[1]);
const ticket = (url.match(/\/t\/([0-9a-f]{32})$/) || [])[1];
const f = await req({ port: panelPort, path: '/t/' + ticket });
const cookie = ((f.headers['set-cookie'] || [''])[0] || '').split(';')[0];
const H = { Cookie: cookie, 'Content-Type': 'application/json' };
const st0 = J((await req({ port: panelPort, path: '/api/r/state', headers: { Cookie: cookie } })).body) || {};
const dataDir = path.join(cfgDir, 'LaptopToolbox');

// ---------- ١) الوضع الخارجي ----------
ok('١) الوضع الافتراضي محلي والتحكم مقفول', st0.mode === 'lan' && st0.enabled === false, 'mode=' + st0.mode + ' enabled=' + st0.enabled);
ok('٢) اللوحة شايفة Tailscale (الباينري موجود)', st0.ts && st0.ts.bin === true && st0.ts.state === 'ready', JSON.stringify(st0.ts && st0.ts.state));
ok('٣) اللوحة بتعرض عنوان اللاب على Tailscale', st0.ts && st0.ts.selfip === '100.101.102.103', String(st0.ts && st0.ts.selfip));
ok('٤) جهاز على حساب تاني ظاهر في القايمة ومش معتمد', (st0.ts.devices || []).some((d) => d.stable === 'nOTHER789CNTRL' && d.mine === false && d.approved === false));

const md = J((await req({ port: panelPort, path: '/api/r/mode', method: 'POST', headers: H, body: '{"Mode":"tailnet"}' })).body) || {};
ok('٥) التحويل للوضع الخارجي', md.mode === 'tailnet' && md.enabled === false, 'mode=' + md.mode);

// ---------- ٢) مفيش استماع من غير تفعيل ----------
ok('٦) مفيش مستمع قبل التفعيل', !md.port, 'port=' + md.port);

const en = J((await req({ port: panelPort, path: '/api/r/enable', method: 'POST', headers: H, body: '{"On":true}' })).body) || {};
const st = en.state || {};
ok('٧) التفعيل نجح والمستمع على عنوان Tailscale', en.ok === true && st.bindip === '100.101.102.103' && st.port > 0, 'bind=' + st.bindip + ' port=' + st.port);
ok('٨) الرابط المعروض https على عنوان Tailscale', String(st.url || '').startsWith('https://100.101.102.103:'), String(st.url));
let curPort = st.port;
const code = st.code;
const base = () => ({ host: '127.0.0.1', port: curPort, tls: true });

// ---------- ٣) جهاز مش معتمد ----------
const w1 = J((await req({ ...base(), path: '/api/r/whoami' })).body) || {};
ok('٩) الصفحة بتقول للجهاز إنه مش معتمد', w1.approved === false && w1.needApproval === true, JSON.stringify(w1).slice(0, 120));
const a1 = J((await req({ ...base(), path: '/api/r/auth', method: 'POST', body: JSON.stringify({ code }) })).body) || {};
ok('١٠) جهاز مش معتمد ما بيفتحش جلسة حتى بالكود الصح', a1.ok === false && a1.needApproval === true, a1.why);
const stAfter = J((await req({ port: panelPort, path: '/api/r/state', headers: { Cookie: cookie } })).body) || {};
ok('١١) الكود ما اتحرقش من المحاولة المرفوضة', stAfter.code === code && stAfter.used === false, 'code ' + stAfter.code);
ok('١٢) اللوحة بتعرض طلب دخول مستني الموافقة', (stAfter.ts.pending || []).some((p) => p.stable === 'nPHONE456CNTRL'), JSON.stringify(stAfter.ts.pending));

// ---------- ٤) الاعتماد بإيد المستخدم ----------
const bad = J((await req({ port: panelPort, path: '/api/r/approve', method: 'POST', headers: H, body: '{"Stable":"nOTHER789CNTRL"}' })).body) || {};
ok('١٣) اعتماد جهاز على حساب تاني مرفوض', bad.ok === false, bad.reason);
const ap = J((await req({ port: panelPort, path: '/api/r/approve', method: 'POST', headers: H, body: '{"Stable":"nPHONE456CNTRL"}' })).body) || {};
ok('١٤) اعتماد جهاز الموبايل', ap.ok === true, ap.reason || '');
const w2 = J((await req({ ...base(), path: '/api/r/whoami' })).body) || {};
ok('١٥) الصفحة بقت تقول معتمد', w2.approved === true, JSON.stringify(w2).slice(0, 120));

// ---------- ٥) الدخول ----------
const a2 = J((await req({ ...base(), path: '/api/r/auth', method: 'POST', body: JSON.stringify({ code }) })).body) || {};
ok('١٦) الدخول بالكود نجح بعد الاعتماد', a2.ok === true && a2.left > 0, JSON.stringify(a2).slice(0, 120));
const stSess = J((await req({ port: panelPort, path: '/api/r/state', headers: { Cookie: cookie } })).body) || {};
ok('١٧) الجلسة ظاهرة في اللوحة باسم الجهاز', stSess.active === true && stSess.devname === 'devuser-phone', 'dev=' + stSess.devname);
const a3 = J((await req({ ...base(), path: '/api/r/auth', method: 'POST', body: JSON.stringify({ code }) })).body) || {};
ok('١٨) نفس الكود ما بيفتحش جلسة تانية', a3.ok === false, a3.why);

// ---------- ٦) خروج الجهاز من الشبكة ----------
const savedPeers = STATUS.Peer;
STATUS.Peer = { 'nodekey:cccc': savedPeers['nodekey:cccc'] };
fs.writeFileSync(statusPath, JSON.stringify(STATUS));
let gone = false;
for (let i = 0; i < 24; i++) {
  await sleep(500);
  const s = J((await req({ port: panelPort, path: '/api/r/state', headers: { Cookie: cookie } })).body) || {};
  if (s.active === false) { gone = true; break; }
}
ok('١٩) الجلسة اتقفلت لما الجهاز خرج من الشبكة', gone);
STATUS.Peer = savedPeers;
fs.writeFileSync(statusPath, JSON.stringify(STATUS));

// ---------- ٧) tailscaled بيقع ----------
const a4 = J((await req({ ...base(), path: '/api/r/auth', method: 'POST', body: JSON.stringify({ code: (J((await req({ port: panelPort, path: '/api/r/state', headers: { Cookie: cookie } })).body) || {}).code }) })).body) || {};
ok('٢٠) الدخول رجع شغال بعد ما الجهاز رجع', a4.ok === true, a4.why || '');
fs.writeFileSync(downFlag, '1');
let downed = false, why = '';
for (let i = 0; i < 30; i++) {
  await sleep(500);
  const s = J((await req({ port: panelPort, path: '/api/r/state', headers: { Cookie: cookie } })).body) || {};
  if (s.enabled === false) { downed = true; why = s.why || ''; break; }
}
ok('٢١) tailscaled وقع → المستمع والجلسة اتقفلوا', downed, why);
let refused = false;
try { await req({ ...base(), path: '/api/r/whoami' }); } catch (e) { refused = true; }
ok('٢٢) مفيش اتصال بعد ما tailscaled وقع', refused);
fs.unlinkSync(downFlag);
const en2 = J((await req({ port: panelPort, path: '/api/r/enable', method: 'POST', headers: H, body: '{"On":true}' })).body) || {};
ok('٢٣) التفعيل تاني لما tailscaled رجعت', en2.ok === true && en2.state && en2.state.enabled === true, en2.reason || '');
curPort = (en2.state || {}).port;

// ---------- ٨) «انسى» ----------
const code2 = (en2.state || {}).code;
const a5 = J((await req({ ...base(), path: '/api/r/auth', method: 'POST', body: JSON.stringify({ code: code2 }) })).body) || {};
ok('٢٤) دخول تاني بعد إعادة التفعيل', a5.ok === true, a5.why || '');
const fg = J((await req({ port: panelPort, path: '/api/r/forget', method: 'POST', headers: H, body: '{"Stable":"nPHONE456CNTRL"}' })).body) || {};
ok('٢٥) «انسى الجهاز» شال الاعتماد', fg.ok === true && fg.removed === 1, JSON.stringify(fg).slice(0, 80));
const stF = fg.state || {};
ok('٢٦) الجلسة اتقفلت بعد «انسى»', stF.active === false);
ok('٢٧) الكود اتغيّر بعد «انسى»', stF.code !== code2, stF.code + ' vs ' + code2);
const a6 = J((await req({ ...base(), path: '/api/r/auth', method: 'POST', body: JSON.stringify({ code: stF.code }) })).body) || {};
ok('٢٨) الجهاز المنسي ما بيدخلش حتى بالكود الجديد', a6.ok === false && a6.needApproval === true, a6.why);

// ---------- ٩) السجل ----------
const log = fs.existsSync(path.join(dataDir, 'app.log')) ? fs.readFileSync(path.join(dataDir, 'app.log'), 'utf8') : '';
ok('٢٩) عنوان Tailscale مش موجود في السجل', !log.includes('100.101.102.103'), log.includes('100.101.102.103') ? 'اتلقى في السجل' : '');
ok('٣٠) السجل فيه قرارات الأجهزة', /remote-device-refused|remote-device-approved|remote-forget/.test(log));

await req({ port: panelPort, path: '/api/r/enable', method: 'POST', headers: H, body: '{"On":false}' }).catch(() => {});
app.kill('SIGTERM');
console.log(fails.length ? '\nRESULT: FAIL (' + fails.length + ')' : '\nRESULT: PASS');
process.exit(fails.length ? 1 : 0);
