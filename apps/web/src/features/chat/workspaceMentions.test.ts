import { describe, expect, it } from 'vitest'
import { splitWorkspaceMentions } from './workspaceMentions'

describe('splitWorkspaceMentions', () => {
  it('keeps plain text', () => {
    expect(splitWorkspaceMentions('你好')).toEqual([{ kind: 'text', text: '你好' }])
  })

  it('splits image and file mentions out of the sentence', () => {
    expect(splitWorkspaceMentions('看看这个 @workspace/bot/a.png @workspace/bot/notes/b.txt')).toEqual([
      { kind: 'text', text: '看看这个 ' },
      {
        kind: 'file',
        file: { path: 'bot/a.png', name: 'a.png', kind: 'image' },
      },
      { kind: 'text', text: ' ' },
      {
        kind: 'file',
        file: { path: 'bot/notes/b.txt', name: 'b.txt', kind: 'file' },
      },
    ])
  })

  it('reads quoted paths and leaves trailing punctuation in the text', () => {
    const parts = splitWorkspaceMentions('@"workspace/my shot.jpg"。')
    expect(parts).toEqual([
      {
        kind: 'file',
        file: { path: 'my shot.jpg', name: 'my shot.jpg', kind: 'image' },
      },
      { kind: 'text', text: '。' },
    ])
  })

  it('keeps a mention that escapes the workspace as text', () => {
    expect(splitWorkspaceMentions('看 @workspace/../../etc/passwd')).toEqual([
      { kind: 'text', text: '看 @workspace/../../etc/passwd' },
    ])
  })
})
