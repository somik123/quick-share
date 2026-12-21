import { describe, it, expect } from 'vitest'
import { htmlToMarkdown } from './richtext.js'
import { renderPlain } from './markdown.js'

describe('htmlToMarkdown', () => {
  it('converts formatting', () => {
    const md = htmlToMarkdown('<p><strong>b</strong> <em>i</em> <u>u</u> <s>s</s> <code>c</code></p>')
    expect(md).toBe('**b** *i* <u>u</u> ~~s~~ `c`')
  })

  it('keeps the code block language', () => {
    const md = htmlToMarkdown('<pre><code class="language-python">print("hi")\n</code></pre>')
    expect(md).toBe('```python\nprint("hi")\n```')
  })

  it('uses a longer fence when the code contains ```', () => {
    const md = htmlToMarkdown('<pre><code>a ``` b</code></pre>')
    expect(md).toBe('````\na ``` b\n````')
  })

  it('maps attachment URLs back to qs-file references', () => {
    const md = htmlToMarkdown(
      '<p><img src="blob:http://x/123" alt="pic"> <a href="/api/topics/notes/files/AbCdEfGhIjKl">doc</a></p>',
      { 'blob:http://x/123': 'ZZZZZZZZZZZZ' },
    )
    expect(md).toBe('![pic](qs-file:ZZZZZZZZZZZZ) [doc](qs-file:AbCdEfGhIjKl)')
  })

  it('escapes characters that would become formatting', () => {
    expect(htmlToMarkdown('<p>2 * 3 = 6</p>')).toBe('2 \\* 3 = 6')
  })

  it('lists and headings', () => {
    expect(htmlToMarkdown('<h2>T</h2><ul><li><p>a</p></li><li><p>b</p></li></ul>')).toBe('## T\n\n- a\n- b')
  })

  it('ordered and nested lists', () => {
    expect(htmlToMarkdown('<ol><li><p>a</p></li><li><p>b</p></li></ol>')).toBe('1. a\n2. b')
    expect(htmlToMarkdown('<ol start="3"><li><p>c</p></li></ol>')).toBe('3. c')
    expect(htmlToMarkdown('<ul><li><p>a</p><ul><li><p>b</p></li></ul></li><li><p>c</p></li></ul>')).toBe('- a\n  - b\n- c')
  })
})

describe('round trip Markdown → editor HTML → Markdown', () => {
  const cases = [
    '**bold** and *italic*',
    '<u>under</u> and ~~strike~~',
    '```go\nfmt.Println("x")\n```',
    '> quoted',
    '[link](https://example.com)',
  ]
  for (const md of cases) {
    it(md.split('\n')[0], () => {
      expect(htmlToMarkdown(renderPlain(md))).toBe(md)
    })
  }
})
