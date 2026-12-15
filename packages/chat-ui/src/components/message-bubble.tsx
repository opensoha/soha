import { memo, type ReactNode, useState } from 'react'
import { Dialog } from '@base-ui/react/dialog'
import { useChatHost, useChatStrings } from '../host-context'
import { CheckIcon, CloseIcon, CopyIcon } from '../icons'
import type { ChatCitationSource, ChatImageAttachment } from '../types'
import { ChatMarkdown } from './chat-markdown'

export const ChatMessageBubble = memo(function ChatMessageBubble({
  messageId,
  role,
  content,
  authorLabel,
  avatar,
  images = [],
  reaction,
  searchQuery,
  sources,
  onSource,
  highlighted = false,
  streaming = false,
  backgroundNode,
  runtimeSummaryNode,
  appearanceNode,
  approvalsNode,
  extraFooterNode,
  isSystemReply = false,
  canRefineAsset = false,
  canSaveMemory = false,
  branchLabel,
  userReaction,
  onCopy,
  onQuote,
  onRefineAsset,
  onSaveMemory,
  onBranch,
  onToggleReaction,
}: {
  messageId: string
  role: 'user' | 'assistant' | 'system' | string
  content: string
  authorLabel: string
  avatar?: ReactNode
  images?: readonly ChatImageAttachment[]
  reaction?: string
  searchQuery?: string
  sources?: readonly ChatCitationSource[]
  onSource?: (source: ChatCitationSource) => void
  highlighted?: boolean
  streaming?: boolean
  backgroundNode?: ReactNode
  runtimeSummaryNode?: ReactNode
  appearanceNode?: ReactNode
  approvalsNode?: ReactNode
  extraFooterNode?: ReactNode
  isSystemReply?: boolean
  canRefineAsset?: boolean
  canSaveMemory?: boolean
  branchLabel?: string
  userReaction?: string
  onCopy?: () => void
  onQuote?: () => void
  onRefineAsset?: () => void
  onSaveMemory?: () => void
  onBranch?: () => void
  onToggleReaction?: (emoji: string) => void
}) {
  const host = useChatHost()
  const strings = useChatStrings()
  const [copied, setCopied] = useState(false)
  const [previewImage, setPreviewImage] = useState<ChatImageAttachment | null>(null)
  const isUser = role === 'user'

  const copyContent = async () => {
    try {
      if (host.copyText) {
        await host.copyText(content)
      } else {
        await navigator.clipboard.writeText(content)
      }
      setCopied(true)
      onCopy?.()
      window.setTimeout(() => setCopied(false), 1500)
    } catch {
      setCopied(false)
    }
  }

  return (
    <article
      className={`soha-chat-message app-assistant-message is-${role}${highlighted ? ' soha-message-hit' : ''}`}
      data-message-id={messageId}
    >
      <div className="soha-chat-message-author">
        <span className="soha-chat-message-author-label">
          {avatar}
          <span>{authorLabel}</span>
        </span>
      </div>
      <div className="soha-chat-message-content">
        {isUser &&
          images.map((image) => (
            <button
              aria-label={image.name}
              className="soha-chat-image-btn"
              key={image.id}
              onClick={() => setPreviewImage(image)}
              type="button"
            >
              <img alt={image.name} className="soha-chat-image" src={image.dataUrl} />
            </button>
          ))}
        {isUser ? (
          <div className="soha-chat-user-text">{content}</div>
        ) : (
          <ChatMarkdown
            content={content}
            onSource={onSource}
            searchQuery={searchQuery}
            sources={sources}
            streaming={streaming}
          />
        )}
        {reaction ? (
          <span
            aria-label={`助手回应 ${reaction}`}
            className="soha-chat-message-reaction"
            role="img"
          >
            {reaction}
          </span>
        ) : null}
      </div>

      {backgroundNode}
      {runtimeSummaryNode}

      {!isSystemReply ? (
        <>
          {appearanceNode}
          {approvalsNode}
          {extraFooterNode}
          <div className="soha-chat-msg-actions">
            {content.trim() ? (
              <button
                aria-label={copied ? strings.copied : strings.copyMessage}
                className="soha-chat-msg-action-btn"
                onClick={() => void copyContent()}
                type="button"
              >
                {copied ? <CheckIcon size={12} /> : <CopyIcon size={12} />}
                <span>{copied ? strings.copied : strings.copyMessage}</span>
              </button>
            ) : null}
            {onQuote ? (
              <button className="soha-chat-msg-action-btn" onClick={onQuote} type="button">
                {strings.quoteReply}
              </button>
            ) : null}
            {onBranch ? (
              <button className="soha-chat-msg-action-btn" onClick={onBranch} type="button">
                {branchLabel || '创建分支对话'}
              </button>
            ) : null}
            {canRefineAsset && onRefineAsset ? (
              <button className="soha-chat-msg-action-btn" onClick={onRefineAsset} type="button">
                {strings.refineAsset}
              </button>
            ) : null}
            {canSaveMemory && onSaveMemory ? (
              <button className="soha-chat-msg-action-btn" onClick={onSaveMemory} type="button">
                {strings.saveMemory}
              </button>
            ) : null}
            {onToggleReaction ? (
              <button
                aria-label={userReaction ? `取消回应 ${userReaction}` : '回应 👍'}
                className="soha-chat-msg-action-btn"
                onClick={() => onToggleReaction('👍')}
                type="button"
              >
                {userReaction || '👍'}
              </button>
            ) : null}
          </div>
        </>
      ) : null}

      <Dialog.Root
        onOpenChange={(open) => !open && setPreviewImage(null)}
        open={Boolean(previewImage)}
      >
        <Dialog.Portal>
          <Dialog.Backdrop className="soha-chat-dialog-backdrop" />
          <Dialog.Popup className="soha-chat-lightbox-popup soha-chat-glass">
            <div className="soha-chat-lightbox-head">
              <Dialog.Title className="soha-chat-lightbox-title">
                {previewImage?.name}
              </Dialog.Title>
              <Dialog.Close aria-label={strings.closeDrawer} className="soha-chat-icon-btn" type="button">
                <CloseIcon size={14} />
              </Dialog.Close>
            </div>
            {previewImage ? (
              <img
                alt={previewImage.name}
                className="soha-chat-lightbox-img"
                src={previewImage.dataUrl}
              />
            ) : null}
          </Dialog.Popup>
        </Dialog.Portal>
      </Dialog.Root>
    </article>
  )
})
