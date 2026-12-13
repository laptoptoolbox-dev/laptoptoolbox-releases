// قارئ تقارير أدوات اللابتوب.
//
// بياخد كود الاقتران من متغير البيئة LTB_CODE أو من stdin (argv لسه شغال كاحتياطي،
// بس مش مستحب لأنه بيتسجل في تاريخ الشل)، وبيقرا الرسائل من ntfy أو من ملف،
// وبيتحقق من التوقيع قبل أي فك تشفير.
//
// منع إعادة الإرسال حقيقي ومستمر: أعلى رقم تسلسلي اتشاف بيتخزن في ملف صغير جنب
// القارئ (.read-report-state.json) لكل اقتران على حدة، مفتاحه موضوع الاقتران.
// فأي رسالة رقمها أقل من أو يساوي المحفوظ بترفض كأنها مكررة، حتى بعد إغلاق
// الجهاز أو إعادة تشغيله. وإعادة الاقتران بتعمل مفتاح جديد ورقم بيبدأ من جديد.
//
// العمر مش سبب للرفض: الوقت الموقّع بيتحقق منه إنه صالح وبيظهر في المخرج، وبس.
//
// الاستخدام:
//   LTB_CODE='LTB1-…' node tools/read-report.mjs                  # بيقرا من ntfy
//   LTB_CODE='LTB1-…' node tools/read-report.mjs رسائل.json        # من ملف
//   node tools/read-report.mjs رسائل.json < كود.txt                # الكود من stdin
//
// ملف الرسائل ممكن يكون: مصفوفة رد ntfy (فيها message)، أو مصفوفة مغلفات،
// أو مغلف واحد، أو سطور NDJSON.

import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const SALT = Buffer.from('ltb-auto-report-v1');
const DOMAIN = 'ltb-report-v1';
const HEAD = 'LTB1';
const B32 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
const STATE_FILE = path.join(path.dirname(fileURLToPath(import.meta.url)), '.read-report-state.json');

function base32Decode(s) {
  let bits = 0;
  let value = 0;
  const out = [];
  for (const ch of s) {
    const idx = B32.indexOf(ch);
    if (idx < 0) return null;
    value = ((value << 5) | idx) & 0xffff;
    bits += 5;
    if (bits >= 8) {
      out.push((value >>> (bits - 8)) & 0xff);
      bits -= 8;
    }
  }
  return Buffer.from(out);
}

function parseCode(code) {
  let s = String(code || '').toUpperCase().replace(/[-\s]/g, '');
  if (s.startsWith(HEAD)) s = s.slice(HEAD.length);
  const buf = base32Decode(s.replace(/=+$/, ''));
  if (!buf || buf.length !== 16) throw new Error('كود الاقتران غير صالح');
  return buf;
}

function derive(secret, info, len) {
  return Buffer.from(crypto.hkdfSync('sha256', secret, SALT, Buffer.from(info), len));
}

function keysFrom(secret) {
  const seed = derive(secret, 'sig', 32);
  const priv = crypto.createPrivateKey({
    key: Buffer.concat([Buffer.from('302e020100300506032b657004220420', 'hex'), seed]),
    format: 'der',
    type: 'pkcs8',
  });
  const spki = crypto.createPublicKey(priv).export({ format: 'der', type: 'spki' });
  return {
    topic: derive(secret, 'topic', 16).toString('hex'),
    encKey: derive(secret, 'enc', 32),
    pubRaw: spki.subarray(spki.length - 32),
    pubKey: crypto.createPublicKey({ key: spki, format: 'der', type: 'spki' }),
  };
}

function sigInput(env) {
  return Buffer.from(`${DOMAIN}\n${env.serial}\n${env.at}\n${env.pub}\n${env.ct}`);
}

function aad(env) {
  return Buffer.from(`${DOMAIN}\n${env.serial}\n${env.at}\n${env.pub}`);
}

// openReport: بيرجّع {serial, at, text} أو بيرمي خطأ. التوقيع الأول، بعدين الفك.
function openReport(k, raw) {
  const env = typeof raw === 'string' ? JSON.parse(raw) : raw;
  if (!env || env.v !== 1) throw new Error('نسخة رسالة غير معروفة');
  const pub = Buffer.from(env.pub || '', 'base64');
  if (pub.length !== 32 || !pub.equals(k.pubRaw)) throw new Error('المفتاح العام مش مطابق للكود');
  const sig = Buffer.from(env.sig || '', 'base64');
  if (sig.length !== 64) throw new Error('توقيع تالف');
  if (!crypto.verify(null, sigInput(env), k.pubKey, sig)) throw new Error('توقيع غير مطابق');
  // الوقت جوه التوقيع، فالقيمة دي موثوقة؛ بنتحقق إنها صالحة وبنعرضها، ومش بنرفض
  // تقريرًا بسبب عمره.
  const serial = Number(env.serial);
  if (!Number.isSafeInteger(serial) || serial < 1) throw new Error('رقم تسلسلي غير صالح');
  if (typeof env.at !== 'string' || Number.isNaN(Date.parse(env.at))) throw new Error('وقت غير صالح');
  const sealed = Buffer.from(env.ct || '', 'base64');
  if (sealed.length < 12 + 16) throw new Error('نص مشفّر تالف');
  const nonce = sealed.subarray(0, 12);
  const tag = sealed.subarray(sealed.length - 16);
  const body = sealed.subarray(12, sealed.length - 16);
  const d = crypto.createDecipheriv('chacha20-poly1305', k.encKey, nonce, { authTagLength: 16 });
  d.setAAD(aad(env));
  d.setAuthTag(tag);
  const text = Buffer.concat([d.update(body), d.final()]).toString('utf8');
  return { serial, at: env.at, text };
}

