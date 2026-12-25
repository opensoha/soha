import { Fragment, memo, type ReactNode } from 'react'
import './markdown-content.css'

const EMOJI_SHORTCODES: Record<string, string> = {
  ':tada:': '🎉',
  ':rocket:': '🚀',
  ':warning:': '⚠️',
  ':white_check_mark:': '✅',
  ':check:': '✅',
  ':x:': '❌',
  ':wrench:': '🔧',
  ':bell:': '🔔',
  ':sparkles:': '✨',
  ':pushpin:': '📌',
  ':bulb:': '💡',
  ':fire:': '🔥',
  ':calendar:': '📅',
  ':lock:': '🔒',
  ':laptop:': '💻',
  ':package:': '📦',
  ':mega:': '📢',
  ':memo:': '📝',
  ':clock:': '🕒',
  ':info:': 'ℹ️',
  ':shield:': '🛡️',
  ':party:': '🥳',
}

const EMOJI_PATTERN = /:([a-z0-9_]+):/g

type Block =
  | { type: 'heading'; level: number; text: string }
  | { type: 'code'; language: string; code: string }
  | { type: 'blockquote'; lines: string[] }
  | { type: 'hr' }
  | { type: 'list'; ordered: boolean; items: { text: string; checked?: boolean }[] }
  | { type: 'table'; headers: string[]; rows: string[][] }
  | { type: 'paragraph'; lines: string[] }

export function expandEmojiShortcodes(text: string): string {
  return text.replace(EMOJI_PATTERN, (match) => EMOJI_SHORTCODES[match] ?? match)
}

export function parseSafeHttpUrl(raw: string): string | undefined {
  const trimmed = raw.trim()
  if (!trimmed) return undefined
  try {
    const parsed = new URL(trimmed)
    if (
      (parsed.protocol === 'http:' || parsed.protocol === 'https:') &&
      !parsed.username &&
      !parsed.password
    ) {
      return parsed.toString()
    }
    return undefined
  } catch {
    return undefined
  }
}

function splitTableRow(line: string): string[] {
  const trimmed = line.trim().replace(/^\|/, '').replace(/\|$/, '')
  return trimmed.split('|').map((cell) => cell.trim())
}

function isTableSeparator(line: string): boolean {
  const trimmed = line.trim()
  if (!trimmed.includes('|') || !trimmed.includes('-')) return false
  return /^\|?(\s*:?-{3,}:?\s*\|)+\s*:?-{3,}:?\s*\|?$/.test(trimmed)
}

function parseBlocks(source: string): Block[] {
  const lines = source.replace(/\r\n?/g, '\n').split('\n')
  const blocks: Block[] = []
  let i = 0

  while (i < lines.length) {
    const line = lines[i]
    const trimmed = line.trim()

    if (!trimmed) {
      i += 1
      continue
    }

    const fenceMatch = /^(`{3,}|~{3,})\s*([A-Za-z0-9_+.-]*)\s*$/.exec(trimmed)
    if (fenceMatch) {
      const fence = fenceMatch[1]
      const language = fenceMatch[2] || ''
      const codeLines: string[] = []
      i += 1
      while (i < lines.length) {
        if (lines[i].trim().startsWith(fence) && lines[i].trim().slice(fence.length).trim() === '') {
          i += 1
          break
        }
        codeLines.push(lines[i])
        i += 1
      }
      blocks.push({ type: 'code', language, code: codeLines.join('\n') })
      continue
    }

    if (/^(-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
      blocks.push({ type: 'hr' })
      i += 1
      continue
    }

    const headingMatch = /^(#{1,4})\s+(.+?)\s*#*$/.exec(trimmed)
    if (headingMatch) {
      blocks.push({ type: 'heading', level: headingMatch[1].length, text: headingMatch[2] })
      i += 1
      continue
    }

    if (line.includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1])) {
      const headers = splitTableRow(line)
      i += 2
      const rows: string[][] = []
      while (i < lines.length && lines[i].trim() && lines[i].includes('|')) {
        rows.push(splitTableRow(lines[i]))
        i += 1
      }
      blocks.push({ type: 'table', headers, rows })
      continue
    }

    if (trimmed.startsWith('>')) {
      const quoteLines: string[] = []
      while (i < lines.length && lines[i].trim().startsWith('>')) {
        quoteLines.push(lines[i].trim().replace(/^>\s?/, ''))
        i += 1
      }
      blocks.push({ type: 'blockquote', lines: quoteLines })
      continue
    }

    const ulMatch = /^\s*[-*+]\s+(.*)$/.exec(line)
    const olMatch = /^\s*\d+\.\s+(.*)$/.exec(line)
    if (ulMatch || olMatch) {
      const ordered = Boolean(olMatch)
      const items: { text: string; checked?: boolean }[] = []
      while (i < lines.length) {
        const match = ordered
          ? /^\s*\d+\.\s+(.*)$/.exec(lines[i])
          : /^\s*[-*+]\s+(.*)$/.exec(lines[i])
        if (!match) break
        const rawItem = match[1]
        const taskMatch = !ordered ? /^\[( |x|X)\]\s+(.*)$/.exec(rawItem) : null
        if (taskMatch) {
          items.push({ text: taskMatch[2], checked: taskMatch[1].toLowerCase() === 'x' })
        } else {
          items.push({ text: rawItem })
        }
        i += 1
      }
      blocks.push({ type: 'list', ordered, items })
      continue
    }

    const paraLines: string[] = [line]
    i += 1
    while (i < lines.length) {
      const next = lines[i]
      const nextTrim = next.trim()
      if (
        !nextTrim ||
        /^(`{3,}|~{3,})/.test(nextTrim) ||
        /^(#{1,4})\s+/.test(nextTrim) ||
        /^(-{3,}|\*{3,}|_{3,})$/.test(nextTrim) ||
        nextTrim.startsWith('>') ||
        /^\s*[-*+]\s+/.test(next) ||
        /^\s*\d+\.\s+/.test(next) ||
        (next.includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1]))
      ) {
        break
      }
      paraLines.push(next)
      i += 1
    }
    blocks.push({ type: 'paragraph', lines: paraLines })
  }

  return blocks
}

