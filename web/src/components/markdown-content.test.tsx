/** @vitest-environment jsdom */

import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { expandEmojiShortcodes, MarkdownContent, markdownToPlainText } from './markdown-content'

Object.defineProperty(globalThis, 'IS_REACT_ACT_ENVIRONMENT', { value: true, writable: true })

describe('MarkdownContent', () => {
  afterEach(() => {
    document.body.replaceChildren()
  })

  it('renders headings, paragraphs, inline formatting, lists, tasks, quotes, tables, code, links, and emoji', async () => {
    const sample = [
      '### :tada: 发布说明',
      '',
      '第一行内容',
      '第二行 **加粗** *斜体* ~~删除~~ `code` :rocket:',
      '',
      '> 温馨提示：请重启客户端',
      '',
      '- [x] 已完成事项',
      '- [ ] 待办事项',
      '',
      '| 模块 | 状态 |',
      '| --- | --- |',
      '| 公告 | :white_check_mark: |',
      '',
      '```bash',
      'echo "hello"',
      '```',
      '',
      '访问 [文档](https://docs.example.com) 或 [危险链接](javascript:alert(1)) 或 [钓鱼链接](https://user:pass@evil.example.com) ![图](https://cdn.example.com/a.png)',
    ].join('\n')

    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    await act(async () => {
      root.render(<MarkdownContent content={sample} />)
    })

    expect(container.querySelector('h5')?.textContent).toBe('🎉 发布说明')
    expect(container.querySelectorAll('p.soha-markdown-p')).toHaveLength(2)
    expect(container.querySelector('p.soha-markdown-p br')).not.toBeNull()
    expect(container.querySelector('strong')?.textContent).toBe('加粗')
    expect(container.querySelector('em')?.textContent).toBe('斜体')
    expect(container.querySelector('del')?.textContent).toBe('删除')
    expect(container.querySelector('code.soha-markdown-code')?.textContent).toBe('code')
    expect(container.textContent).toContain('🚀')
    expect(container.querySelector('blockquote.soha-markdown-quote')?.textContent).toContain('温馨提示')

    const checkboxes = container.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')
    expect(checkboxes).toHaveLength(2)
    expect(checkboxes[0].checked).toBe(true)
    expect(checkboxes[1].checked).toBe(false)

    expect(container.querySelector('table.soha-markdown-table')).not.toBeNull()
    expect(container.querySelector('td')?.textContent).toBe('公告')
    expect(container.textContent).toContain('✅')
    expect(container.querySelector('pre.soha-markdown-pre')?.textContent).toBe('echo "hello"')

    const links = container.querySelectorAll('a.soha-markdown-link')
    expect(links).toHaveLength(1)
    expect(links[0].getAttribute('href')).toBe('https://docs.example.com/')
    expect(links[0].getAttribute('target')).toBe('_blank')
    expect(links[0].getAttribute('rel')).toBe('noopener noreferrer')
    expect(links[0].getAttribute('referrerpolicy')).toBe('no-referrer')
    expect(container.textContent).toContain('危险链接')
    expect(container.textContent).toContain('钓鱼链接')
    expect(container.querySelector('[href^="javascript:"]')).toBeNull()
    expect(container.querySelector('[href*="user:pass"]')).toBeNull()
    expect(container.querySelector('img.soha-markdown-image')?.getAttribute('referrerpolicy')).toBe('no-referrer')

    await act(async () => root.unmount())
  })

  it('expands shortcodes and flattens markdown to plain text for list previews', () => {
    expect(expandEmojiShortcodes('Hello :tada: :unknown:')).toBe('Hello 🎉 :unknown:')
    expect(
      markdownToPlainText('### :sparkles: **重点**\n- [x] 已上线\n查看 [帮助](https://example.com)'),
    ).toBe('✨ 重点 ☑ 已上线 查看 帮助')
  })
})
