import type { ReactNode } from 'react'
import { useCallback } from 'react'
import { App } from 'antd'

export interface ConfirmDialogOptions {
  title: ReactNode
  content?: ReactNode
  okText?: string
  cancelText?: string
  danger?: boolean
}

type ModalConfirmConfig = Parameters<ReturnType<typeof App.useApp>['modal']['confirm']>[0]

export interface ModalConfirmHost {
  confirm: (config: ModalConfirmConfig) => unknown
}

export function confirmModal(
  modal: ModalConfirmHost,
  options: ConfirmDialogOptions | string,
): Promise<boolean> {
  const normalized: ConfirmDialogOptions =
    typeof options === 'string' ? { title: options } : options
  return new Promise<boolean>((resolve) => {
    let settled = false
    const settle = (accepted: boolean) => {
      if (settled) return
      settled = true
      resolve(accepted)
    }
    modal.confirm({
      title: normalized.title,
      content: normalized.content,
      okText: normalized.okText,
      cancelText: normalized.cancelText,
      okButtonProps: normalized.danger ? { danger: true } : undefined,
      onOk: () => settle(true),
      onCancel: () => settle(false),
      afterClose: () => settle(false),
    })
  })
}

export function useConfirmDialog() {
  const { modal } = App.useApp()
  return useCallback(
    (options: ConfirmDialogOptions | string) => confirmModal(modal, options),
    [modal],
  )
}
