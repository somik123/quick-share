// Text helpers for times and sizes.

const UNITS = [
  ['year', 525960],
  ['month', 43200],
  ['week', 10080],
  ['day', 1440],
  ['hour', 60],
  ['min', 1],
]

const plural = (n, unit) => `${n} ${unit}${n === 1 ? '' : 's'}`

// expiryLabel(2880) → "2 days"; uses the largest unit that divides the minutes exactly.
export function expiryLabel(minutes) {
  for (const [unit, size] of UNITS) {
    if (minutes >= size && minutes % size === 0) return plural(minutes / size, unit)
  }
  return plural(minutes, 'min')
}

// duration in seconds → "3 days", "5 hours", "2 mins", "now"
export function roughDuration(seconds) {
  const minutes = Math.floor(Math.abs(seconds) / 60)
  if (minutes < 1) return 'less than a minute'
  for (const [unit, size] of UNITS) {
    if (minutes >= size) return plural(Math.floor(minutes / size), unit)
  }
  return plural(minutes, 'min')
}

export function timeAgo(unix, now = Date.now() / 1000) {
  const s = now - unix
  if (s < 60) return 'just now'
  return `${roughDuration(s)} ago`
}

export function timeLeft(unix, now = Date.now() / 1000) {
  const s = unix - now
  if (s <= 0) return 'expired'
  return `in ${roughDuration(s)}`
}

export function fullDate(unix) {
  return new Date(unix * 1000).toLocaleString()
}

export function fileSize(bytes) {
  if (bytes < 1024) return `${bytes} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let n = bytes / 1024
  let i = 0
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024
    i++
  }
  return `${n < 10 ? n.toFixed(1) : Math.round(n)} ${units[i]}`
}
