// أداة إرسال أوامر قناة 1.3.8 (عند أنيس).
//
// الاستخدام:
//   LTB_CHAN_KEY=<ملف بذرة ed25519> LTB_RES_KEY=<ملف بذرة X25519> \
//   node tools/send-cmd.mjs <cmd> --topic=<رمز الموضوع> --dev=<معرّف الجهاز> [--arg=..] [--wait=20] [--dry]
//
// --dry: بيوقّع ويتحقق من التوقيع محليًا بس، من غير ما ينشر حاجة.
//
// المفتاحين بيتقروا من ملفات مسارها في البيئة، ومبيتطبعوش ولا مرة.
// النتيجة بتتفك بمفتاح X25519 الخاص (اللي عند أنيس بس).

import crypto from 'node:crypto';
import fs from 'node:fs';

let VERSION = process.env.LTB_VER || '1.3.10';
const NTFY = 'https://ntfy.sh';
const DOMAIN = 'ltb-cmd-v1';
const RES_DOMAIN = 'ltb-chan-res-v1';
const RES_SALT = 'ltb-chan-res-v1';

function die(m) {
  console.error('خطأ: ' + m);
  process.exit(1);
}

const keyPath = process.env.LTB_CHAN_KEY || '';
if (!keyPath) die('لازم LTB_CHAN_KEY في البيئة: مسار ملف بذرة مفتاح توقيع القناة.');
const seed = Buffer.from(fs.readFileSync(keyPath, 'utf8').trim(), 'base64');
if (seed.length !== 32) die('بذرة المفتاح مش ٣٢ بايت.');
const priv = crypto.createPrivateKey({
  key: Buffer.concat([Buffer.from('302e020100300506032b657004220420', 'hex'), seed]),
  format: 'der',
  type: 'pkcs8',
});
const pubB64 = crypto.createPublicKey(priv).export({ format: 'der', type: 'spki' }).slice(-32).toString('base64');

const args = process.argv.slice(2);
const flag = (n) => {
  const a = args.find((x) => x.startsWith('--' + n + '='));
  return a ? a.slice(n.length + 3) : '';
};
const dry = args.includes('--dry');
const topicArg = (flag('topic') || process.env.LTB_TOPIC || '').trim();
const dev = (flag('dev') || '').trim();
const argVal = flag('arg');
const waitSec = parseInt(flag('wait') || '20', 10);
const cmd = (args.find((a) => !a.startsWith('--')) || '').trim();

if (!cmd) die('لازم اسم الأمر (ping، scan، scan-detail، log، diag، restart).');
if (!dev) die('لازم --dev=<معرّف الجهاز> (ظاهر في تاب السجل عند سبكي).');
if (!dry && !topicArg) die('لازم --topic=<رمز القناة> (زي ltb-c-xxxx).');

const inTopic = topicArg.startsWith('ltb-c-') ? topicArg : 'ltb-c-' + topicArg;
const outTopic = inTopic.replace(/^ltb-c-/, 'ltb-r-');

// نفس الشكل القانوني اللي البرنامج بيوقّع ويتحقق بيه بالحرف.
function canonical(c) {
  // 1.4.18: أي حقل مش نص = خطأ صريح. الغلط اللي عدّى قبل كده كان Date
  // بيتوقّع بشكل وبيوصل بشكل تاني، والتوقيع يطلع مش متحقق على الجهاز.
  const w = (k, v) => {
    if (typeof v !== 'string') throw new Error('حقل التوقيع «' + k + '» لازم يكون نص، وهو ' + typeof v);
    return k + ':' + Buffer.byteLength(v, 'utf8') + ':' + v + '\n';
  };
  return (
    DOMAIN + '\n' +
    w('id', c.id) + w('cmd', c.cmd) + w('arg', c.arg) + w('data', c.data) +
    w('sha256', (c.sha256 || '').toLowerCase()) + w('size', String(c.size || 0)) +
    w('dev', c.dev) + w('ver', c.ver) + w('issued', c.issued) + w('expires', c.expires)
  );
}

// مقارنة نسخة بسيطة: 1.4.19 > 1.4.18
function verAtLeast(v, min) {
  const a = String(v).split('.').map(Number);
  const b = String(min).split('.').map(Number);
  for (let i = 0; i < Math.max(a.length, b.length); i++) {
    const x = a[i] || 0, y = b[i] || 0;
    if (x !== y) return x > y;
  }
  return true;
}

