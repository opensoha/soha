import { Fragment, memo, type ReactNode, useState } from 'react'
import { Collapsible } from '@base-ui/react/collapsible'
import { useChatHost, useChatStrings } from '../host-context'
import { CheckIcon, ChevronDownIcon, ChevronUpIcon, CopyIcon } from '../icons'
import { findCitationSource, parseSafeHttpUrl } from '../policy'
import type { ChatCitationSource } from '../types'

type Block =
  | { type: 'heading'; level: number; text: string }
  | { type: 'code'; language: string; code: string }
  | { type: 'blockquote'; lines: string[] }
  | { type: 'hr' }
  | { type: 'list'; ordered: boolean; items: { text: string; checked?: boolean }[] }
  | { type: 'table'; headers: string[]; rows: string[][] }
  | { type: 'paragraph'; lines: string[] }

type CodeTokenKind = 'plain' | 'comment' | 'string' | 'keyword' | 'number' | 'type'

const COLLAPSE_LINE_THRESHOLD = 24
const COLLAPSE_PREVIEW_LINES = 14

const KEYWORDS = new Set([
  'async', 'await', 'break', 'case', 'catch', 'class', 'const', 'continue', 'def', 'default',
  'defer', 'delete', 'do', 'elif', 'else', 'enum', 'export', 'extends', 'false', 'finally',
  'for', 'from', 'func', 'function', 'go', 'if', 'import', 'in', 'interface', 'let', 'map',
  'new', 'nil', 'None', 'null', 'package', 'private', 'public', 'range', 'readonly', 'return',
  'select', 'struct', 'switch', 'throw', 'true', 'True', 'False', 'try', 'type', 'typeof',
  'undefined', 'var', 'void', 'while', 'with', 'yield',
  'fn', 'impl', 'match', 'mut', 'pub', 'use', 'mod', 'crate', 'self', 'super', 'where',
  'fi', 'then', 'esac', 'done', 'local', 'echo', 'exit', 'source',
  'SELECT', 'FROM', 'WHERE', 'INSERT', 'UPDATE', 'DELETE', 'JOIN', 'LIMIT', 'ORDER', 'BY',
  'AND', 'OR', 'AS', 'CREATE', 'TABLE',
])

