import { describe, it, expect } from 'vitest'
import { expiryLabel, fileSize, timeAgo, timeLeft } from './format.js'
import { identicon } from './identicon.js'

describe('expiryLabel', () => {
  it('names the default choices', () => {
    const labels = [5, 60, 1440, 2880, 10080, 43200, 129600, 525960, 5259600].map(expiryLabel)
    expect(labels).toEqual(['5 mins', '1 hour', '1 day', '2 days', '1 week', '1 month', '3 months', '1 year', '10 years'])
  })
  it('falls back to the largest unit that fits', () => {
    expect(expiryLabel(90)).toBe('90 mins')
    expect(expiryLabel(180)).toBe('3 hours')
  })
})

describe('times and sizes', () => {
  it('formats', () => {
    expect(timeAgo(1000, 1030)).toBe('just now')
    expect(timeAgo(1000, 1000 + 7200)).toBe('2 hours ago')
    expect(timeLeft(2000, 1000)).toBe('in 16 mins')
    expect(timeLeft(500, 2000)).toBe('expired')
    expect(fileSize(500)).toBe('500 B')
    expect(fileSize(1536)).toBe('1.5 KB')
    expect(fileSize(100 * 1024 * 1024)).toBe('100 MB')
  })
})

describe('identicon', () => {
  it('is the same for the same seed and mirrored', () => {
    const a = identicon('seed-1')
    expect(identicon('seed-1')).toEqual(a)
    expect(identicon('seed-2')).not.toEqual(a)
    for (const c of a.cells) expect(a.cells.some((o) => o.y === c.y && o.x === 4 - c.x)).toBe(true)
  })
})
