import {
  ChatHostProvider,
  ChatMarkdown,
  parseSafeHttpUrl,
  type ChatHostAdapter,
} from '@opensoha/chat-ui'
import '@opensoha/chat-ui/styles.css'
import { Typography } from 'antd'
import { useCallback, useMemo } from 'react'
import { useI18n } from '@/i18n'
import '../styles.css'

export function ChartReadme({ value }: { value?: string }) {
  const { localeCode } = useI18n()

  const openSafeExternalUrl = useCallback((rawUrl: string) => {
    const safeUrl = parseSafeHttpUrl(rawUrl, false)
    if (safeUrl && typeof window !== 'undefined' && typeof window.open === 'function') {
      window.open(safeUrl, '_blank', 'noopener,noreferrer')
    }
  }, [])

  const adapter = useMemo<ChatHostAdapter>(
    () => ({
      locale: localeCode,
      openExternalUrl: openSafeExternalUrl,
      copyText: async (text) => {
        await navigator.clipboard.writeText(text)
      },
    }),
    [localeCode, openSafeExternalUrl],
  )

  if (!value?.trim()) {
    return (
      <Typography.Text type="secondary">
        {localeCode === 'zh_CN' ? '此版本未提供 README' : 'No README provided for this version'}
      </Typography.Text>
    )
  }

  return (
    <div className="soha-helm-chart-readme">
      <ChatHostProvider adapter={adapter}>
        <ChatMarkdown content={value} headingBaseLevel={1} onOpenUrl={openSafeExternalUrl} />
      </ChatHostProvider>
    </div>
  )
}
