import { buildClusterScopedPath } from '@/features/platform/platform-scope-query'
import { ApiError } from '@/services/api-error'
import { api } from '@/services/api-client'
import type { components, operations } from '@opensoha/contracts/gen/ts/sohaapi'

export type TLSPage = components['schemas']['KubernetesTLSCertificatePage']
export type TLSItem = components['schemas']['KubernetesTLSCertificateItem']
export type TLSSource = components['schemas']['KubernetesTLSCertificateSource']
export type TLSFilters = NonNullable<
  operations['listKubernetesTLSCertificates']['parameters']['query']
>
export type TLSRetryInput = components['schemas']['KubernetesTLSCertificateRetryInput']
export type TLSRetryReceipt = components['schemas']['KubernetesTLSCertificateRetryEnvelope']['data']

export function listTLSCertificates(clusterId: string, filters: TLSFilters, signal?: AbortSignal) {
  const { namespace, ...query } = filters
  return api.getEnvelope<TLSPage>(
    buildClusterScopedPath(
      encodeURIComponent(clusterId),
      'network/tls-certificates',
      namespace,
      query,
    ),
    { signal },
  )
}

export async function retryTLSCertificate(
  clusterId: string,
  namespace: string,
  name: string,
  input: TLSRetryInput,
) {
  const path = `/clusters/${encodeURIComponent(clusterId)}/network/tls-certificates/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/retry`
  const response = await api.post<{ data: TLSRetryReceipt }>(path, input)
  const receipt = response?.data
  if (
    receipt?.certificate?.uid !== input.uid ||
    receipt.certificate.namespace !== namespace ||
    receipt.certificate.name !== name
  )
    throw new ApiError(502, 'Certificate retry receipt did not match the submitted target.', {
      method: 'POST',
      path,
    })
  return receipt
}
