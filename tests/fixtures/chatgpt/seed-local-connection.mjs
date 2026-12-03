import { createCipheriv, randomBytes } from 'node:crypto';

const key = Buffer.from(process.env.AP_CHATGPT_CREDENTIAL_KEY ?? '', 'base64');
if (key.length !== 32) throw new Error('fixture credential key must be 32 bytes');
const nonce = randomBytes(12);
const cipher = createCipheriv('aes-256-gcm', key, nonce);
cipher.setAAD(Buffer.from('agent-platform-chatgpt-v1'));
const plaintext = Buffer.from(JSON.stringify({ access_token: 'fixture-access', refresh_token: 'fixture-refresh', id_token: 'fixture-id', scope: 'chatgpt.tokens.use.direct', expires_in: 3600 }));
const encrypted = Buffer.concat([nonce, cipher.update(plaintext), cipher.final(), cipher.getAuthTag()]);
process.stdout.write(encrypted.toString('hex'));
