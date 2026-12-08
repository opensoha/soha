import { Navigate, useLocation } from 'react-router-dom'

function RedirectWithTab({ to }: { to: string }) {
  const { search, hash } = useLocation()
  const [pathname, targetSearch = ''] = to.split('?')
  const merged = new URLSearchParams(targetSearch)
  new URLSearchParams(search).forEach((value, key) => {
    if (!merged.has(key)) merged.set(key, value)
  })
  const nextSearch = merged.toString()
  return <Navigate to={{ pathname, search: nextSearch ? `?${nextSearch}` : '', hash }} replace />
}

export function LegacyModelSettingsRedirectPage() {
  const { search } = useLocation()
  const hasRuntimeProfile = new URLSearchParams(search).has('runtimeProfile')
  return (
    <RedirectWithTab
      to={
        hasRuntimeProfile
          ? '/ai-workbench/agent-providers?tab=runtime-profiles'
          : '/ai-gateway/relay?tab=default-model'
      }
    />
  )
}

export function LegacyProductionOperationsRedirectPage() {
  return <RedirectWithTab to="/ai-gateway/call-logs?tab=operations" />
}
