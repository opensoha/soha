import type { ReactNode } from 'react'
import { SplitInspector } from '@/components/split-card-drawer'
import {
  DeliveryGatewayReadinessPanel,
  type DeliveryGatewayReadinessProps,
} from '../delivery-gateway-readiness'
import type { ReleaseBoardEntry } from '../types'

export function EvidencePanelHeader({
  title,
  description,
  actions,
}: {
  title: string
  description?: string
  actions?: ReactNode
}) {
  return (
    <header className="soha-delivery-evidence-heading">
      <div>
        <h2>{title}</h2>
        {description ? <span>{description}</span> : null}
      </div>
      {actions ? <div className="soha-delivery-evidence-actions">{actions}</div> : null}
    </header>
  )
}

export function DeliveryAssistDrawer({
  open,
  onClose,
  ...props
}: DeliveryGatewayReadinessProps & {
  open: boolean
  onClose: () => void
}) {
  return (
    <SplitInspector
      width={440}
      destroyOnHidden
      open={open}
      onClose={onClose}
      title={props.title}
      dataTestId="delivery-assist-inspector"
    >
      <DeliveryGatewayReadinessPanel {...props} />
    </SplitInspector>
  )
}

export function deliveryEvidenceContext(
  board: ReleaseBoardEntry[],
  applicationId: string,
  bindingId?: string,
) {
  const application = board.find((item) => item.applicationId === applicationId)
  const binding = bindingId
    ? board.find(
        (item) =>
          item.applicationEnvironmentId === bindingId && item.applicationId === applicationId,
      )
    : undefined
  return {
    application: application?.applicationName || applicationId,
    environment: binding?.environmentName || bindingId,
    binding,
  }
}
