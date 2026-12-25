// قارئ نتائج القناة بالأمر: بيدور على نتيجة الأمر المحدد ويفك تشفيرها.
// الاستخدام: LTB_RES_KEY=<ملف> node tools/read-chan.mjs <cmdId> <topic> <dev> [دقائق]
import crypto from 'node:crypto';
import fs from 'node:fs';

const NTFY = 'https://ntfy.sh';
const RES_DOMAIN = 'ltb-chan-res-v1';
const RES_SALT = 'ltb-chan-res-v1';
const [cmdId, topicArg, dev, minsArg] = process.argv.slice(2);
if (!cmdId || !topicArg || !dev) { console.error('usage: <cmdId> <topic> <dev> [mins]'); process.exit(2); }
const keyPath = process.env.LTB_RES_KEY || '';
const seed = Buffer.from(fs.readFileSync(keyPath, 'utf8').trim(), 'base64');
const resPriv = crypto.createPrivateKey({ key: Buffer.concat([Buffer.from('302e020100300506032b656e04220420', 'hex'), seed]), format: 'der', type: 'pkcs8' });
const outTopic = (topicArg.startsWith('ltb-c-') ? topicArg : 'ltb-c-' + topicArg).replace(/^ltb-c-/, 'ltb-r-');
const mins = parseInt(minsArg || '15', 10);
const r = await fetch(`${NTFY}/${outTopic}/json?poll=1&since=${mins}m`);
const txt = await r.text();
for (const line of txt.split('\n')) {
  if (!line.trim()) continue;
  let env; try { env = JSON.parse(line); } catch (e) { continue; }
  if (env.event !== 'message' || !env.message) continue;
  let p; try { p = JSON.parse(env.message); } catch (e) { continue; }
  if (!p || !p.e || !p.c) continue;
  try {
    const ephPub = crypto.createPublicKey({ key: Buffer.concat([Buffer.from('302a300506032b656e032100', 'hex'), Buffer.from(p.e, 'base64')]), format: 'der', type: 'spki' });
    const shared = crypto.diffieHellman({ privateKey: resPriv, publicKey: ephPub });
    const key = Buffer.from(crypto.hkdfSync('sha256', shared, Buffer.from(RES_SALT), Buffer.from('res'), 32));
    const raw = Buffer.from(p.c, 'base64');
    const nonce = raw.subarray(0, 12), tag = raw.subarray(raw.length - 16), body = raw.subarray(12, raw.length - 16);
    const d = crypto.createDecipheriv('chacha20-poly1305', key, nonce, { authTagLength: 16 });
    d.setAAD(Buffer.from(RES_DOMAIN + '\n' + cmdId + '\n' + dev));
    d.setAuthTag(tag);
    const out = Buffer.concat([d.update(body), d.final()]).toString('utf8');
    console.log(out);
  } catch (e) { /* مش ليّا أو مش الأمر ده */ }
}
