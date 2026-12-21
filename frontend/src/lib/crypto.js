// End-to-end encryption of a message and its files, in the browser only (Web Crypto).
//
// Key: PBKDF2-SHA256(passphrase, 16-byte random salt, N iterations) → AES-GCM 256.
// One key per message: the text and every attached file share salt and iterations but each gets
// its own random 12-byte IV, so the slow key derivation runs once per message.
//
// Text envelope (stored as the message body): base64(JSON {v:1, kdf, iter, salt, iv, ct}).
// File format: "QSE1" | salt (16) | iv (12) | iterations (uint32, big-endian) | ciphertext.
// The passphrase never leaves the browser.

const enc = new TextEncoder()
const dec = new TextDecoder()
const FILE_MAGIC = [0x51, 0x53, 0x45, 0x31] // "QSE1"

export function cryptoAvailable() {
  return !!globalThis.crypto?.subtle && globalThis.isSecureContext !== false
}

export function toBase64(bytes) {
  let s = ''
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  return btoa(s)
}

export function fromBase64(b64) {
  const s = atob(b64.replace(/\s+/g, ''))
  const out = new Uint8Array(s.length)
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i)
  return out
}

const keyCache = new Map() // `${pass}|${salt}|${iter}` → CryptoKey (memory only)

async function deriveKey(pass, salt, iter) {
  const cacheKey = `${pass}|${toBase64(salt)}|${iter}`
  if (keyCache.has(cacheKey)) return keyCache.get(cacheKey)
  const base = await crypto.subtle.importKey('raw', enc.encode(pass), 'PBKDF2', false, ['deriveKey'])
  const key = await crypto.subtle.deriveKey({ name: 'PBKDF2', salt, iterations: iter, hash: 'SHA-256' }, base,
    { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt'])
  if (keyCache.size > 50) keyCache.clear()
  keyCache.set(cacheKey, key)
  return key
}

// newContext prepares the key for one message.
export async function newContext(pass, iterations) {
  const salt = crypto.getRandomValues(new Uint8Array(16))
  return { salt, iter: iterations, key: await deriveKey(pass, salt, iterations) }
}

export async function encryptText(ctx, text) {
  const iv = crypto.getRandomValues(new Uint8Array(12))
  const ct = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, ctx.key, enc.encode(text)))
  const env = { v: 1, kdf: 'pbkdf2-sha256', iter: ctx.iter, salt: toBase64(ctx.salt), iv: toBase64(iv), ct: toBase64(ct) }
  return toBase64(enc.encode(JSON.stringify(env)))
}

export function parseEnvelope(body) {
  try {
    const env = JSON.parse(dec.decode(fromBase64(body)))
    if (env && env.v === 1 && env.kdf === 'pbkdf2-sha256' && env.salt && env.iv && env.ct && env.iter > 0) return env
  } catch {
    // not an envelope
  }
  return null
}

// decryptText throws when the passphrase is wrong (or the data was changed).
export async function decryptText(body, pass) {
  const env = parseEnvelope(body)
  if (!env) throw new Error('Not an encrypted message.')
  const key = await deriveKey(pass, fromBase64(env.salt), env.iter)
  const pt = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: fromBase64(env.iv) }, key, fromBase64(env.ct))
  return dec.decode(pt)
}

export async function encryptBytes(ctx, bytes) {
  const iv = crypto.getRandomValues(new Uint8Array(12))
  const ct = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, ctx.key, bytes))
  const out = new Uint8Array(4 + 16 + 12 + 4 + ct.length)
  out.set(FILE_MAGIC, 0)
  out.set(ctx.salt, 4)
  out.set(iv, 20)
  new DataView(out.buffer).setUint32(32, ctx.iter)
  out.set(ct, 36)
  return out
}

export async function decryptBytes(data, pass) {
  const bytes = data instanceof Uint8Array ? data : new Uint8Array(data)
  if (bytes.length < 36 || FILE_MAGIC.some((b, i) => bytes[i] !== b)) throw new Error('Not an encrypted file.')
  const salt = bytes.slice(4, 20)
  const iv = bytes.slice(20, 32)
  const iter = new DataView(bytes.buffer, bytes.byteOffset).getUint32(32)
  const key = await deriveKey(pass, salt, iter)
  return new Uint8Array(await crypto.subtle.decrypt({ name: 'AES-GCM', iv }, key, bytes.slice(36)))
}
