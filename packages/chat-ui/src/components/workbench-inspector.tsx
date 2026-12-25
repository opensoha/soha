import type { ReactNode, RefObject } from 'react'
import { Dialog } from '@base-ui/react/dialog'
import { Tabs } from '@base-ui/react/tabs'
import { useChatStrings } from '../host-context'
import {
  INSPECTOR_MAX_WIDTH,
  INSPECTOR_MIN_WIDTH,
  useInspectorResize,
  useWideInspectorViewport,
} from '../hooks/use-inspector-resize'
import { CloseIcon } from '../icons'

export interface WorkbenchInspectorTabDef {
  key: string
  label: string
  icon?: ReactNode
  content: ReactNode
}

export function WorkbenchInspector({
  open,
  onClose,
  portalContainer,
  tabs,
  activeTab,
  onTabChange,
  title,
  extra,
  footer,
  children,
  ariaLabel,
  hidden,
}: {
  open: boolean
  onClose: () => void
  portalContainer?: RefObject<HTMLElement | null>
  tabs?: readonly WorkbenchInspectorTabDef[]
  activeTab?: string
  onTabChange?: (tab: string) => void
  title?: string
  extra?: ReactNode
  footer?: ReactNode
  children?: ReactNode
  ariaLabel?: string
  hidden?: boolean
}) {
  const strings = useChatStrings()
  const wide = useWideInspectorViewport()
  const resize = useInspectorResize()

  if (!open) return null

  const hasTabs = Boolean(tabs && tabs.length > 0 && activeTab && onTabChange)
  const panelLabel = title ?? ariaLabel ?? strings.inspectorTasks

  const inspectorInner = hasTabs && tabs ? (
    <Tabs.Root className="soha-chat-inspector-tabs" onValueChange={onTabChange} value={activeTab}>
      <div className="soha-chat-inspector-header">
        <Tabs.List className="soha-chat-inspector-tablist">
          {tabs.map((tab) => (
            <Tabs.Tab className="soha-chat-inspector-tab" key={tab.key} value={tab.key}>
              {tab.icon}
              <span>{tab.label}</span>
            </Tabs.Tab>
          ))}
        </Tabs.List>
        <div className="soha-chat-inspector-header-actions">
          {extra}
          <button
            aria-label={strings.closeInspector}
            className="soha-chat-icon-btn"
            onClick={onClose}
            type="button"
          >
            <CloseIcon size={14} />
          </button>
        </div>
      </div>

      <div className="soha-chat-inspector-body">
        {tabs.map((tab) => (
          <Tabs.Panel className="soha-chat-inspector-pane" key={tab.key} value={tab.key}>
            {tab.content}
          </Tabs.Panel>
        ))}
      </div>
      {footer ? <div className="soha-chat-inspector-footer">{footer}</div> : null}
    </Tabs.Root>
  ) : (
    <div className="soha-chat-inspector-tabs">
      <div className="soha-chat-inspector-header">
        <span className="soha-chat-inspector-title">{title}</span>
        <div className="soha-chat-inspector-header-actions">
          {extra}
          <button
            aria-label={title ? `关闭${title}` : strings.closeInspector}
            className="soha-chat-icon-btn"
            onClick={onClose}
            type="button"
          >
            <CloseIcon size={14} />
          </button>
        </div>
      </div>
      <div className="soha-chat-inspector-body">{children}</div>
      {footer ? <div className="soha-chat-inspector-footer">{footer}</div> : null}
    </div>
  )

  if (!wide) {
    return (
      <Dialog.Root modal={false} onOpenChange={(next) => !next && onClose()} open={open}>
        <Dialog.Portal container={portalContainer}>
          <Dialog.Backdrop className="soha-chat-drawer-backdrop" />
          <Dialog.Popup
            aria-label={panelLabel}
            className="soha-chat-inspector app-assistant-inspector is-overlay"
          >
            {inspectorInner}
          </Dialog.Popup>
        </Dialog.Portal>
      </Dialog.Root>
    )
  }

  return (
    <>
      <div
        aria-label="调整工作台检查器宽度"
        aria-orientation="vertical"
        aria-valuemax={INSPECTOR_MAX_WIDTH}
        aria-valuemin={INSPECTOR_MIN_WIDTH}
        aria-valuenow={resize.width}
        className={`soha-chat-inspector-resizer${resize.isDragging ? ' is-dragging' : ''}`}
        onDoubleClick={resize.resetWidth}
        onKeyDown={resize.handleKeyDown}
        onPointerDown={resize.handlePointerDown}
        role="separator"
        tabIndex={0}
      />
      <aside
        aria-label={panelLabel}
        className="soha-chat-inspector app-assistant-inspector"
        hidden={hidden}
        onKeyDown={(event) => {
          if (event.key === 'Escape' && event.currentTarget.contains(event.target as Node)) {
            event.stopPropagation()
            onClose()
          }
        }}
        style={{ width: resize.width }}
      >
        {inspectorInner}
      </aside>
    </>
  )
}
