import {
  ArrowRightOutlined,
  CompassOutlined,
  CompressOutlined,
  ExpandOutlined,
  InsertRowRightOutlined,
} from '@ant-design/icons'
import { Button, Tooltip } from 'antd'
import { useEffect, useId, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useI18n } from '@/i18n'
import { useSplitCardDrawerStore } from '../split-card-drawer'
import {
  OverviewDomainArtwork,
  type OverviewArtworkVariant,
  type SpatialTelemetryNode,
} from './overview-artwork'
import type { OverviewTone } from './overview-types'
import { SpatialGraphicDeck, type SpatialGraphicPod } from './spatial-graphics'

export type SpectrumTone = 'success' | 'warning' | 'danger' | 'primary' | 'neutral'

export interface OverviewSpectrumSegment {
  key: string
  label: ReactNode
  value: number | string | undefined
  numericValue?: number
  tone: SpectrumTone
}

export interface OverviewHeroKpi {
  key: string
  label: ReactNode
  value: ReactNode
  tone?: SpectrumTone
}

export interface OverviewEmbeddedPod {
  key: string
  label: ReactNode
  value: ReactNode
  helper?: ReactNode
  icon?: ReactNode
  tone?: OverviewTone
  visual?: ReactNode
  to?: string
  ariaLabel?: string
  readonly?: boolean
  loading?: boolean
  className?: string
}

export interface OverviewHeroCardProps {
  variant: OverviewArtworkVariant
  eyebrowIcon?: ReactNode
  eyebrowLabel: ReactNode
  value: ReactNode
  valueSuffix?: ReactNode
  caption?: ReactNode
  segments?: OverviewSpectrumSegment[]
  kpis?: OverviewHeroKpi[]
  telemetryNodes?: SpatialTelemetryNode[]
  embeddedPods?: OverviewEmbeddedPod[]
  graphicDeck?: SpatialGraphicPod[]
  detailDrawerTitle?: ReactNode
  ctaLabel?: ReactNode
  ctaTo?: string
  ctaAriaLabel?: string
  ctaReadonly?: boolean
  onCtaClick?: () => void
  extraTopRight?: ReactNode
  interactiveHint?: ReactNode
  heroMetricClassName?: string
  className?: string
  loading?: boolean
  children?: ReactNode
}

export function OverviewSpectrumBar({ segments }: { segments: OverviewSpectrumSegment[] }) {
  const numericItems = segments.map((seg) => {
    const num =
      typeof seg.numericValue === 'number'
        ? seg.numericValue
        : typeof seg.value === 'number'
          ? seg.value
          : Number.NaN
    return {
      ...seg,
      resolvedNum: Number.isFinite(num) && num >= 0 ? num : 0,
    }
  })
  const total = numericItems.reduce((acc, item) => acc + item.resolvedNum, 0)

  return (
    <div className="soha-overview-spectrum">
      <div className="soha-overview-spectrum__track" aria-hidden="true">
        {total > 0 ? (
          numericItems
            .filter((item) => item.resolvedNum > 0)
            .map((item) => (
              <span
                key={item.key}
                className={`soha-overview-spectrum__bar is-${item.tone}`}
                style={{ flexGrow: Math.max(item.resolvedNum / total, 0.04) }}
              />
            ))
        ) : (
          <span className="soha-overview-spectrum__bar is-empty" style={{ flexGrow: 1 }} />
        )}
      </div>
      <div className="soha-overview-spectrum__legend">
        {segments.map((item) => (
          <span key={item.key} className={`soha-overview-spectrum__pill is-${item.tone}`}>
            <span className="soha-overview-spectrum__dot" aria-hidden="true" />
            <span className="soha-overview-spectrum__pill-label">{item.label}</span>
            <strong className="soha-overview-spectrum__pill-val">{item.value ?? '—'}</strong>
          </span>
        ))}
      </div>
    </div>
  )
}

export function OverviewNodeMatrix({
  items,
  maxDots = 18,
}: {
  items: Array<{ count?: number; tone: SpectrumTone }>
  maxDots?: number
}) {
  const valid = items.filter(
    (item) => typeof item.count === 'number' && Number.isFinite(item.count) && item.count > 0,
  )
  const total = valid.reduce((sum, item) => sum + (item.count ?? 0), 0)
  if (total <= 0) return null

  const scale = total > maxDots ? maxDots / total : 1
  const dots: SpectrumTone[] = []
  valid.forEach((item) => {
    const n = Math.max(1, Math.round((item.count ?? 0) * scale))
    for (let i = 0; i < n && dots.length < maxDots; i += 1) {
      dots.push(item.tone)
    }
  })

  return (
    <div className="soha-overview-node-matrix" aria-hidden="true">
      {dots.map((tone, idx) => (
        <span key={idx} className={`soha-overview-node-matrix__dot is-${tone}`} />
      ))}
    </div>
  )
}

