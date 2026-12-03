import { DiffOutlined } from '@ant-design/icons'
import { Button, Modal, Spin } from 'antd'
import { lazy, Suspense, useState } from 'react'
import { useI18n } from '@/i18n'
import type { ComparisonKind, ComparisonTarget } from './kinds'

const ComparisonPanel = lazy(() => import('./panel'))

export function ResourceComparisonEntry({
  kind,
  initialTarget,
}: {
  kind: ComparisonKind
  initialTarget?: ComparisonTarget
}) {
  const { localeCode } = useI18n()
  const [open, setOpen] = useState(false)
  const label = localeCode === 'zh_CN' ? '差异对比' : 'Compare'
  return (
    <>
      <Button icon={<DiffOutlined aria-hidden="true" />} onClick={() => setOpen(true)}>
        {label}
      </Button>
      {open ? (
        <Modal
          open
          title={localeCode === 'zh_CN' ? '资源差异对比' : 'Compare Kubernetes resources'}
          footer={null}
          width="min(1320px, calc(100vw - 32px))"
          onCancel={() => setOpen(false)}
        >
          <Suspense fallback={<Spin />}>
            <ComparisonPanel initialKind={kind} initialTarget={initialTarget} />
          </Suspense>
        </Modal>
      ) : null}
    </>
  )
}
