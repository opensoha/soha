import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { Button, Modal, Spin } from 'antd'
import { lazy, Suspense, useState } from 'react'
import { useI18n } from '@/i18n'
import type { FinOpsKind, FinOpsTarget } from './kinds'

const FinOpsPanel = lazy(() => import('./panel'))

export function WorkloadFinOpsEntry({ kind, target }: { kind: FinOpsKind; target: FinOpsTarget }) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const [open, setOpen] = useState(false)
  const label = zh ? 'FinOps 建议' : 'FinOps recommendations'
  return (
    <>
      <Button onClick={() => setOpen(true)}>{label}</Button>
      {open ? (
        <Modal
          open
          title={label}
          footer={null}
          width="min(960px, calc(100vw - 32px))"
          style={viewportModalStyle}
          styles={operationModalStyles}
          onCancel={() => setOpen(false)}
        >
          <Suspense fallback={<Spin />}>
            <FinOpsPanel kind={kind} target={target} />
          </Suspense>
        </Modal>
      ) : null}
    </>
  )
}