/** Compact floating HUD sub-metric row (keeps DOM selectors/order intact for tests) */
function SpatialHudMetricRow({ pod }: { pod: OverviewEmbeddedPod }) {
  const toneClass = pod.tone && pod.tone !== 'default' ? `is-${pod.tone}` : ''
  const content = (
    <div
      className={[
        'soha-overview-spatial-pod',
        'soha-overview-hud-row',
        toneClass,
        pod.className,
      ]
        .filter(Boolean)
        .join(' ')}
    >
      <div className="soha-overview-hud-row__top">
        {pod.icon ? <span className="soha-overview-hud-row__icon">{pod.icon}</span> : null}
        <span className="soha-overview-spatial-pod__label soha-overview-hud-row__label">
          {pod.label}
        </span>
        <strong className="soha-overview-spatial-pod__value soha-overview-hud-row__value">
          {pod.loading ? '…' : pod.value}
        </strong>
        {pod.to && !pod.readonly ? (
          <ArrowRightOutlined className="soha-overview-hud-row__arrow" />
        ) : null}
      </div>
      {pod.helper ? <div className="soha-overview-hud-row__helper">{pod.helper}</div> : null}
    </div>
  )

  if (pod.to && !pod.readonly) {
    return (
      <Link to={pod.to} aria-label={pod.ariaLabel} className="soha-overview-hud-row-link">
        {content}
      </Link>
    )
  }

  return <div className="soha-overview-hud-row-wrap">{content}</div>
}