function stripInlineMarkdown(text: string): string {
  return expandEmojiShortcodes(text)
    .replace(/!\[([^\]]*)\]\(([^)\s]+)\)/g, '$1')
    .replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, '$1')
    .replace(/`([^`\n]+)`/g, '$1')
    .replace(/\*\*([^*\n]+)\*\*/g, '$1')
    .replace(/~~([^~\n]+)~~/g, '$1')
    .replace(/\*([^*\n]+)\*/g, '$1')
}

export function markdownToPlainText(source: string): string {
  if (!source) return ''
  const blocks = parseBlocks(source)
  const parts: string[] = []
  for (const block of blocks) {
    switch (block.type) {
      case 'heading':
        parts.push(stripInlineMarkdown(block.text))
        break
      case 'code':
        if (block.code.trim()) parts.push(block.code.trim().replace(/\s+/g, ' '))
        break
      case 'blockquote':
        parts.push(block.lines.map(stripInlineMarkdown).filter(Boolean).join(' '))
        break
      case 'hr':
        break
      case 'list':
        parts.push(
          block.items
            .map((item) => {
              const prefix =
                typeof item.checked === 'boolean' ? (item.checked ? '☑ ' : '☐ ') : ''
              return `${prefix}${stripInlineMarkdown(item.text)}`
            })
            .filter(Boolean)
            .join(' '),
        )
        break
      case 'table':
        parts.push(block.headers.map(stripInlineMarkdown).filter(Boolean).join(' / '))
        break
      case 'paragraph':
        parts.push(block.lines.map(stripInlineMarkdown).filter(Boolean).join(' '))
        break
    }
  }
  return parts.filter(Boolean).join(' ').replace(/\s+/g, ' ').trim()
}

function renderInline(
  text: string,
  keyPrefix: string,
  onOpenUrl?: (url: string) => void,
): ReactNode[] {
  const nodes: ReactNode[] = []
  const pattern =
    /(`[^`\n]+`)|(!\[([^\]]*)\]\(([^)\s]+)\))|(\[([^\]]+)\]\(([^)\s]+)\))|(\*\*([^*\n]+)\*\*)|(~~([^~\n]+)~~)|(\*([^*\n]+)\*)/g
  let lastIndex = 0
  let tokenIndex = 0
  let match: RegExpExecArray | null

  while ((match = pattern.exec(text)) !== null) {
    if (match.index > lastIndex) {
      nodes.push(expandEmojiShortcodes(text.slice(lastIndex, match.index)))
    }
    const key = `${keyPrefix}-${tokenIndex++}`
    if (match[1]) {
      nodes.push(
        <code className="soha-markdown-code" key={key}>
          {match[1].slice(1, -1)}
        </code>,
      )
    } else if (match[2]) {
      const alt = expandEmojiShortcodes(match[3] || '')
      const safeUrl = parseSafeHttpUrl(match[4])
      if (safeUrl) {
        nodes.push(
          <img
            alt={alt}
            className="soha-markdown-image"
            key={key}
            loading="lazy"
            referrerPolicy="no-referrer"
            src={safeUrl}
          />,
        )
      } else {
        nodes.push(alt || '图片')
      }
    } else if (match[5]) {
      const label = renderInline(match[6], `${key}-lbl`, onOpenUrl)
      const safeUrl = parseSafeHttpUrl(match[7])
      if (safeUrl) {
        if (onOpenUrl) {
          nodes.push(
            <button
              className="soha-markdown-link"
              data-href={safeUrl}
              key={key}
              onClick={() => onOpenUrl(safeUrl)}
              type="button"
            >
              {label}
            </button>,
          )
        } else {
          nodes.push(
            <a
              className="soha-markdown-link"
              href={safeUrl}
              key={key}
              referrerPolicy="no-referrer"
              rel="noopener noreferrer"
              target="_blank"
            >
              {label}
            </a>,
          )
        }
      } else {
        nodes.push(<Fragment key={key}>{label}</Fragment>)
      }
    } else if (match[8]) {
      nodes.push(
        <strong key={key}>{renderInline(match[9], `${key}-b`, onOpenUrl)}</strong>,
      )
    } else if (match[10]) {
      nodes.push(
        <del key={key}>{renderInline(match[11], `${key}-d`, onOpenUrl)}</del>,
      )
    } else if (match[12]) {
      nodes.push(
        <em key={key}>{renderInline(match[13], `${key}-i`, onOpenUrl)}</em>,
      )
    }
    lastIndex = pattern.lastIndex
  }

  if (lastIndex < text.length) {
    nodes.push(expandEmojiShortcodes(text.slice(lastIndex)))
  }
  return nodes
}

