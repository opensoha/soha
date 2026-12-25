import { Form } from 'antd'
import { useId, useLayoutEffect, type ReactNode } from 'react'
import type { ResourceFormRendererProps } from './types'

export function ResourceInlineForm<Values extends object>({
  children,
  disabled,
  onChange,
  registerValidate,
  value,
}: ResourceFormRendererProps<Values> & { children: ReactNode }) {
  const [form] = Form.useForm<Values>()
  const formId = useId()

  useLayoutEffect(() => {
    form.setFieldsValue(value as Parameters<typeof form.setFieldsValue>[0])
  }, [form, value])

  useLayoutEffect(() => {
    if (!registerValidate) return
    registerValidate(async () => {
      await form.validateFields()
      return form.getFieldsValue(true)
    })
    return () => registerValidate(undefined)
  }, [form, registerValidate])

  return (
    <Form<Values>
      className="soha-resource-inline-form"
      disabled={disabled}
      form={form}
      initialValues={value}
      layout="vertical"
      name={formId}
      size="small"
      onValuesChange={() => onChange(form.getFieldsValue(true) as Values)}
    >
      {children}
    </Form>
  )
}
