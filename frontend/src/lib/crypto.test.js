// @vitest-environment node
import { describe, it, expect } from 'vitest'
import { newContext, encryptText, decryptText, encryptBytes, decryptBytes, parseEnvelope } from './crypto.js'

const ITER = 1000 // fast for tests; the app uses ENCRYPTION_PBKDF2_ITERATIONS

describe('text', () => {
  it('round-trips and needs the right passphrase', async () => {
    const ctx = await newContext('correct horse', ITER)
    const body = await encryptText(ctx, 'secret **markdown** ✓')
    expect(body).toMatch(/^[A-Za-z0-9+/=]+$/)
    expect(body).not.toContain('secret')
    expect(await decryptText(body, 'correct horse')).toBe('secret **markdown** ✓')
    await expect(decryptText(body, 'wrong')).rejects.toThrow()
  })

  it('stores salt, IV and iterations in the envelope', async () => {
    const ctx = await newContext('p', ITER)
    const env = parseEnvelope(await encryptText(ctx, 'x'))
    expect(env.v).toBe(1)
    expect(env.iter).toBe(ITER)
    expect(atob(env.salt).length).toBe(16)
    expect(atob(env.iv).length).toBe(12)
  })

  it('uses a new IV every time', async () => {
    const ctx = await newContext('p', ITER)
    const a = parseEnvelope(await encryptText(ctx, 'same'))
    const b = parseEnvelope(await encryptText(ctx, 'same'))
    expect(a.iv).not.toBe(b.iv)
    expect(a.salt).toBe(b.salt) // one key per message
  })

  it('rejects things that are not envelopes', () => {
    expect(parseEnvelope('hello')).toBeNull()
    expect(parseEnvelope(btoa('{"v":2}'))).toBeNull()
  })
})

describe('bytes', () => {
  it('round-trips files', async () => {
    const ctx = await newContext('pw', ITER)
    const data = new Uint8Array(70000).map((_, i) => i % 251)
    const enc = await encryptBytes(ctx, data)
    expect(String.fromCharCode(...enc.slice(0, 4))).toBe('QSE1')
    const dec = await decryptBytes(enc.buffer, 'pw')
    expect(dec).toEqual(data)
    await expect(decryptBytes(enc, 'nope')).rejects.toThrow()
    await expect(decryptBytes(new Uint8Array([1, 2, 3]), 'pw')).rejects.toThrow()
  })
})
