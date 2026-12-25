import {
  forwardRef,
  useEffect,
  useImperativeHandle,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from 'react'
import { Menu } from '@base-ui/react/menu'
import { TEXT_ATTACHMENT_ACCEPT } from '../attachments'
import { useChatStrings } from '../host-context'
import { useComposerPalette } from '../hooks/use-composer-palette'
import {
  ArrowUpIcon,
  CloseIcon,
  FileIcon,
  FolderIcon,
  ImageIcon,
  PlusIcon,
  RobotIcon,
  SpinnerIcon,
  StopIcon,
} from '../icons'
import type {
  ChatComposerHandle,
  ChatContextSummaryRow,
  ChatImageAttachment,
  ChatMentionTarget,
  ChatModelOption,
  ChatModelPreferences,
  ChatSlashCommand,
  ChatSurfaceMode,
} from '../types'
import { ComposerPalette } from './composer-palette'
import { ContextUsagePopover } from './context-usage-popover'
import { ModelPickerPopover } from './model-picker-popover'

const QUICK_EMOJIS = ['👍', '❤️', '🎉', '🤔', '😊']

export interface ChatComposerExtraMenuItem {
  id: string
  label: string
  ariaLabel?: string
  description?: string
  badge?: string
  icon?: ReactNode
  disabled?: boolean
  onSelect: () => void
}

export interface ChatComposerProps {
  mode: ChatSurfaceMode
  draft: string
  onDraftChange: (value: string) => void
  onSubmit: (value: string) => void
  onStop?: () => void
  onAttachImage?: (file: File) => void | Promise<void>
  onAttachFiles?: (files: File[]) => void | Promise<void>
  onAttachFolder?: (files: File[]) => void | Promise<void>
  fileAccept?: string
  images?: readonly ChatImageAttachment[]
  onRemoveImage?: (id: string) => void
  heldDraft?: string
  onRestoreHeldDraft?: () => void
  appearanceDraft?: { hasImage?: boolean; imageUrl?: string; continueExisting?: boolean }
  onClearAppearanceDraft?: () => void
  mentionEnabled?: boolean
  mentionTargets?: readonly ChatMentionTarget[]
  mentionTarget?: ChatMentionTarget
  onPickMention?: (target: ChatMentionTarget) => void
  onClearMention?: () => void
  slashCommands?: readonly ChatSlashCommand[]
  onExecuteSlash?: (command: ChatSlashCommand) => void
  preferences?: ChatModelPreferences
  profilePreferences?: ChatModelPreferences
  onPreferencesChange?: (next: ChatModelPreferences) => void
  modelOptions?: readonly ChatModelOption[]
  defaultPublicModel?: string
  modelError?: string
  catalogLoading?: boolean
  modelSelectionEnabled?: boolean
  modelTriggerLabel?: string
  modelAriaLabel?: string
  showModelPicker?: boolean
  providerSlot?: ReactNode
  onOpenModelPicker?: () => void
  contextUsage?: unknown
  contextMetadata?: Record<string, unknown>
  contextSummary?: readonly ChatContextSummaryRow[]
  usedContextSummary?: readonly ChatContextSummaryRow[]
  contextSource?: ReactNode
  contextChips?: ReactNode
  contextOpen?: boolean
  onContextOpenChange?: (open: boolean) => void
  extraMenuItems?: readonly ChatComposerExtraMenuItem[]
  extraMenuContent?: ReactNode
  mentionMatcher?: (draft: string) => string | null
  slashMatcher?: (draft: string) => string | null
  preserveDraftOnMention?: boolean
  disabled?: boolean
  readOnly?: boolean
  pending?: boolean
  showStop?: boolean
  stopDisabled?: boolean
  stopTitle?: string
  preparingImage?: boolean
  preparingFiles?: boolean
  allowEmptySubmit?: boolean
  textareaRef?: RefObject<HTMLTextAreaElement>
  imageInputRef?: RefObject<HTMLInputElement>
  ariaLabel?: string
  placeholder?: string
  addContentAriaLabel?: string
  sendAriaLabel?: string
  stopAriaLabel?: string
  maxHeightPx?: number
}

export const ChatComposer = forwardRef<ChatComposerHandle, ChatComposerProps>(function ChatComposer(
  {
    mode,
    draft,
    onDraftChange,
    onSubmit,
    onStop,
    onAttachImage,
    onAttachFiles,
    onAttachFolder,
    fileAccept = TEXT_ATTACHMENT_ACCEPT,
    images,
    onRemoveImage,
    heldDraft,
    onRestoreHeldDraft,
    appearanceDraft,
    onClearAppearanceDraft,
    mentionEnabled = false,
    mentionTargets = [],
    mentionTarget,
    onPickMention,
    onClearMention,
    slashCommands = [],
    onExecuteSlash,
    preferences = {},
    profilePreferences,
    onPreferencesChange,
    modelOptions = [],
    defaultPublicModel,
    modelError,
    catalogLoading = false,
    modelSelectionEnabled = true,
    modelTriggerLabel,
    modelAriaLabel,
    showModelPicker = true,
    providerSlot,
    onOpenModelPicker,
    contextUsage,
    contextMetadata,
    contextSummary,
    usedContextSummary,
    contextSource,
    contextChips,
    contextOpen,
    onContextOpenChange,
    extraMenuItems = [],
    extraMenuContent,
    mentionMatcher,
    slashMatcher,
    preserveDraftOnMention = false,
    disabled = false,
    readOnly = false,
    pending = false,
    showStop = false,
    stopDisabled = false,
    stopTitle,
    preparingImage = false,
    preparingFiles = false,
    allowEmptySubmit = false,
    textareaRef: externalTextareaRef,
    imageInputRef: externalImageInputRef,
    ariaLabel,
    placeholder,
    addContentAriaLabel,
    sendAriaLabel,
    stopAriaLabel,
    maxHeightPx = 168,
  },
  ref,
) {
  const strings = useChatStrings()
  const internalTextareaRef = useRef<HTMLTextAreaElement>(null)
  const internalImageInputRef = useRef<HTMLInputElement>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const folderInputRef = useRef<HTMLInputElement>(null)
  const textareaRef = externalTextareaRef ?? internalTextareaRef
  const imageInputRef = externalImageInputRef ?? internalImageInputRef
  const [addOpen, setAddOpen] = useState(false)
  const [isDraggingFile, setIsDraggingFile] = useState(false)

  useImperativeHandle(
    ref,
    () => ({
      focus: (options) => {
        const el = textareaRef.current
        if (!el) return
        el.focus()
        if (options?.cursor === 'end') {
          const len = el.value.length
          el.setSelectionRange?.(len, len)
        }
      },
      clear: () => {
        onDraftChange('')
      },
      get nativeElement() {
        return textareaRef.current
      },
    }),
    [onDraftChange, textareaRef],
  )

  // Auto-grow textarea height smoothly from 1 line up to maxHeightPx.
  useEffect(() => {
    const el = textareaRef.current
    if (!el) return
    el.style.height = 'auto'
    const nextHeight = Math.min(el.scrollHeight || 24, maxHeightPx)
    el.style.height = `${Math.max(24, nextHeight)}px`
  }, [draft, maxHeightPx, textareaRef])

  const handlePickColleague = (colleague: ChatMentionTarget) => {
    if (!preserveDraftOnMention) {
      const stripped = draft.replace(/(?:^|\s)@[^\s@]{0,24}$/, '').trim()
      onDraftChange(stripped)
    }
    onPickMention?.(colleague)
    textareaRef.current?.focus()
  }

  const handleRunSlash = (command: ChatSlashCommand) => {
    onExecuteSlash?.(command)
    textareaRef.current?.focus()
  }

  const palette = useComposerPalette({
    draft,
    disabled: disabled || pending || readOnly,
    mentionEnabled,
    mentionTargets,
    slashCommands,
    mentionMatcher,
    slashMatcher,
    onPickMention: handlePickColleague,
    onExecuteSlash: handleRunSlash,
  })

  const busyPreparing = preparingImage || preparingFiles
  const canSubmit =
    !disabled &&
    !readOnly &&
    !busyPreparing &&
    (allowEmptySubmit || Boolean(draft.trim() || mentionTarget))

  const hasUploadActions = Boolean(onAttachImage || onAttachFiles || onAttachFolder)
  const canDropFiles = Boolean(onAttachImage || onAttachFiles) && !disabled && !pending && !busyPreparing

  const resolvedPlaceholder =
    placeholder ?? (mode === 'chat' ? strings.composerPlaceholderChat : strings.composerPlaceholder)

  return (
    <div className="soha-chat-composer-dock">
      <ComposerPalette
        activeIndex={palette.activeIndex}
        isOpen={palette.isOpen}
        mentionMatches={palette.mentionMatches}
        mode={palette.mode}
        onExecuteSlash={handleRunSlash}
        onHoverIndex={palette.setActiveIndex}
        onPickMention={handlePickColleague}
        slashItems={palette.slashItems}
      />

      <div
        className={`soha-chat-composer soha-chat-glass${isDraggingFile ? ' is-dragging-file' : ''}`}
        onDragEnter={(event) => {
          if (canDropFiles && event.dataTransfer?.types?.includes('Files')) {
            event.preventDefault()
            setIsDraggingFile(true)
          }
        }}
        onDragLeave={(event) => {
          if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
            setIsDraggingFile(false)
          }
        }}
        onDragOver={(event) => {
          if (canDropFiles) event.preventDefault()
        }}
        onDrop={(event) => {
          if (!canDropFiles) return
          event.preventDefault()
          setIsDraggingFile(false)
          const dropped = Array.from(event.dataTransfer.files ?? [])
          if (!dropped.length) return
          const imageFile = dropped.find((file) => file.type.startsWith('image/'))
          const otherFiles = dropped.filter((file) => !file.type.startsWith('image/'))
          if (imageFile && onAttachImage) {
            void onAttachImage(imageFile)
          }
          if (otherFiles.length > 0 && onAttachFiles) {
            void onAttachFiles(otherFiles)
          } else if (!onAttachFiles && dropped[0] && onAttachImage && !imageFile) {
            void onAttachImage(dropped[0])
          }
        }}
      >
        {isDraggingFile ? (
          <div className="soha-chat-drop-banner">
            {onAttachFiles ? strings.dropFilesHint : strings.dropImageHint}
          </div>
        ) : null}

        {onAttachImage ? (
          <input
            accept="image/png,image/jpeg,image/gif,image/webp"
            aria-label={strings.addImageAria}
            disabled={disabled || pending || preparingImage}
            hidden
            onChange={(event) => {
              const file = event.target.files?.[0]
              event.target.value = ''
              if (file) void onAttachImage(file)
            }}
            ref={imageInputRef}
            type="file"
          />
        ) : null}

        {onAttachFiles ? (
          <input
            accept={fileAccept}
            aria-label={strings.addFileAria}
            disabled={disabled || pending || preparingFiles}
            hidden
            multiple
            onChange={(event) => {
              const files = Array.from(event.target.files ?? [])
              event.target.value = ''
              if (files.length > 0) void onAttachFiles(files)
            }}
            ref={fileInputRef}
            type="file"
          />
        ) : null}

        {onAttachFolder ? (
          <input
            aria-label={strings.addFolderAria}
            disabled={disabled || pending || preparingFiles}
            hidden
            multiple
            {...({ webkitdirectory: '', directory: '' } as Record<string, string>)}
            onChange={(event) => {
              const files = Array.from(event.target.files ?? [])
              event.target.value = ''
              if (files.length > 0) void onAttachFolder(files)
            }}
            ref={folderInputRef}
            type="file"
          />
        ) : null}

        {heldDraft ? (
          <div className="soha-chat-task-banner">
            <span>原草稿已保留</span>
            {onRestoreHeldDraft ? (
              <button
                className="soha-chat-ghost-btn"
                disabled={pending}
                onClick={onRestoreHeldDraft}
                type="button"
              >
                返回原草稿
              </button>
            ) : null}
          </div>
        ) : null}

        {appearanceDraft ? (
          <div className="soha-chat-task-banner">
            {appearanceDraft.imageUrl ? <img alt="待发送的形象图片" src={appearanceDraft.imageUrl} /> : null}
            <span>
              {appearanceDraft.hasImage
                ? '形象参考图'
                : appearanceDraft.continueExisting
                  ? '继续调整当前形象'
                  : '调整助手形象'}
            </span>
            {onClearAppearanceDraft ? (
              <button
                aria-label="退出形象调整"
                className="soha-chat-chip-remove"
                disabled={pending}
                onClick={onClearAppearanceDraft}
                type="button"
              >
                ×
              </button>
            ) : null}
          </div>
        ) : null}

        {mentionTarget ? (
          <div className="soha-chat-chip-strip">
            <span className="soha-chat-mention-chip app-assistant-mention-chip">
              <RobotIcon size={13} />
              <span>
                {strings.mentionChipPrefix} @{mentionTarget.name}
              </span>
              {onClearMention ? (
                <button
                  aria-label={strings.removeMention}
                  className="soha-chat-chip-remove"
                  disabled={pending}
                  onClick={onClearMention}
                  type="button"
                >
                  <CloseIcon size={11} />
                </button>
              ) : null}
            </span>
          </div>
        ) : null}

        {images?.map((image) => (
          <div className="soha-chat-task-banner is-chat-image" key={image.id}>
            <img alt={image.name} src={image.dataUrl} />
            <span>{image.name}</span>
            {onRemoveImage ? (
              <button
                aria-label={`移除图片 ${image.name}`}
                className="soha-chat-chip-remove"
                disabled={pending}
                onClick={() => onRemoveImage(image.id)}
                type="button"
              >
                ×
              </button>
            ) : null}
          </div>
        ))}

        {contextChips ? <div className="soha-chat-context-chips">{contextChips}</div> : null}

        <div className="soha-chat-composer-input-wrap">
          <textarea
            aria-label={ariaLabel ?? strings.composerAria}
            className="soha-chat-textarea"
            disabled={disabled || busyPreparing}
            maxLength={16384}
            onChange={(event) => onDraftChange(event.target.value)}
            onKeyDown={(event) => {
              if (event.nativeEvent.isComposing || event.keyCode === 229) return
              if (palette.handleKeyDown(event)) return
              if (event.key === 'Enter' && !event.shiftKey) {
                event.preventDefault()
                if (canSubmit) onSubmit(draft)
              }
            }}
            onPaste={(event) => {
              const files = Array.from(event.clipboardData?.files ?? [])
              if (files.length === 0) return
              const imageFiles = files.filter((file) => file.type.startsWith('image/'))
              const otherFiles = files.filter((file) => !file.type.startsWith('image/'))
              let handled = false
              if (onAttachImage && imageFiles.length > 0) {
                handled = true
                for (const file of imageFiles) {
                  void onAttachImage(file)
                }
              }
              if (onAttachFiles && otherFiles.length > 0) {
                handled = true
                void onAttachFiles(otherFiles)
              }
              if (handled) {
                event.preventDefault()
              }
            }}
            placeholder={resolvedPlaceholder}
            readOnly={readOnly}
            ref={textareaRef}
            rows={1}
            value={draft}
          />
        </div>

        <div className="soha-chat-composer-row app-assistant-composer-row">
          <div className="soha-chat-composer-left">
            {hasUploadActions || extraMenuItems.length > 0 || extraMenuContent ? (
              <Menu.Root
                modal={false}
                onOpenChange={(next) => {
                  if (next && (disabled || pending)) return
                  setAddOpen(next)
                }}
                open={addOpen}
              >
                <Menu.Trigger
                  aria-expanded={addOpen}
                  aria-label={addContentAriaLabel ?? strings.addContentAria}
                  className="soha-chat-icon-circle-btn"
                  disabled={disabled || pending}
                  type="button"
                >
                  {busyPreparing ? <SpinnerIcon size={14} /> : <PlusIcon size={15} />}
                </Menu.Trigger>
                <Menu.Portal keepMounted>
                  <Menu.Positioner align="start" side="top" sideOffset={10}>
                    <Menu.Popup className="soha-chat-add-menu soha-chat-popover soha-chat-glass">
                      {onAttachImage ? (
                        <Menu.Item
                          aria-label={strings.addImage}
                          className="soha-chat-menu-item"
                          disabled={disabled || pending || preparingImage}
                          nativeButton
                          onClick={() => {
                            imageInputRef.current?.click()
                            setAddOpen(false)
                          }}
                          render={
                            <button disabled={disabled || pending || preparingImage} type="button" />
                          }
                        >
                          <ImageIcon size={15} />
                          <span className="soha-chat-menu-item-body">
                            <span className="soha-chat-menu-item-title">{strings.addImage}</span>
                            <span className="soha-chat-menu-item-desc">{strings.addImageDesc}</span>
                          </span>
                        </Menu.Item>
                      ) : null}
                      {onAttachFiles ? (
                        <Menu.Item
                          aria-label={strings.addFile}
                          className="soha-chat-menu-item"
                          disabled={disabled || pending || preparingFiles}
                          nativeButton
                          onClick={() => {
                            fileInputRef.current?.click()
                            setAddOpen(false)
                          }}
                          render={
                            <button disabled={disabled || pending || preparingFiles} type="button" />
                          }
                        >
                          <FileIcon size={15} />
                          <span className="soha-chat-menu-item-body">
                            <span className="soha-chat-menu-item-title">{strings.addFile}</span>
                            <span className="soha-chat-menu-item-desc">{strings.addFileDesc}</span>
                          </span>
                        </Menu.Item>
                      ) : null}
                      {onAttachFolder ? (
                        <Menu.Item
                          aria-label={strings.addFolder}
                          className="soha-chat-menu-item"
                          disabled={disabled || pending || preparingFiles}
                          nativeButton
                          onClick={() => {
                            folderInputRef.current?.click()
                            setAddOpen(false)
                          }}
                          render={
                            <button disabled={disabled || pending || preparingFiles} type="button" />
                          }
                        >
                          <FolderIcon size={15} />
                          <span className="soha-chat-menu-item-body">
                            <span className="soha-chat-menu-item-title">{strings.addFolder}</span>
                            <span className="soha-chat-menu-item-desc">{strings.addFolderDesc}</span>
                          </span>
                        </Menu.Item>
                      ) : null}
                      {hasUploadActions && (extraMenuItems.length > 0 || extraMenuContent) ? (
                        <Menu.Separator className="soha-chat-menu-separator" />
                      ) : null}
                      {extraMenuItems.map((item) => {
                        const itemDisabled = Boolean(disabled || item.disabled)
                        return (
                          <Menu.Item
                            aria-label={item.ariaLabel ?? item.label}
                            className="soha-chat-menu-item"
                            disabled={itemDisabled}
                            key={item.id}
                            nativeButton
                            onClick={() => {
                              setAddOpen(false)
                              item.onSelect()
                            }}
                            render={<button disabled={itemDisabled} type="button" />}
                          >
                            {item.icon}
                            <span className="soha-chat-menu-item-body">
                              <span className="soha-chat-menu-item-title">{item.label}</span>
                              {item.description ? (
                                <span className="soha-chat-menu-item-desc">
                                  {item.description}
                                </span>
                              ) : null}
                            </span>
                            {item.badge ? (
                              <span className="soha-chat-menu-badge">{item.badge}</span>
                            ) : null}
                          </Menu.Item>
                        )
                      })}
                      {extraMenuContent}
                      <Menu.Separator className="soha-chat-menu-separator" />
                      <div className="soha-chat-emoji-strip" role="group" aria-label={strings.emoji}>
                        {QUICK_EMOJIS.map((emoji) => (
                          <button
                            className="soha-chat-emoji-btn"
                            disabled={disabled || pending}
                            key={emoji}
                            onClick={() => {
                              onDraftChange(`${draft}${emoji}`)
                              setAddOpen(false)
                              textareaRef.current?.focus()
                            }}
                            type="button"
                          >
                            {emoji}
                          </button>
                        ))}
                      </div>
                    </Menu.Popup>
                  </Menu.Positioner>
                </Menu.Portal>
              </Menu.Root>
            ) : null}
          </div>

          <div className="soha-chat-composer-right">
            <ContextUsagePopover
              contextSource={contextSource}
              contextSummary={contextSummary}
              escapeFocusRef={textareaRef}
              metadata={contextMetadata}
              onOpenChange={onContextOpenChange}
              open={contextOpen}
              usageValue={contextUsage}
              usedContextSummary={usedContextSummary}
            />
            {showModelPicker && onPreferencesChange ? (
              <ModelPickerPopover
                catalogLoading={catalogLoading}
                defaultPublicModel={defaultPublicModel}
                disabled={disabled || busyPreparing}
                escapeFocusRef={textareaRef}
                modelAriaLabel={modelAriaLabel}
                modelError={modelError}
                modelOptions={modelOptions}
                onChange={onPreferencesChange}
                onOpen={onOpenModelPicker}
                preferences={preferences}
                profilePreferences={profilePreferences}
                providerSlot={providerSlot}
                selectionEnabled={modelSelectionEnabled}
                triggerLabel={modelTriggerLabel}
              />
            ) : null}
            {showStop && onStop ? (
              <button
                aria-label={stopAriaLabel ?? strings.stop}
                className="soha-chat-stop-btn"
                disabled={stopDisabled}
                onClick={onStop}
                title={stopTitle ?? strings.stopCancelTitle}
                type="button"
              >
                <StopIcon size={13} />
              </button>
            ) : (
              <button
                aria-label={sendAriaLabel ?? strings.send}
                className="soha-chat-send-btn"
                disabled={!canSubmit}
                onClick={() => onSubmit(draft)}
                type="button"
              >
                <ArrowUpIcon size={15} />
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  )
})
