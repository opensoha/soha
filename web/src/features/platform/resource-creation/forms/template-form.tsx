import { parse } from 'yaml'
import { getResourceCreateTemplate } from '../templates'
import { buildMetadata } from './builders/shared'
import { MetadataFields } from './field-sections'
import { ResourceInlineForm } from './resource-inline-form'
import {
  defineResourceForm,
  type MetadataFormValues,
  type ResourceFormDefinition,
  type ResourceScopeMode,
} from './types'

export function getTemplateForm(
  kind: string,
  scopeMode: ResourceScopeMode,
): ResourceFormDefinition {
  const template: unknown = parse(getResourceCreateTemplate(kind))
  if (
    typeof template !== 'object' ||
    template == null ||
    !('apiVersion' in template) ||
    typeof template.apiVersion !== 'string' ||
    !('kind' in template) ||
    template.kind !== kind
  ) {
    throw new Error('Resource template is missing or invalid')
  }
  const { apiVersion } = template
  const namespaced = scopeMode === 'namespace'
  return defineResourceForm<MetadataFormValues>({
    apiVersion,
    kind,
    label: kind,
    scopeMode,
    defaultValues: ({ namespace }) => ({
      name: '',
      namespace: namespaced ? namespace || undefined : undefined,
      labels: [],
      annotations: [],
    }),
    buildManifest: (values) => ({
      ...template,
      apiVersion,
      kind,
      metadata: buildMetadata(values, namespaced),
    }),
    renderForm: (props) => (
      <ResourceInlineForm {...props}>
        <MetadataFields
          namespaced={namespaced}
          namespaceLoading={props.namespaceLoading}
          namespaceOptions={props.namespaceOptions}
        />
      </ResourceInlineForm>
    ),
  })
}