function loadState() {
  try {
    const o = JSON.parse(fs.readFileSync(STATE_FILE, 'utf8'));
    if (o && typeof o === 'object' && !Array.isArray(o)) return o;
  } catch {
    /* ملف مش موجود أو تالف: بنبدأ من صفر */
  }
  return {};
}

function saveState(state) {
  const tmp = STATE_FILE + '.tmp';
  try {
    fs.writeFileSync(tmp, JSON.stringify(state), { mode: 0o600 });
    fs.renameSync(tmp, STATE_FILE);
    return true;
  } catch {
    return false;
  }
}

function normalize(input) {
  const s = input.trim();
  if (!s) return [];
  if (s.startsWith('[')) {
    return JSON.parse(s).map((m) => (m && typeof m.message === 'string' ? m.message : m));
  }
  if (s.startsWith('{')) {
    const o = JSON.parse(s);
    return [typeof o.message === 'string' ? o.message : o];
  }
  return s.split('\n').filter(Boolean).map((l) => {
    const o = JSON.parse(l);
    return typeof o.message === 'string' ? o.message : o;
  });
}

async function loadMessages(files, topic) {
  if (files.length) return files.flatMap((f) => normalize(fs.readFileSync(f, 'utf8')));
  const res = await fetch(`https://ntfy.sh/${topic}/json?poll=1&since=all`);
  if (!res.ok) throw new Error('ntfy رجع ' + res.status);
  return normalize(await res.text());
}

async function readStdin() {
  if (process.stdin.isTTY) return '';
  let d = '';
  for await (const chunk of process.stdin) d += chunk;
  return d.trim();
}

async function resolveCode(argv) {
  if (process.env.LTB_CODE && process.env.LTB_CODE.trim()) {
    return { code: process.env.LTB_CODE.trim(), files: argv };
  }
  const piped = await readStdin();
  if (piped) return { code: piped.split('\n')[0].trim(), files: argv };
  if (argv.length && argv[0].toUpperCase().startsWith(HEAD)) {
    return { code: argv[0], files: argv.slice(1) };
  }
  throw new Error('مفيش كود اقتران. حطه في LTB_CODE أو على stdin (argv مبقى مستحب لأنه بيتسجل في تاريخ الشل).');
}

let codeArg;
let files;
try {
  const r = await resolveCode(process.argv.slice(2));
  codeArg = r.code;
  files = r.files;
} catch (e) {
  console.error(e.message);
  console.error('الاستخدام: LTB_CODE=\'LTB1-…\' node tools/read-report.mjs [ملف-رسائل.json ...]');
  process.exit(1);
}

const k = keysFrom(parseCode(codeArg));
const msgs = await loadMessages(files, k.topic);

// الأول: تحقق وفك لكل رسالة، وجمع اللي عدّى بس.
const verified = [];
let bad = 0;
for (const m of msgs) {
  try {
    verified.push(openReport(k, m));
  } catch {
    bad++;
  }
}

// بعدين: ترتيب بالرقم التسلسلي تصاعديًا قبل أي رفض، عشان ترتيب وصول الرسائل
// من ntfy ما يخليش رسالة قديمة تتحسب «مكرر» وهي مش مكررة.
verified.sort((a, b) => a.serial - b.serial);

// منع إعادة الإرسال: أعلى رقم اتشاف قبل كده لهذا الاقتران.
const state = loadState();
const floor = Number.isSafeInteger(state[k.topic]) ? state[k.topic] : 0;

const rows = [];
let ok = 0;
let dup = 0;
let last = floor;
for (const r of verified) {
  if (r.serial <= last) {
    dup++;
    continue;
  }
  last = r.serial;
  ok++;
  rows.push(r);
}

for (const r of rows) {
  console.log(`── تقرير رقم ${r.serial} — ${r.at}`);
  console.log(r.text);
  console.log('');
}

let stateNote = '';
if (last > floor) {
  state[k.topic] = last;
  stateNote = saveState(state)
    ? ` · اتحفظ آخر رقم ${last} في ${path.basename(STATE_FILE)}`
    : ' · تحذير: مش قادر أحفظ آخر رقم، فمنع التكرار بين التشغيلات مش مضمون';
}

console.log(`مقروء: ${ok} · مرفوض (توقيع/تشفير): ${bad} · مكرر أو أقدم: ${dup} · آخر رقم: ${last}${stateNote}`);
if (bad > 0) process.exitCode = 2;
