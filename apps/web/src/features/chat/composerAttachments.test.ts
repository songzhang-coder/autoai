import { describe, expect, it } from 'vitest'
import {
  composeSendText,
  composerFileName,
  filesFromDataTransfer,
  type ComposerAttachment,
} from './composerAttachments'

describe('composerAttachments', () => {
  it('renames anonymous paste screenshots with unique names', () => {
    const raw = new File([new Uint8Array([1, 2, 3])], 'image.png', { type: 'image/png' })
    expect(composerFileName(raw, 'paste')).toMatch(/^paste-[a-z0-9]+\.png$/)
  })

  it('keeps picked file names', () => {
    const raw = new File([new Uint8Array([1])], 'report.pdf', { type: 'application/pdf' })
    expect(composerFileName(raw, 'pick')).toBe('report.pdf')
  })

  it('does not double-count the same paste from files and items', () => {
    const bytes = new Uint8Array([1, 2, 3, 4])
    const fromFiles = new File([bytes], 'image.png', { type: 'image/png', lastModified: 1 })
    const fromItems = new File([bytes], 'image.png', { type: 'image/png', lastModified: 2 })
    const data = {
      files: {
        length: 1,
        0: fromFiles,
        item: (i: number) => (i === 0 ? fromFiles : null),
        [Symbol.iterator]: function* () {
          yield fromFiles
        },
      } as unknown as FileList,
      items: {
        length: 1,
        0: { kind: 'file', getAsFile: () => fromItems },
      } as unknown as DataTransferItemList,
    } as DataTransfer
    expect(filesFromDataTransfer(data)).toHaveLength(1)
  })

  it('appends workspace mentions when sending with attachments', () => {
    const attachments: ComposerAttachment[] = [
      {
        id: '1',
        fileName: 'a.png',
        mimeType: 'image/png',
        previewUrl: null,
        file: null,
        path: 'a.png',
        status: 'ready',
      },
      {
        id: '2',
        fileName: 'b.txt',
        mimeType: 'text/plain',
        previewUrl: null,
        file: null,
        path: 'notes/b.txt',
        status: 'ready',
      },
      {
        id: '3',
        fileName: 'c.png',
        mimeType: 'image/png',
        previewUrl: null,
        file: null,
        path: null,
        status: 'pending',
      },
    ]
    expect(composeSendText('看看这个', attachments)).toBe(
      '看看这个 @workspace/a.png @workspace/notes/b.txt',
    )
    expect(composeSendText('  ', attachments)).toBe('@workspace/a.png @workspace/notes/b.txt')
  })
})
