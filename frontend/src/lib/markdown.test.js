import { describe, it, expect } from 'vitest'
import { render, renderPlain, fileIdsIn } from './markdown.js'

const dom = (html) => {
  const d = document.createElement('div')
  d.innerHTML = html
  return d
}

describe('render', () => {
  it('formats Markdown', () => {
    const d = dom(render('**bold** *it* ~~gone~~ `code`'))
    expect(d.querySelector('strong').textContent).toBe('bold')
    expect(d.querySelector('em').textContent).toBe('it')
    expect(d.querySelector('s')).not.toBeNull()
    expect(d.querySelector('code').textContent).toBe('code')
  })

  it('keeps raw HTML as text, except <u>', () => {
    const d = dom(render('<script>alert(1)</script> <img src=x onerror=alert(1)> <u>under</u> <b>no</b>'))
    expect(d.querySelector('script')).toBeNull()
    expect(d.querySelector('img')).toBeNull()
    expect(d.querySelector('b')).toBeNull()
    expect(d.querySelector('u').textContent).toBe('under')
    expect(d.textContent).toContain('<script>')
  })

  it('drops dangerous links', () => {
    const d = dom(render('[x](javascript:alert(1)) [y](data:text/html,hi) [ok](https://example.com)'))
    const hrefs = [...d.querySelectorAll('a')].map((a) => a.getAttribute('href'))
    expect(hrefs).toEqual(['https://example.com'])
    expect(d.querySelector('a').getAttribute('target')).toBe('_blank')
    expect(d.querySelector('a').getAttribute('rel')).toContain('noopener')
  })

  it('code blocks get a language label, highlighting and a copy button', () => {
    const d = dom(render('```js\nconst a = 1\n```'))
    expect(d.querySelector('.code-lang').textContent).toBe('js')
    expect(d.querySelector('[data-copy-code]')).not.toBeNull()
    expect(d.querySelector('pre code.hljs')).not.toBeNull()
    expect(d.querySelector('pre').textContent).toBe('const a = 1')
    expect(d.querySelector('.hljs-keyword')).not.toBeNull()
  })

  it('escapes HTML inside code blocks', () => {
    const d = dom(render('```html\n<img src=x onerror=alert(1)>\n```'))
    expect(d.querySelector('img')).toBeNull()
    expect(d.querySelector('pre').textContent).toContain('<img')
  })

  it('points qs-file references at the topic', () => {
    const id = 'AbCdEfGhIjKlMnOp'
    const d = dom(render(`![pic](qs-file:${id}) [doc](qs-file:${id})`, { topic: 'notes' }))
    expect(d.querySelector('img').getAttribute('src')).toBe(`/api/topics/notes/files/${id}`)
    expect(d.querySelector('img').getAttribute('data-qs-file')).toBe(id)
    expect(d.querySelector('a').getAttribute('href')).toBe(`/api/topics/notes/files/${id}`)
  })

  it('encrypted files get no URL (the card decrypts them)', () => {
    const id = 'AbCdEfGhIjKlMnOp'
    const d = dom(render(`![pic](qs-file:${id})`, { topic: 't', files: { [id]: { encrypted: true } } }))
    expect(d.querySelector('img').hasAttribute('src')).toBe(false)
  })

  it('turns pictures from other sites into links', () => {
    const d = dom(render('![tracker](https://evil.example/pixel.png)'))
    expect(d.querySelector('img')).toBeNull()
    expect(d.querySelector('a').getAttribute('href')).toBe('https://evil.example/pixel.png')
  })

  it('single line breaks are kept', () => {
    const d = dom(render('line one\nline two'))
    expect(d.querySelector('br')).not.toBeNull()
  })
})

describe('renderPlain', () => {
  it('has no code tools', () => {
    const d = dom(renderPlain('```py\nprint(1)\n```'))
    expect(d.querySelector('button')).toBeNull()
    expect(d.querySelector('code').className).toBe('language-py')
  })
})

describe('fileIdsIn', () => {
  it('finds references', () => {
    expect(fileIdsIn('![a](qs-file:AAAAAAAAAAAA) [b](qs-file:BBBBBBBBBBBB)')).toEqual(['AAAAAAAAAAAA', 'BBBBBBBBBBBB'])
  })
})
