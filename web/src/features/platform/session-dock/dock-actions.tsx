import { Button, Tooltip } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { useI18n } from '@/i18n'
import { switchDockSide } from './dock-geometry'
import { useRealtimeSessionDock } from './session-dock'

export function DockActions({
  creation,
  onCollapse,
}: {
  creation?: boolean
  onCollapse: () => void
}) {
  const {
    canDockRight,
    order,
    moveCard,
    maximized,
    maximizeDock,
    creationMaximized,
    toggleCreationMaximized,
  } = useRealtimeSessionDock()
  const zh = useI18n().localeCode === 'zh_CN'
  const card = creation ? 'creation' : 'sessions'
  const right = order.positions[card] === 'right'
  const label = right
    ? zh
      ? '切换为底部停靠'
      : 'Dock to bottom'
    : zh
      ? '切换为右侧停靠'
      : 'Dock to right'
  const disabled = !right && !canDockRight
  const reason = zh ? '主区可用宽度不足，保持底部停靠' : 'Not enough space to dock on the right'
  const expanded = creation ? creationMaximized : maximized
  const title = creation ? (zh ? '创建卡片' : 'creation card') : zh ? '实时会话' : 'live sessions'
  const expandLabel = zh
    ? (expanded ? '还原' : '最大化') + title
    : (expanded ? 'Restore ' : 'Maximize ') + title
  const collapseLabel = (zh ? '收起' : 'Minimize ') + title
  const moveLabel = zh ? '拖动卡片以停靠或交换位置' : 'Drag to dock or swap cards'
  return (
    <div className="soha-realtime-session-dock__actions">
      {!expanded && (
        <Tooltip title={moveLabel}>
          <span className="soha-dock-grip" role="img" aria-label={moveLabel} />
        </Tooltip>
      )}
      <Tooltip title={disabled ? reason : label}>
        <Button
          aria-label={label}
          disabled={disabled}
          icon={<AnimatedIcon name={right ? 'panel-bottom' : 'panel-right'} />}
          size="small"
          type="text"
          onClick={() => moveCard(card, switchDockSide(card, order))}
        />
      </Tooltip>
      <Tooltip title={expandLabel}>
        <Button
          aria-label={expandLabel}
          icon={<AnimatedIcon name={expanded ? 'minimize-2' : 'maximize-2'} />}
          size="small"
          type="text"
          onClick={creation ? toggleCreationMaximized : maximizeDock}
        />
      </Tooltip>
      <Tooltip title={collapseLabel}>
        <Button
          aria-label={collapseLabel}
          icon={<AnimatedIcon name="chevron-down" />}
          size="small"
          type="text"
          onClick={onCollapse}
        />
      </Tooltip>
    </div>
  )
}
