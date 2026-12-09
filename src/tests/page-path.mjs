// بيقرا صفحة الموبايل من السيرفر الشغال نفسه (مش من الديسك)، ويستخرج منها
// مسار الدخول وطول الكود، وبعدين يضرب المسار ده فعليًا.
// الاستخدام: node tests/page-path.mjs [مسار-النسخة]
import http from 'node:http';
import https from 'node:https';
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const BIN = process.argv[2] || '/tmp/ltb-test';
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const J = (s) => { try { return JSON.parse(s); } catch { return null; } };
const req = (o) => new Promise((res, rej) => {
  const mod = o.tls ? https : http;
  const r = mod.request({ host: o.host || '127.0.0.1', port: o.port, path: o.path, method: o.method || 'GET', headers: o.headers || {}, rejectUnauthorized: false }, (rs) => {
    let b = ''; rs.on('data', (d) => (b += d)); rs.on('end', () => res({ status: rs.statusCode, body: b, headers: rs.headers }));
  });
  r.on('error', rej); if (o.body) r.write(o.body); r.end();
});

const cfg = fs.mkdtempSync(path.join(os.tmpdir(), 'ltb-pp-'));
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
const panelPort = Number((url.match(/:(\d+)\//) || [])[1]);
const ticket = (url.match(/\/t\/([0-9a-f]{32})$/) || [])[1];
const f = await req({ port: panelPort, path: '/t/' + ticket });
const cookie = ((f.headers['set-cookie'] || [''])[0] || '').split(';')[0];
const en = J((await req({ port: panelPort, path: '/api/r/enable', method: 'POST', headers: { Cookie: cookie }, body: '{"On":true}' })).body) || {};
const st = en.state || {};
const diag = J((await req({ port: panelPort, path: '/api/diag', headers: { Cookie: cookie } })).body) || {};
if (!st.port) { console.log('RESULT: FAIL (التحكم مفتحش)'); app.kill('SIGTERM'); process.exit(1); }

// الصفحة والسكربت من السيرفر الشغال
const page = await req({ host: diag.lan, port: st.port, path: '/r', tls: true });
const js = await req({ host: diag.lan, port: st.port, path: '/remote.js', tls: true });
console.log('الصفحة:', page.status, '| السكربت:', js.status, js.body.length, 'بايت');

const pathM = js.body.match(/fetch\('([^']+)'/);
const lenM = js.body.match(/\^\[0-9\]\{(\d+)\}\$/);
const pagePath = pathM ? pathM[1] : null;
const pageLen = lenM ? Number(lenM[1]) : null;
console.log('مسار الدخول في الصفحة:', pagePath, '| طول الكود اللي الصفحة بتقبله:', pageLen, '| طول الكود اللي السيرفر ولّده:', String(st.code).length);

const r = await req({ host: diag.lan, port: st.port, path: pagePath, method: 'POST', tls: true, body: JSON.stringify({ code: st.code }) });
const j = J(r.body) || {};
const re = new RegExp('^[0-9]{' + pageLen + '}$');
const pass = pageLen === String(st.code).length && j.ok === true && re.test(st.code);
console.log('ضربت المسار بالكود الصح →', r.status, JSON.stringify(j));
console.log('الكود بيعدّي فلتر الصفحة؟', re.test(st.code));
console.log(pass ? 'RESULT: PASS' : 'RESULT: FAIL');
app.kill('SIGTERM');
process.exit(pass ? 0 : 1);
