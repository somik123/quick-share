// Turns a message's Markdown into safe HTML.
//
// markdown-it with raw HTML OFF (only <u>…</u> is let through, for underline) → highlight.js for
// code blocks (each gets a header with its language and a Copy button) → DOMPurify. Links open in a
// new tab. `qs-file:<id>` links and images point at the topic's file URLs. Pictures from other
// sites are turned into links (the page only loads pictures from this server).

import MarkdownIt from 'markdown-it'
import DOMPurify from 'dompurify'
import hljs from 'highlight.js/lib/common'
import { fileUrl } from './api.js'

const escapeHtml = (s) =>
  s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')

// Inline rule: <u> and </u> become underline tokens; any other HTML stays escaped text.
function underline(md) {
  md.inline.ruler.before('text', 'u_tag', (state, silent) => {
    const src = state.src.slice(state.pos, state.pos + 4)
    let type
    if (src.startsWith('<u>')) type = 'u_open'
    else if (src.startsWith('</u>')) type = 'u_close'
    else return false
    if (!silent) state.push(type, 'u', type === 'u_open' ? 1 : -1)
    state.pos += type === 'u_open' ? 3 : 4
    return true
  })
}

function highlight(code, lang) {
  if (lang && hljs.getLanguage(lang)) {
    try {
      return hljs.highlight(code, { language: lang, ignoreIllegals: true }).value
    } catch {
      // fall through
    }
  }
  if (code.length < 20000) {
    try {
      return hljs.highlightAuto(code).value
    } catch {
      // fall through
    }
  }
  return escapeHtml(code)
}

function makeRenderer({ codeTools }) {
  const md = new MarkdownIt({ html: false, linkify: true, breaks: true, typographer: false })
  md.use(underline)
  md.validateLink = (url) => {
    const u = url.trim().toLowerCase()
    return !/^(javascript|vbscript|data|file):/.test(u) || /^data:image\/(png|jpeg|gif|webp);/.test(u)
  }
  md.renderer.rules.fence = (tokens, idx) => {
    const token = tokens[idx]
    const lang = (token.info || '').trim().split(/\s+/)[0].toLowerCase()
    const code = token.content.replace(/\n$/, '')
    if (!codeTools) {
      const cls = lang ? ` class="language-${escapeHtml(lang)}"` : ''
      return `<pre><code${cls}>${escapeHtml(code)}</code></pre>\n`
    }
    const label = lang ? escapeHtml(lang) : 'code'
    return (
      `<div class="code-block"><div class="code-head"><span class="code-lang">${label}</span>` +
      `<button type="button" class="btn btn-sm code-copy" data-copy-code>Copy</button></div>` +
      `<pre><code class="hljs${lang ? ` language-${escapeHtml(lang)}` : ''}">${highlight(code, lang)}</code></pre></div>\n`
    )
  }
  md.renderer.rules.code_block = md.renderer.rules.fence
  return md
}

const viewer = makeRenderer({ codeTools: true })
const plain = makeRenderer({ codeTools: false })

// Rewrite qs-file: references to real URLs. `files` maps id → file (from the message), `local`
// maps id → a URL to use instead (e.g. a blob: URL while composing).
function resolveFiles(root, topic, files, local) {
  for (const el of root.querySelectorAll('a[href], img[src]')) {
    const attr = el.tagName === 'A' ? 'href' : 'src'
    const value = el.getAttribute(attr) || ''
    const m = /^qs-file:([A-Za-z0-9_-]{10,40})$/.exec(value)
    if (m) {
      const id = m[1]
      el.setAttribute('data-qs-file', id)
      const f = files?.[id]
      if (local?.[id]) el.setAttribute(attr, local[id])
      else if (f?.encrypted) {
        if (el.tagName === 'A') el.setAttribute('href', '#')
        else el.removeAttribute('src')
      }
      else el.setAttribute(attr, fileUrl(topic, id))
      continue
    }
    if (el.tagName === 'IMG' && !/^(\/api\/|blob:|data:image\/)/.test(value)) {
      // pictures from other sites: show a link instead of loading them
      const a = root.ownerDocument.createElement('a')
      a.setAttribute('href', value)
      a.textContent = el.getAttribute('alt') || value
      el.replaceWith(a)
    }
  }
  for (const a of root.querySelectorAll('a[href]')) {
    if (!a.hasAttribute('data-qs-file')) {
      a.setAttribute('target', '_blank')
      a.setAttribute('rel', 'noopener noreferrer nofollow')
    }
  }
}

const purifyConfig = {
  ALLOWED_TAGS: ['p', 'br', 'hr', 'strong', 'em', 'u', 's', 'del', 'code', 'pre', 'blockquote', 'ul', 'ol', 'li',
    'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'a', 'img', 'table', 'thead', 'tbody', 'tr', 'th', 'td', 'span', 'div',
    'button'],
  ALLOWED_ATTR: ['href', 'src', 'alt', 'title', 'class', 'target', 'rel', 'type', 'start', 'data-qs-file',
    'data-copy-code', 'style'],
  ALLOW_DATA_ATTR: false,
  ALLOWED_URI_REGEXP: /^(?:(?:https?|mailto|tel|qs-file|blob):|\/api\/|#|data:image\/(?:png|jpeg|gif|webp);)/i,
}

// style is only allowed for table alignment written by markdown-it
DOMPurify.addHook('uponSanitizeAttribute', (node, data) => {
  if (data.attrName === 'style' && !/^text-align:(left|right|center)$/.test(data.attrValue.replace(/\s/g, ''))) {
    data.keepAttr = false
  }
})

// render returns sanitised HTML for a message body.
export function render(markdown, { topic = '', files = {}, local = {} } = {}) {
  const raw = viewer.render(markdown || '')
  const clean = DOMPurify.sanitize(raw, { ...purifyConfig, RETURN_DOM: true })
  resolveFiles(clean, topic, files, local)
  return clean.innerHTML
}

// renderPlain is for loading Markdown into the rich editor: no code tools, no highlighting.
export function renderPlain(markdown, { topic = '', files = {}, local = {} } = {}) {
  const raw = plain.render(markdown || '')
  const clean = DOMPurify.sanitize(raw, { ...purifyConfig, RETURN_DOM: true })
  resolveFiles(clean, topic, files, local)
  return clean.innerHTML
}

// fileIdsIn lists the qs-file ids a body refers to.
export function fileIdsIn(markdown) {
  return [...(markdown || '').matchAll(/qs-file:([A-Za-z0-9_-]{10,40})/g)].map((m) => m[1])
}
