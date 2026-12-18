import { useI18n } from '@/i18n'
import { ResourceNamespaceSelect } from '@/features/platform/shared/resource-namespace-select'
import {
  ResourceNamespaceProvider,
  useResourceNamespaces,
} from '@/features/platform/shared/use-resource-namespaces'
import { Button, Select } from 'antd'
import { useSearchParams } from 'react-router-dom'
import type { TLSFilters } from './api'
import { TLSResults } from './results'

const states = [
  ['failed', '签发失败', 'Issuance failed'],
  ['expiring', '到期或已过期', 'Due or expired'],
  ['unknown', '状态未知', 'Unknown'],
  ['healthy', '正常', 'Healthy'],
  ['issuing', '签发中', 'Issuing'],
  ['issued', '已签发', 'Issued'],
] as const

export function NetworkTLSCertificatesPage() {
  const zh = useI18n().localeCode === 'zh_CN'
  const resourceNamespace = useResourceNamespaces('network:tls-certificates')
  const clusterId = resourceNamespace.clusterId ?? ''
  const namespacesParam = resourceNamespace.namespacesParam
  const [params, setParams] = useSearchParams()
  const state = states.find(([value]) => value === params.get('state'))?.[0]
  const windowDays = params.get('windowDays') === '7' ? 7 : 30

  const update = (nextState?: TLSFilters['state'], nextWindow = windowDays) => {
    const next = new URLSearchParams(params)
    if (nextState) next.set('state', nextState)
    else next.delete('state')
    if (nextWindow === 7) next.set('windowDays', '7')
    else next.delete('windowDays')
    setParams(next)
  }
  const clear = (
    <Button size="small" type="link" onClick={() => update(undefined, 30)}>
      {zh ? '清除筛选' : 'Clear filters'}
    </Button>
  )
  const stateLabel = zh ? '证书状态' : 'Certificate state'
  const windowLabel = zh ? '到期窗口' : 'Expiry window'
  return (
    <ResourceNamespaceProvider value={resourceNamespace.contextValue}>
      <section className="soha-page soha-tls-dashboard" aria-labelledby="tls-certificates-title">
        <h1 id="tls-certificates-title" className="soha-tls-sr-only">
          {zh ? 'TLS 证书' : 'TLS certificates'}
        </h1>
        <div className="soha-tls-dashboard__filters">
          <ResourceNamespaceSelect
            bare
            clusterId={resourceNamespace.clusterId}
            selectedList={resourceNamespace.selectedList}
            isAll={resourceNamespace.isAll}
            namespaces={resourceNamespace.namespaces}
            namespacesLoading={resourceNamespace.namespacesLoading}
            onChange={resourceNamespace.setSelection}
          />
          <label>
            <span>{stateLabel}</span>
            <Select
              aria-label={stateLabel}
              value={state ?? ''}
              options={[
                { value: '', label: zh ? '全部状态' : 'All states' },
                ...states.map(([value, chinese, english]) => ({
                  value,
                  label: zh ? chinese : english,
                })),
              ]}
              onChange={(value) => update(states.find(([state]) => state === value)?.[0])}
            />
          </label>
          <label>
            <span>{windowLabel}</span>
            <Select
              aria-label={windowLabel}
              value={windowDays}
              options={[
                { value: 30, label: zh ? '30 天' : '30 days' },
                { value: 7, label: zh ? '7 天' : '7 days' },
              ]}
              onChange={(value) => update('expiring', value)}
            />
          </label>
          {(state || windowDays === 7) && clear}
        </div>
        <TLSResults
          key={JSON.stringify([clusterId, namespacesParam])}
          clusterId={clusterId}
          filters={{ namespaces: namespacesParam ?? undefined, state, windowDays, limit: 25 }}
          emptyActions={state || windowDays === 7 ? clear : undefined}
        />
      </section>
    </ResourceNamespaceProvider>
  )
}
