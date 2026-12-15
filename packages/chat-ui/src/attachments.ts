export interface ChatTextAttachment {
  id: string
  name: string
  content: string
}

export interface ChatAttachmentBatchResult {
  attachments: ChatTextAttachment[]
  skippedCount: number
  truncatedCount: number
  firstError?: string
}

export const MAX_TEXT_ATTACHMENTS = 8
export const MAX_TEXT_ATTACHMENT_BYTES = 65_536

// Must stay aligned with backend validateChatAttachment in internal/application/copilot/context_references.go
export const TEXT_ATTACHMENT_EXTENSIONS = [
  '.txt',
  '.log',
  '.md',
  '.json',
  '.yaml',
  '.yml',
  '.toml',
  '.ini',
  '.conf',
  '.cfg',
  '.csv',
  '.xml',
  '.ts',
  '.tsx',
  '.js',
  '.jsx',
  '.mjs',
  '.cjs',
  '.py',
  '.go',
  '.java',
  '.kt',
  '.rs',
  '.rb',
  '.php',
  '.sh',
  '.bash',
  '.zsh',
  '.sql',
  '.html',
  '.htm',
  '.css',
  '.scss',
  '.less',
  '.vue',
  '.svelte',
  '.c',
  '.cc',
  '.cpp',
  '.h',
  '.hpp',
  '.cs',
  '.swift',
  '.env',
  '.properties',
  '.graphql',
  '.proto',
  '.dockerfile',
] as const

export const TEXT_ATTACHMENT_ACCEPT = TEXT_ATTACHMENT_EXTENSIONS.join(',')

const SUPPORTED_EXTENSION_SET = new Set<string>(TEXT_ATTACHMENT_EXTENSIONS)

const IGNORED_FOLDER_SEGMENTS = new Set([
  '.git',
  'node_modules',
  'dist',
  'build',
  '.next',
  'vendor',
  '__pycache__',
  '.venv',
  'target',
  '.idea',
  '.vscode',
  '.ds_store',
])

function normalizeAttachmentName(rawName: string): string {
  const cleaned = rawName.trim().replace(/^\/+/, '')
  return cleaned.length > 256 ? cleaned.slice(cleaned.length - 256) : cleaned
}

function fileExtension(name: string): string {
  const dot = name.lastIndexOf('.')
  return dot >= 0 ? name.slice(dot).toLowerCase() : ''
}

function isIgnoredFolderPath(relativePath: string): boolean {
  const segments = relativePath.split('/').filter(Boolean)
  if (segments.some((segment) => IGNORED_FOLDER_SEGMENTS.has(segment.toLowerCase()))) {
    return true
  }
  const directories = segments.slice(0, -1)
  if (directories.some((dir) => dir.startsWith('.'))) {
    return true
  }
  const leaf = segments[segments.length - 1] ?? ''
  return leaf.toLowerCase() === '.ds_store'
}

export async function readTextAttachment(
  file: File,
  nameOverride?: string,
): Promise<ChatTextAttachment> {
  const name = normalizeAttachmentName(nameOverride || file.name)
  const extension = fileExtension(name)
  if (!name || !SUPPORTED_EXTENSION_SET.has(extension) || file.size > MAX_TEXT_ATTACHMENT_BYTES) {
    throw new Error('请选择不超过 64 KiB 的文本、代码、日志或配置文件。')
  }
  const content = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
  if (content.includes('\0')) {
    throw new Error('不支持二进制文件。')
  }
  return { id: crypto.randomUUID(), name, content }
}

async function readBatchAttachments(
  files: readonly File[],
  existingCount: number,
  options: { isFolder: boolean },
): Promise<ChatAttachmentBatchResult> {
  const remaining = Math.max(0, MAX_TEXT_ATTACHMENTS - existingCount)
  const attachments: ChatTextAttachment[] = []
  let skippedCount = 0
  let truncatedCount = 0
  let firstError: string | undefined

  const candidates = options.isFolder
    ? files.filter((file) => !isIgnoredFolderPath(file.webkitRelativePath || file.name))
    : files
  if (options.isFolder) {
    skippedCount += files.length - candidates.length
  }

  for (const file of candidates) {
    if (attachments.length >= remaining) {
      truncatedCount += 1
      continue
    }
    const rawPath = options.isFolder ? file.webkitRelativePath || file.name : file.name
    try {
      const parsed = await readTextAttachment(file, rawPath)
      attachments.push(parsed)
    } catch (cause) {
      skippedCount += 1
      if (!firstError && cause instanceof Error) {
        firstError = cause.message
      }
    }
  }

  return { attachments, skippedCount, truncatedCount, firstError }
}

export function readTextAttachments(
  files: readonly File[],
  existingCount = 0,
): Promise<ChatAttachmentBatchResult> {
  return readBatchAttachments(files, existingCount, { isFolder: false })
}

export function readFolderAttachments(
  files: readonly File[],
  existingCount = 0,
): Promise<ChatAttachmentBatchResult> {
  return readBatchAttachments(files, existingCount, { isFolder: true })
}