const now = new Date();
const c = {
  id: crypto.randomBytes(16).toString('hex'),
  cmd,
  arg: argVal,
  data: '',
  sha256: '',
  size: 0,
  dev,
  ver: VERSION,
  issued: now.toISOString().replace(/\.\d{3}Z$/, 'Z'),
  // 1.4.18: لازم نص دايماً. كومنت اتحط قبل .toISOString فبلع التحويل،
  // فبقى Date في الذاكرة ونص في JSON، والتوقيع بقى مايتحققش.
  // 1.4.19: الجهاز بيرفض أي أمر عمره أطول من cmdMaxAge (كان 10 دقايق).
  // بنبعت 9 دقايق على أي نسخة قديمة، و30 لما الجهاز يبقى 1.4.19 أو أحدث.
  // 1.4.53: الكارت بقى صالح ١٢ ساعة، لأن المستخدم ممكن يكون بعيد عن الجهاز
  // أو البرنامج مقفول — والكارت اللي بيموت قبل ما يتضغط كان بيضيّع الأمر.
  expires: new Date(now.getTime() + (verAtLeast(VERSION, '1.4.53') ? 720 : verAtLeast(VERSION, '1.4.19') ? 30 : 9) * 60 * 1000)
    .toISOString().replace(/\.\d{3}Z$/, 'Z'),
};
c.sig = crypto.sign(null, Buffer.from(canonical(c)), priv).toString('base64');
// 1.4.18: تفريغ الظرف للتحقق المستقل (نفس الحقول اللي بتتبعت بالحرف).
if (process.env.LTB_DUMP) {
  fs.writeFileSync(process.env.LTB_DUMP, JSON.stringify(c));
  console.log(JSON.stringify({ dumped: process.env.LTB_DUMP }));
  process.exit(0);
}

// تحقق محلي من التوقيع قبل أي إرسال.
const pubObj = crypto.createPublicKey({ key: Buffer.concat([Buffer.from('302a300506032b6570032100', 'hex'), Buffer.from(pubB64, 'base64')]), format: 'der', type: 'spki' });
if (!crypto.verify(null, Buffer.from(canonical(c)), pubObj, Buffer.from(c.sig, 'base64'))) {
  die('التوقيع المحلي مش متحقق — مفيش إرسال.');
}
if (dry) {
  console.log(JSON.stringify({ ok: true, dry: true, id: c.id, pub: pubB64, inTopic, outTopic, cmd: c.cmd, dev: c.dev }));
  process.exit(0);
}

const msg = Buffer.from(JSON.stringify(c), 'utf8').toString('base64');
const post = await fetch(NTFY + '/' + inTopic, {
  method: 'POST',
  headers: { Title: 'ltb-cmd' },
  body: msg,
});
if (!post.ok) die('النشر على الموضوع فشل: ' + post.status);

// قراءة النتيجة المشفّرة.
const resKeyPath = process.env.LTB_RES_KEY || '';
let resPriv = null;
if (resKeyPath) {
  const xs = Buffer.from(fs.readFileSync(resKeyPath, 'utf8').trim(), 'base64');
  if (xs.length === 32) {
    resPriv = crypto.createPrivateKey({
      key: Buffer.concat([Buffer.from('302e020100300506032b656e04220420', 'hex'), xs]),
      format: 'der',
      type: 'pkcs8',
    });
  }
}

function openResult(env) {
  const ephRaw = Buffer.from(env.e, 'base64');
  const ephPub = crypto.createPublicKey({ key: Buffer.concat([Buffer.from('302a300506032b656e032100', 'hex'), ephRaw]), format: 'der', type: 'spki' });
  const shared = crypto.diffieHellman({ privateKey: resPriv, publicKey: ephPub });
  const key = Buffer.from(crypto.hkdfSync('sha256', shared, Buffer.from(RES_SALT), Buffer.from('res'), 32));
  const raw = Buffer.from(env.c, 'base64');
  const nonce = raw.subarray(0, 12);
  const tag = raw.subarray(raw.length - 16);
  const body = raw.subarray(12, raw.length - 16);
  const d = crypto.createDecipheriv('chacha20-poly1305', key, nonce, { authTagLength: 16 });
  d.setAAD(Buffer.from(RES_DOMAIN + '\n' + c.id + '\n' + dev));
  d.setAuthTag(tag);
  return Buffer.concat([d.update(body), d.final()]).toString('utf8');
}

if (!resPriv) {
  console.log(JSON.stringify({ ok: true, sent: c.id, inTopic, note: 'مفيش LTB_RES_KEY، فالنتيجة مش هتتفك.' }));
  process.exit(0);
}

const deadline = Date.now() + waitSec * 1000;
let out = { ok: true, sent: c.id, result: null };
while (Date.now() < deadline) {
  const r = await fetch(NTFY + '/' + outTopic + '/json?poll=1&since=2m');
  const txt = await r.text();
  for (const line of txt.split('\n')) {
    if (!line.trim()) continue;
    let env;
    try { env = JSON.parse(line); } catch (e) { continue; }
    if (env.event !== 'message' || !env.message) continue;
    let payload;
    try { payload = JSON.parse(env.message); } catch (e) { continue; }
    if (!payload || !payload.e || !payload.c) continue;
    try {
      out.result = JSON.parse(openResult(payload));
      console.log(JSON.stringify(out));
      process.exit(0);
    } catch (e) { /* رسالة مش ليّا */ }
  }
  await new Promise((r2) => setTimeout(r2, 2000));
}
console.log(JSON.stringify({ ok: false, sent: c.id, note: 'مفيش نتيجة وصلت في الوقت المحدد.' }));
