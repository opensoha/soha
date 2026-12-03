import { api } from '@/services/api-client'
import type { AssistantMeshInquiryEnvelope } from '@opensoha/contracts/gen/ts/sohaapi'

export const MESH_INQUIRIES = '/copilot/assistant-mesh/inquiries'

export function receptionInquiryPath(id: string) {
  return `${MESH_INQUIRIES}/${encodeURIComponent(id)}`
}

export async function readReceptionInquiry(id: string) {
  return (await api.getEnvelope<AssistantMeshInquiryEnvelope>(receptionInquiryPath(id))).data
}
