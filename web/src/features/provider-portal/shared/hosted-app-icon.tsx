import { AnimatedIcon, type AnimatedIconName } from '@/components/animated-icon'
import type { HostedAppKind } from '@/features/app-hosting'

const APP_ICON_TONES = ['blue', 'teal', 'violet', 'amber', 'sky', 'rose'] as const

function hashString(input: string): number {
  let hash = 0
  for (let i = 0; i < input.length; i += 1) {
    hash = (hash * 31 + input.charCodeAt(i)) >>> 0
  }
  return hash
}

function resolveAppIconName(name: string, kind: HostedAppKind): AnimatedIconName {
  if (/看板|效能|成本|周报|报告|指标|实验|对照/.test(name)) return 'area-chart'
  if (/诊断|域名|证书|安全|风控/.test(name)) return 'shield-check'
  if (/值班|发布|交接|变更|上线/.test(name)) return 'rocket'
  if (/sql|血缘|数据|表|库/i.test(name)) return 'database'
  if (/k8s|kubernetes|集群|节点|容量/i.test(name)) return 'cluster'
  if (/清单|资产|导出|盘点/.test(name)) return 'layers'
  return kind === 'dynamic' ? 'zap' : 'panels-top-left'
}

export interface HostedAppIconProps {
  id: string
  name: string
  kind: HostedAppKind
  size?: number
}

export function HostedAppIcon({ id, name, kind, size = 44 }: HostedAppIconProps) {
  const tone = APP_ICON_TONES[hashString(id || name) % APP_ICON_TONES.length]
  const iconName = resolveAppIconName(name, kind)

  return (
    <span
      className={`soha-hosted-app-icon is-${tone}`}
      style={{
        width: size,
        height: size,
        fontSize: Math.round(size * 0.45),
      }}
      aria-hidden="true"
    >
      <AnimatedIcon name={iconName} />
    </span>
  )
}
