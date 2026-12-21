// Converts the rich editor's HTML into Markdown (what is stored), using Turndown with a few rules:
// underline → <u>…</u>, strike → ~~…~~, code blocks keep their language, and attachment URLs go
// back to qs-file:<id> references.

import TurndownService from 'turndown'

const td = new TurndownService({
  headingStyle: 'atx',
  hr: '---',
  bulletListMarker: '-',
  codeBlockStyle: 'fenced',
  fence: '```',
  emDelimiter: '*',
  strongDelimiter: '**',
  linkStyle: 'inlined',
})

td.addRule('underline', {
  filter: ['u'],
  replacement: (content) => (content.trim() ? `<u>${content}</u>` : content),
})

td.addRule('strike', {
  filter: ['s', 'del', 'strike'],
  replacement: (content) => (content.trim() ? `~~${content}~~` : content),
})

td.addRule('fencedCode', {
  filter: (node) => node.nodeName === 'PRE' && node.firstChild && node.firstChild.nodeName === 'CODE',
  replacement: (_content, node) => {
    const code = node.firstChild
    const lang = (/language-([\w+#.-]+)/.exec(code.getAttribute('class') || '') || [])[1] || ''
    const text = code.textContent.replace(/\n$/, '')
    let fence = '```'
    while (text.includes(fence)) fence += '`'
    return `\n\n${fence}${lang}\n${text}\n${fence}\n\n`
  },
})

// Tiptap wraps every list item's text in <p>, which Turndown would turn into a loose list with
// blank lines between items. Paragraphs directly inside an <li> are therefore emitted without the
// surrounding blank lines (a second paragraph in one item still starts on its own line).
td.addRule('listParagraph', {
  filter: (node) => node.nodeName === 'P' && node.parentNode && node.parentNode.nodeName === 'LI',
  replacement: (content, node) => (node.previousElementSibling ? `\n${content}\n` : `${content}\n`),
})

// List items as "- item" / "1. item" with a two-or-three space indent for nested content,
// instead of Turndown's default "-   item".
td.addRule('listItem', {
  filter: 'li',
  replacement: (content, node, options) => {
    const parent = node.parentNode
    let prefix = `${options.bulletListMarker} `
    if (parent.nodeName === 'OL') {
      const start = Number(parent.getAttribute('start')) || 1
      prefix = `${start + Array.prototype.indexOf.call(parent.children, node)}. `
    }
    const indent = ' '.repeat(prefix.length)
    const body = content.replace(/^\n+/, '').replace(/\n+$/, '\n').replace(/\n(?!$)/gm, `\n${indent}`)
    return prefix + body + (node.nextSibling && !/\n$/.test(body) ? '\n' : '')
  },
})

// Tiptap keeps empty paragraphs as <p></p>; Turndown drops them, which is what we want.

// htmlToMarkdown turns editor HTML into Markdown. `urlToId` maps the URLs used for attachments in
// the editor (blob: or /api/... URLs) to their file ids.
export function htmlToMarkdown(html, urlToId = {}) {
  let md = td.turndown(html || '')
  for (const [url, id] of Object.entries(urlToId)) {
    md = md.split(url).join(`qs-file:${id}`)
  }
  // files of this topic referred to by their API URL
  md = md.replace(/\/api\/topics\/[a-z0-9_-]+\/files\/([A-Za-z0-9_-]{10,40})(\?download=1)?/g, 'qs-file:$1')
  return md.replace(/\n{3,}/g, '\n\n').trim()
}
