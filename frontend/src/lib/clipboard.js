// Copying. The Clipboard API only works on HTTPS (or localhost); on plain HTTP the old
// execCommand('copy') is used, which also copies formatting when a rendered element is selected.

function fallbackCopyText(text) {
  const ta = document.createElement('textarea')
  ta.value = text
  ta.setAttribute('readonly', '')
  ta.style.position = 'fixed'
  ta.style.opacity = '0'
  document.body.appendChild(ta)
  ta.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } finally {
    ta.remove()
  }
  if (!ok) throw new Error('Copy failed')
}

export async function copyText(text) {
  if (navigator.clipboard?.writeText && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text)
      return
    } catch {
      // fall back below
    }
  }
  fallbackCopyText(text)
}

// copyRich puts formatted HTML and plain text on the clipboard: pasting into Word, Teams or an
// e-mail keeps bold/underline/lists; pasting into a terminal or code editor gives plain text.
export async function copyRich(element) {
  const clone = element.cloneNode(true)
  for (const el of clone.querySelectorAll('.code-head, button')) el.remove()
  const html = clone.innerHTML
  const plain = element.innerText.replace(/\n{3,}/g, '\n\n').trim()
  if (window.ClipboardItem && navigator.clipboard?.write && window.isSecureContext) {
    try {
      await navigator.clipboard.write([
        new ClipboardItem({
          'text/html': new Blob([html], { type: 'text/html' }),
          'text/plain': new Blob([plain], { type: 'text/plain' }),
        }),
      ])
      return
    } catch {
      // fall back below
    }
  }
  // Fallback: select a hidden copy of the content and let the browser copy it with formatting.
  const holder = document.createElement('div')
  holder.innerHTML = html
  holder.style.position = 'fixed'
  holder.style.left = '-9999px'
  document.body.appendChild(holder)
  const range = document.createRange()
  range.selectNodeContents(holder)
  const sel = window.getSelection()
  sel.removeAllRanges()
  sel.addRange(range)
  let ok = false
  try {
    ok = document.execCommand('copy')
  } finally {
    sel.removeAllRanges()
    holder.remove()
  }
  if (!ok) await copyText(plain)
}
