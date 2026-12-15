import { describe, expect, it } from 'vitest'
import {
  MAX_TEXT_ATTACHMENTS,
  readFolderAttachments,
  readTextAttachment,
  readTextAttachments,
} from '../attachments'

function makeFile(name: string, content: string | Uint8Array, webkitRelativePath?: string) {
  const bytes = typeof content === 'string' ? new TextEncoder().encode(content) : content
  const file = new File([new Uint8Array(bytes).buffer], name)
  Object.defineProperty(file, 'arrayBuffer', { value: async () => bytes.buffer })
  if (webkitRelativePath) {
    Object.defineProperty(file, 'webkitRelativePath', { value: webkitRelativePath })
  }
  return file
}

describe('chat-ui text & folder attachment helpers', () => {
  it('reads supported code/text files and rejects binary/oversized/unsupported', async () => {
    const parsed = await readTextAttachment(makeFile('app.ts', 'export const ok = true\n'))
    expect(parsed.name).toBe('app.ts')
    expect(parsed.content).toBe('export const ok = true\n')

    await expect(readTextAttachment(makeFile('bin.log', new Uint8Array([0, 1, 2])))).rejects.toThrow()
    await expect(readTextAttachment(makeFile('bad.txt', new Uint8Array([0xff])))).rejects.toThrow()
    await expect(
      readTextAttachment(makeFile('big.txt', new Uint8Array(65_537))),
    ).rejects.toThrow()
    await expect(readTextAttachment(makeFile('doc.pdf', '%PDF-1.4'))).rejects.toThrow()
  })

  it('filters ignored folder directories, skips binaries, and enforces max 8 files', async () => {
    const files = [
      makeFile('app.ts', 'const a = 1', 'repo/src/app.ts'),
      makeFile('index.js', 'module.exports = {}', 'repo/node_modules/pkg/index.js'),
      makeFile('HEAD', 'ref: refs/heads/main', 'repo/.git/HEAD'),
      makeFile('logo.png', new Uint8Array([137, 80, 78, 71]), 'repo/assets/logo.png'),
      makeFile('README.md', '# Hi', 'repo/README.md'),
    ]
    const result = await readFolderAttachments(files, 0)
    expect(result.attachments.map((a) => a.name)).toEqual(['repo/src/app.ts', 'repo/README.md'])
    expect(result.skippedCount).toBe(3)
    expect(result.truncatedCount).toBe(0)

    const many = Array.from({ length: 10 }, (_, idx) => makeFile(`f${idx}.ts`, `export const v = ${idx}`))
    const capped = await readTextAttachments(many, 2)
    expect(capped.attachments).toHaveLength(MAX_TEXT_ATTACHMENTS - 2)
    expect(capped.truncatedCount).toBe(4)
  })
})
