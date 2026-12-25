import { parseAllDocuments } from 'yaml'

export function formatK8sResourceYaml(draft: string, baseline: string) {
  if (draft === baseline) return draft

  // The failsafe schema keeps plain scalars as written, preserving Kubernetes' value interpretation.
  const documents = parseAllDocuments(draft, { schema: 'failsafe', resolveKnownTags: false })
  if (!documents.length) return draft

  const formatted = documents
    .map((document) => document.toString({ indentSeq: false, lineWidth: 0 }))
    .join('')
  return draft.includes('\r\n') ? formatted.replaceAll('\n', '\r\n') : formatted
}