export function isSafeMarkdownLink(raw: string): boolean {
  return Boolean(parseSafeHttpUrl(raw, true))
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

function highlightSegment(segment: string, matcher: RegExp | undefined, keyPrefix: string): ReactNode {
  if (!matcher) return segment
  const parts: ReactNode[] = []
  let cursor = 0

  for (const { 0: matched, index: found } of segment.matchAll(matcher)) {
    if (found > cursor) {
      parts.push(segment.slice(cursor, found))
    }
    parts.push(
      <mark className="soha-chat-search-hit" key={`${keyPrefix}-h-${found}`}>
        {matched}
      </mark>,
    )
    cursor = found + matched.length
  }
  if (cursor < segment.length) parts.push(segment.slice(cursor))

  return cursor === 0 ? segment : <Fragment key={keyPrefix}>{parts}</Fragment>
}

interface InlineOptions {
  sources?: readonly ChatCitationSource[]
  onSource?: (source: ChatCitationSource) => void
  onOpenExternalUrl: (url: string) => void
  searchMatcher?: RegExp
}

function renderInline(text: string, keyPrefix: string, options: InlineOptions): ReactNode[] {
  const nodes: ReactNode[] = []
  // Match inline code, citations, markdown images, links, bold, strikethrough, italic cleanly.
  const pattern =
    /(`[^`\n]+`)|((?:\[|【)citation:([A-Za-z0-9:_-]{1,180})(?:\]|】))|(!\[([^\]]*)\]\(([^)\s]+)\))|(\[([^\]]+)\]\(([^)\s]+)\))|(\*\*([^*\n]+)\*\*)|(~~([^~\n]+)~~)|(\*([^*\n]+)\*)/g
  let lastIndex = 0
  let tokenIndex = 0
  let match: RegExpExecArray | null

  while ((match = pattern.exec(text)) !== null) {
    if (match.index > lastIndex) {
      nodes.push(
        highlightSegment(text.slice(lastIndex, match.index), options.searchMatcher, `${keyPrefix}-t-${tokenIndex++}`),
      )
    }
    const key = `${keyPrefix}-${tokenIndex++}`
    if (match[1]) {
      nodes.push(
        <code className="md-inline-code" key={key}>
          {match[1].slice(1, -1)}
        </code>,
      )
    } else if (match[2]) {
      const citationId = match[3]
      if (options.onSource) {
        const { index, source } = findCitationSource(citationId, options.sources)
        if (source) {
          nodes.push(
            <button
              aria-label={`查看来源：${source.title}`}
              className="soha-ai-citation md-citation-btn"
              key={key}
              onClick={() => options.onSource?.(source)}
              type="button"
            >
              [{index + 1}]
            </button>,
          )
        } else {
          nodes.push(
            <span className="md-citation-unverified" key={key} title="未找到对应来源">
              [来源未验证]
            </span>,
          )
        }
      } else {
        nodes.push(
          <span className="md-citation-badge tabular-nums" key={key} title={citationId}>
            [{citationId}]
          </span>,
        )
      }
    } else if (match[4]) {
      const alt = match[5]
      nodes.push(
        <span className="md-image-alt" key={key}>
          {alt ? `图片：${alt}` : '图片链接'}
        </span>,
      )
    } else if (match[7]) {
      const label = match[8]
      const href = match[9]
      const safeUrl = parseSafeHttpUrl(href, true)
      if (safeUrl) {
        nodes.push(
          <button
            className="md-link"
            data-href={safeUrl}
            key={key}
            onClick={() => {
              void Promise.resolve(options.onOpenExternalUrl(safeUrl)).catch(() => undefined)
            }}
            type="button"
          >
            {label}
          </button>,
        )
      } else {
        nodes.push(highlightSegment(label, options.searchMatcher, `${key}-unsafe`))
      }
    } else if (match[10]) {
      nodes.push(
        <strong key={key}>
          {highlightSegment(match[11], options.searchMatcher, `${key}-b`)}
        </strong>,
      )
    } else if (match[12]) {
      nodes.push(
        <del key={key}>
          {highlightSegment(match[13], options.searchMatcher, `${key}-d`)}
        </del>,
      )
    } else if (match[14]) {
      nodes.push(
        <em key={key}>
          {highlightSegment(match[15], options.searchMatcher, `${key}-i`)}
        </em>,
      )
    }
    lastIndex = pattern.lastIndex
  }

  if (lastIndex < text.length) {
    nodes.push(highlightSegment(text.slice(lastIndex), options.searchMatcher, `${keyPrefix}-tail`))
  }
  return nodes
}

function tokenizeCodeLine(line: string): { kind: CodeTokenKind; text: string }[] {
  const tokens: { kind: CodeTokenKind; text: string }[] = []
  const tokenPattern =
    /(\/\/.*$|#.*$|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`(?:\\.|[^`\\])*`|\b\d+(?:\.\d+)?\b|\b[A-Za-z_][A-Za-z0-9_]*\b)/g
  let last = 0
  let m: RegExpExecArray | null
  while ((m = tokenPattern.exec(line)) !== null) {
    if (m.index > last) {
      tokens.push({ kind: 'plain', text: line.slice(last, m.index) })
    }
    const value = m[0]
    let kind: CodeTokenKind = 'plain'
    if (value.startsWith('//') || value.startsWith('#')) {
      kind = 'comment'
    } else if (value.startsWith('"') || value.startsWith("'") || value.startsWith('`')) {
      kind = 'string'
    } else if (/^\d/.test(value)) {
      kind = 'number'
    } else if (KEYWORDS.has(value)) {
      kind = 'keyword'
    } else if (/^[A-Z][A-Za-z0-9_]*$/.test(value)) {
      kind = 'type'
    }
    tokens.push({ kind, text: value })
    last = tokenPattern.lastIndex
  }
  if (last < line.length) {
    tokens.push({ kind: 'plain', text: line.slice(last) })
  }
  return tokens
}

function renderCodeLines(lines: string[]) {
  return lines.map((line, lineIndex) => (
    <span className="md-code-line" key={lineIndex}>
      {tokenizeCodeLine(line).map((tok, tokIndex) =>
        tok.kind === 'plain' ? (
          tok.text
        ) : (
          <span className={`md-tok-${tok.kind}`} key={tokIndex}>
            {tok.text}
          </span>
        ),
      )}
      {lineIndex < lines.length - 1 ? '\n' : null}
    </span>
  ))
}

function CodeBlock({
  language,
  code,
  streaming,
}: {
  language: string
  code: string
  streaming?: boolean
}) {
  const host = useChatHost()
  const strings = useChatStrings()
  const [copied, setCopied] = useState(false)
  const [expanded, setExpanded] = useState(false)

  const handleCopy = async () => {
    try {
      if (host.copyText) {
        await host.copyText(code)
      } else {
        await navigator.clipboard.writeText(code)
      }
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    } catch {
      setCopied(false)
    }
  }

  const lines = code.split('\n')
  const collapsible = !streaming && lines.length > COLLAPSE_LINE_THRESHOLD
  const visibleLines = collapsible && !expanded ? lines.slice(0, COLLAPSE_PREVIEW_LINES) : lines

  return (
    <div className="md-code-block">
      <div className="md-code-header">
        <span className="md-code-lang">{language || 'text'}</span>
        <div className="md-code-actions">
          {collapsible ? <span className="md-code-lines tabular-nums">{lines.length}L</span> : null}
          <button
            aria-label={copied ? strings.copied : strings.copyCode}
            className="md-code-copy"
            onClick={() => void handleCopy()}
            type="button"
          >
            {copied ? <CheckIcon size={12} /> : <CopyIcon size={12} />}
            <span>{copied ? strings.copied : strings.copyCode}</span>
          </button>
        </div>
      </div>
      {collapsible ? (
        <Collapsible.Root onOpenChange={setExpanded} open={expanded}>
          <pre className="md-code-pre">
            <code>{renderCodeLines(visibleLines)}</code>
          </pre>
          <Collapsible.Trigger className="md-code-expand" type="button">
            {expanded ? <ChevronUpIcon size={12} /> : <ChevronDownIcon size={12} />}
            <span>
              {expanded ? strings.collapseCode : `${strings.expandCode} (${lines.length})`}
            </span>
          </Collapsible.Trigger>
        </Collapsible.Root>
      ) : (
        <pre className="md-code-pre">
          <code>{renderCodeLines(lines)}</code>
        </pre>
      )}
    </div>
  )
}

export const ChatMarkdown = memo(function ChatMarkdown({
  content,
  streaming = false,
  searchQuery = '',
  sources,
  onSource,
  onOpenUrl,
  headingBaseLevel = 2,
}: {
  content: string
  streaming?: boolean
  searchQuery?: string
  sources?: readonly ChatCitationSource[]
  onSource?: (source: ChatCitationSource) => void
  onOpenUrl?: (url: string) => void
  headingBaseLevel?: 1 | 2
}) {
  const host = useChatHost()
  if (!content) return null
  const blocks = parseBlocks(content)
  const terms = searchQuery.match(/[a-z0-9]+|[^\p{ASCII}\s\p{P}]+/giu) ?? []
  const escapedTerms = terms.map((term) => term.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
  const inlineOptions: InlineOptions = {
    sources,
    onSource,
    searchMatcher: escapedTerms.length ? new RegExp(escapedTerms.join('|'), 'giu') : undefined,
    onOpenExternalUrl: (url) => {
      if (onOpenUrl) {
        onOpenUrl(url)
        return
      }
      void host.openExternalUrl(url)
    },
  }

  return (
    <div className={`md-content soha-chat-markdown${streaming ? ' is-streaming' : ''}`}>
      {blocks.map((block, index) => {
        const key = `b-${index}`
        switch (block.type) {
          case 'heading': {
            const inner = renderInline(block.text, key, inlineOptions)
            const tagLevel = Math.min(6, block.level + (headingBaseLevel - 1))
            if (tagLevel === 1) return <h1 className="md-h1" key={key}>{inner}</h1>
            if (tagLevel === 2) return <h2 className="md-h1" key={key}>{inner}</h2>
            if (tagLevel === 3) return <h3 className="md-h2" key={key}>{inner}</h3>
            if (tagLevel === 4) return <h4 className="md-h3" key={key}>{inner}</h4>
            return <h5 className="md-h4" key={key}>{inner}</h5>
          }
          case 'code':
            return (
              <CodeBlock
                code={block.code}
                key={key}
                language={block.language}
                streaming={streaming && index === blocks.length - 1}
              />
            )
          case 'hr':
            return <hr className="md-hr" key={key} />
          case 'blockquote':
            return (
              <blockquote className="md-quote" key={key}>
                {block.lines.map((line, idx) => (
                  <p key={`${key}-q-${idx}`}>{renderInline(line, `${key}-q-${idx}`, inlineOptions)}</p>
                ))}
              </blockquote>
            )
          case 'list': {
            const ListTag = block.ordered ? 'ol' : 'ul'
            return (
              <ListTag className="md-list" key={key}>
                {block.items.map((item, idx) => (
                  <li key={`${key}-li-${idx}`}>
                    {typeof item.checked === 'boolean' ? (
                      <input checked={item.checked} className="md-task-check" readOnly type="checkbox" />
                    ) : null}
                    <span>{renderInline(item.text, `${key}-li-${idx}`, inlineOptions)}</span>
                  </li>
                ))}
              </ListTag>
            )
          }
          case 'table':
            return (
              <div className="md-table-wrap" key={key}>
                <table className="md-table tabular-nums">
                  <thead>
                    <tr>
                      {block.headers.map((header, hIdx) => (
                        <th key={`${key}-th-${hIdx}`}>
                          {renderInline(header, `${key}-th-${hIdx}`, inlineOptions)}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {block.rows.map((row, rIdx) => (
                      <tr key={`${key}-tr-${rIdx}`}>
                        {block.headers.map((_, cIdx) => (
                          <td key={`${key}-td-${rIdx}-${cIdx}`}>
                            {renderInline(row[cIdx] ?? '', `${key}-td-${rIdx}-${cIdx}`, inlineOptions)}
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
              <p className="md-p" key={key}>
                {block.lines.map((line, lIdx) => (
                  <span key={`${key}-l-${lIdx}`}>
                    {renderInline(line, `${key}-l-${lIdx}`, inlineOptions)}
                    {lIdx < block.lines.length - 1 ? <br /> : null}
                  </span>
                ))}
                {streaming && index === blocks.length - 1 ? (
                  <span aria-hidden="true" className="md-streaming-caret" />
                ) : null}
              </p>
            )
        }
      })}
    </div>
  )
})