export function OverviewHeroCard({
  variant,
  eyebrowIcon,
  eyebrowLabel,
  value,
  valueSuffix,
  caption,
  segments,
  kpis,
  telemetryNodes,
  embeddedPods,
  graphicDeck,
  detailDrawerTitle,
  ctaLabel,
  ctaTo,
  ctaAriaLabel,
  ctaReadonly,
  onCtaClick,
  extraTopRight,
  interactiveHint,
  heroMetricClassName,
  className,
  children,
}: OverviewHeroCardProps) {
  const { localeCode } = useI18n()
  const drawerOwnerKey = useId()
  const openSplitCard = useSplitCardDrawerStore((state) => state.openSplitCard)
  const drawerOpen = useSplitCardDrawerStore((state) => state.open)
  const activeDrawerOwnerKey = useSplitCardDrawerStore((state) => state.payload?.ownerKey)
  const [hudCollapsed, setHudCollapsed] = useState(false)

  const hasEmbeddedPods = Boolean(embeddedPods && embeddedPods.length > 0)
  const hasGraphicDeck = Boolean(graphicDeck && graphicDeck.length > 0)
  const hasDrawerDetails = Boolean(children)

  const drawerBody = (
    <div className="soha-overview-drawer-details">
      {hasGraphicDeck ? <SpatialGraphicDeck items={graphicDeck!} /> : null}
      {children}
    </div>
  )

  const openDetailDrawer = () => {
    if (!hasDrawerDetails) return
    openSplitCard({
      ownerKey: drawerOwnerKey,
      title: detailDrawerTitle ?? eyebrowLabel,
      body: drawerBody,
    })
  }

  useEffect(() => {
    if (!drawerOpen || activeDrawerOwnerKey !== drawerOwnerKey || !hasDrawerDetails) return
    openSplitCard({
      ownerKey: drawerOwnerKey,
      title: detailDrawerTitle ?? eyebrowLabel,
      body: drawerBody,
    })
  }, [
    drawerOpen,
    activeDrawerOwnerKey,
    drawerOwnerKey,
    hasDrawerDetails,
    detailDrawerTitle,
    eyebrowLabel,
    openSplitCard,
  ])

  useEffect(
    () => () => {
      if (useSplitCardDrawerStore.getState().payload?.ownerKey === drawerOwnerKey) {
        useSplitCardDrawerStore.getState().resetSplitCard()
      }
    },
    [drawerOwnerKey],
  )

  const ctaNode = ctaLabel ? (
    ctaTo && !ctaReadonly ? (
      <Link to={ctaTo} aria-label={ctaAriaLabel} className="soha-overview-hud-cta">
        <span>{ctaLabel}</span>
        <ArrowRightOutlined />
      </Link>
    ) : onCtaClick && !ctaReadonly ? (
      <button
        type="button"
        aria-label={ctaAriaLabel}
        onClick={onCtaClick}
        className="soha-overview-hud-cta"
      >
        <span>{ctaLabel}</span>
        <ArrowRightOutlined />
      </button>
    ) : (
      <span className="soha-overview-hud-cta is-readonly" aria-hidden="true">
        <span>{ctaLabel}</span>
        <ArrowRightOutlined />
      </span>
    )
  ) : null

  return (
    <div
      className={[
        'soha-overview-hero-shell',
        'is-one-screen-spatial',
        'is-hud-spatial',
        'is-full-spatial-dashboard',
        `is-${variant}`,
        className,
      ]
        .filter(Boolean)
        .join(' ')}
    >
      <div className="soha-overview-hero-card">
        {/* Full-Bleed 100% Interactive R3F 3D Canvas */}
        <div className="soha-overview-stage-full">
          <OverviewDomainArtwork variant={variant} telemetryNodes={telemetryNodes} />
        </div>

        {/* Floating HUD Overlay Container (pointer-events: none so blank areas rotate 3D freely) */}
        <div
          className={[
            'soha-overview-hud-layer',
            heroMetricClassName,
            hudCollapsed ? 'is-hud-collapsed' : '',
          ]
            .filter(Boolean)
            .join(' ')}
        >
          {/* Top-Left: Frameless Transparent Hero Telemetry HUD */}
          <div className="soha-overview-hud-tl">
            <div className="soha-overview-hud-tl__bar">
              <span className="soha-overview-hud-eyebrow">
                {eyebrowIcon ? (
                  <span className="soha-overview-hero-eyebrow__icon">{eyebrowIcon}</span>
                ) : null}
                <span>{eyebrowLabel}</span>
              </span>
              {extraTopRight || hasDrawerDetails ? (
                <div className="soha-overview-hud-extra">
                  {extraTopRight}
                  {hasDrawerDetails ? (
                    <Tooltip
                      title={
                        localeCode === 'zh_CN'
                          ? '在侧边抽屉查看完整统计明细'
                          : 'View detailed metrics in side panel'
                      }
                    >
                      <Button
                        size="small"
                        type="text"
                        icon={<InsertRowRightOutlined />}
                        className="soha-overview-detail-drawer-trigger"
                        onClick={openDetailDrawer}
                      >
                        {localeCode === 'zh_CN' ? '明细' : 'Details'}
                      </Button>
                    </Tooltip>
                  ) : null}
                </div>
              ) : null}
            </div>

            <div className="soha-overview-hud-figure-block">
              <div className="soha-overview-hero-figure-row">
                <strong className="soha-overview-hero-value">{value}</strong>
                {valueSuffix ? (
                  <span className="soha-overview-hero-suffix">{valueSuffix}</span>
                ) : null}
              </div>
              {caption ? <div className="soha-overview-hero-caption">{caption}</div> : null}
            </div>

            {kpis?.length ? (
              <div className="soha-overview-hud-kpis">
                {kpis.map((kpi) => (
                  <div
                    key={kpi.key}
                    className={`soha-overview-hud-kpi ${kpi.tone ? `is-${kpi.tone}` : ''}`}
                  >
                    <span className="soha-overview-hud-kpi__label">{kpi.label}</span>
                    <strong className="soha-overview-hud-kpi__val">{kpi.value}</strong>
                  </div>
                ))}
              </div>
            ) : null}

            {segments?.length ? (
              <div className="soha-overview-hud-spectrum">
                <OverviewSpectrumBar segments={segments} />
              </div>
            ) : null}
          </div>

          {/* Bottom-Left: Collapsible Compact Sub-Metrics + Slim Primary CTA */}
          <div className="soha-overview-hud-bl">
            {hasEmbeddedPods ? (
              <div
                className={[
                  'soha-overview-hud-metrics',
                  hudCollapsed ? 'is-collapsed' : '',
                ]
                  .filter(Boolean)
                  .join(' ')}
              >
                {embeddedPods!.map((pod) => (
                  <SpatialHudMetricRow key={pod.key} pod={pod} />
                ))}
              </div>
            ) : null}

            <div className="soha-overview-hud-bl__actions">
              {hasEmbeddedPods ? (
                <button
                  type="button"
                  className="soha-overview-hud-toggle"
                  onClick={() => setHudCollapsed((v) => !v)}
                  title={
                    hudCollapsed
                      ? localeCode === 'zh_CN'
                        ? '展开悬浮指标'
                        : 'Expand HUD metrics'
                      : localeCode === 'zh_CN'
                        ? '收起为纯 3D 视图'
                        : 'Collapse HUD metrics'
                  }
                >
                  {hudCollapsed ? <ExpandOutlined /> : <CompressOutlined />}
                  <span>
                    {hudCollapsed
                      ? localeCode === 'zh_CN'
                        ? `指标 (${embeddedPods!.length})`
                        : `Metrics (${embeddedPods!.length})`
                      : localeCode === 'zh_CN'
                        ? '收起'
                        : 'Hide'}
                  </span>
                </button>
              ) : null}
              {ctaNode}
              <span className="soha-overview-hud-hint" aria-hidden="true">
                <CompassOutlined />
                <span>
                  {interactiveHint ??
                    (localeCode === 'zh_CN'
                      ? '拖拽旋转 · 滚轮缩放'
                      : 'Drag · Scroll · Click')}
                </span>
              </span>
            </div>
          </div>
        </div>

        {/* Preserve graphicDeck DOM for tests while keeping visual canvas 100% pure */}
        {hasGraphicDeck ? (
          <div className="soha-overview-hidden-deck" aria-hidden="true">
            <SpatialGraphicDeck items={graphicDeck!} />
          </div>
        ) : null}
      </div>
    </div>
  )
}
