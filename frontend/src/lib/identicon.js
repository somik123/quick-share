// A small GitHub-style avatar: a 5×5 grid, mirrored left to right, in one colour picked from the
// seed. Pure function so the same seed always gives the same picture.

function hashBytes(seed) {
  // FNV-1a, run repeatedly to get 16 bytes from any string
  const out = []
  let h = 0x811c9dc5
  for (let round = 0; out.length < 16; round++) {
    for (let i = 0; i < seed.length; i++) {
      h ^= seed.charCodeAt(i) + round
      h = Math.imul(h, 0x01000193) >>> 0
    }
    out.push(h & 0xff, (h >>> 8) & 0xff, (h >>> 16) & 0xff, (h >>> 24) & 0xff)
  }
  return out
}

export function identicon(seed) {
  const b = hashBytes(String(seed || 'anonymous'))
  const hue = Math.round((b[0] / 255) * 360)
  const color = `hsl(${hue} 55% 50%)`
  const cells = []
  for (let y = 0; y < 5; y++) {
    for (let x = 0; x < 3; x++) {
      if (b[1 + y * 3 + x] % 2 === 0) {
        cells.push({ x, y })
        if (x < 2) cells.push({ x: 4 - x, y })
      }
    }
  }
  return { color, cells }
}
