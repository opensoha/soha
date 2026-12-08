import { GatewayPageCoordinator } from './page-coordinator'

export function ServiceAccountsCredentialsWorkspace({
  view = 'service-accounts',
}: {
  view?: 'service-accounts' | 'personal-tokens'
} = {}) {
  return (
    <GatewayPageCoordinator section={view === 'personal-tokens' ? 'personal-tokens' : 'tokens'} />
  )
}