export const MarkdownContent = memo(function MarkdownContent({
  content,
  className,
  onOpenUrl,
}: {
  content: string
  className?: string
  onOpenUrl?: (url: string) => void
}) {
  if (!content) return null
  const blocks = parseBlocks(content)
  const rootClass = className ? `soha-markdown ${className}` : 'soha-markdown'

  return (
    <div className={rootClass}>
      {blocks.map((block, index) => {
        const key = `b-${index}`
        switch (block.type) {
          case 'heading': {
            const inner = renderInline(block.text, key, onOpenUrl)
            if (block.level === 1) return <h3 className="soha-markdown-h1" key={key}>{inner}</h3>
            if (block.level === 2) return <h4 className="soha-markdown-h2" key={key}>{inner}</h4>
            if (block.level === 3) return <h5 className="soha-markdown-h3" key={key}>{inner}</h5>
            return <h6 className="soha-markdown-h4" key={key}>{inner}</h6>
          }
          case 'code':
            return (
              <div className="soha-markdown-pre-wrap" key={key}>
                {block.language ? (
                  <div className="soha-markdown-code-lang">{block.language}</div>
                ) : null}
                <pre className="soha-markdown-pre">
                  <code>{block.code}</code>
                </pre>
              </div>
            )
          case 'hr':
            return <hr className="soha-markdown-hr" key={key} />
          case 'blockquote':
            return (
              <blockquote className="soha-markdown-quote" key={key}>
                {block.lines.map((line, idx) => (
                  <p key={`${key}-q-${idx}`}>
                    {renderInline(line, `${key}-q-${idx}`, onOpenUrl)}
                  </p>
                ))}
              </blockquote>
            )
          case 'list': {
            const ListTag = block.ordered ? 'ol' : 'ul'
            return (
              <ListTag className="soha-markdown-list" key={key}>
                {block.items.map((item, idx) => {
                  const isTask = typeof item.checked === 'boolean'
                  return (
                    <li className={isTask ? 'soha-markdown-task' : undefined} key={`${key}-li-${idx}`}>
                      {isTask ? (
                        <input
                          checked={item.checked}
                          className="soha-markdown-task-check"
                          disabled
                          readOnly
                          type="checkbox"
                        />
                      ) : null}
                      <span>{renderInline(item.text, `${key}-li-${idx}`, onOpenUrl)}</span>
                    </li>
                  )
                })}
              </ListTag>
            )
          }
          case 'table':
            return (
              <div className="soha-markdown-table-wrap" key={key}>
                <table className="soha-markdown-table">
                  <thead>
                    <tr>
                      {block.headers.map((header, hIdx) => (
                        <th key={`${key}-th-${hIdx}`}>
                          {renderInline(header, `${key}-th-${hIdx}`, onOpenUrl)}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {block.rows.map((row, rIdx) => (
                      <tr key={`${key}-tr-${rIdx}`}>
                        {block.headers.map((_, cIdx) => (
                          <td key={`${key}-td-${rIdx}-${cIdx}`}>
                            {renderInline(row[cIdx] ?? '', `${key}-td-${rIdx}-${cIdx}`, onOpenUrl)}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )
          case 'paragraph':
            return (
              <p className="soha-markdown-p" key={key}>
                {block.lines.map((line, lIdx) => (
                  <Fragment key={`${key}-l-${lIdx}`}>
                    {renderInline(line, `${key}-l-${lIdx}`, onOpenUrl)}
                    {lIdx < block.lines.length - 1 ? <br /> : null}
                  </Fragment>
                ))}
              </p>
            )
        }
      })}
    </div>
  )
})
