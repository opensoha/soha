import { ChatMarkdown, parseSafeHttpUrl } from '@opensoha/chat-ui'
import type { WorkbenchSource } from '@opensoha/contracts/gen/ts/sohaapi'

const noSources: WorkbenchSource[] = []

export function safeSourceURL(value: unknown) {
  if (typeof value !== 'string') return undefined
  return parseSafeHttpUrl(value, false)
}

export function WorkbenchMarkdown({
  content,
  streaming = false,
  searchQuery = '',
  sources = noSources,
  onSource,
}: {
  content: string
  streaming?: boolean
  searchQuery?: string
  sources?: WorkbenchSource[]
  onSource?: (source: WorkbenchSource) => void
}) {
  return (
    <div className="soha-ai-markdown">
      <ChatMarkdown
        content={content}
        headingBaseLevel={1}
        onSource={
          onSource
            ? (picked) => {
                const match = sources.find((item) => item.id === picked.id)
                if (match) onSource(match)
              }
            : undefined
        }
        searchQuery={searchQuery}
        sources={sources}
        streaming={streaming}
      />
    </div>
  )
}
