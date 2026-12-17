import { describe, expect, it } from 'bun:test'
import {
  buildFileLinkHtml,
  buildKnownPathIndex,
  linkifyFileRefsInHtml,
  looksLikeDirectoryPath,
  parseGrepResultLine,
  parsePathLineRef,
  pathFromOperatedTool,
  toRepoRelativePath,
} from './chatFileLink'
import {
  listOperatedOpenPaths,
  normalizeOperatedFilePaths,
} from './ws/operatedFilePaths'

describe('parsePathLineRef', () => {
  it('parses basename with line range (screenshot format)', () => {
    const ref = parsePathLineRef('csm_pcinfo_service.go:1058-1059')
    expect(ref).toEqual({
      path: 'csm_pcinfo_service.go',
      line: 1058,
      endLine: 1059,
      raw: 'csm_pcinfo_service.go:1058-1059',
    })
  })

  it('parses path with single line', () => {
    const ref = parsePathLineRef('foo/bar.go:42')
    expect(ref?.path).toBe('foo/bar.go')
    expect(ref?.line).toBe(42)
    expect(ref?.endLine).toBeUndefined()
  })

  it('parses path:line:col and ignores column', () => {
    const ref = parsePathLineRef('path/to/file.ts:10:5')
    expect(ref?.path).toBe('path/to/file.ts')
    expect(ref?.line).toBe(10)
    expect(ref?.endLine).toBeUndefined()
  })

  it('rejects bare filename without line (status log false positive)', () => {
    expect(parsePathLineRef('m2_status.c')).toBeNull()
    expect(parsePathLineRef('main.go')).toBeNull()
  })

  it('does not split .ctime into .c file', () => {
    expect(parsePathLineRef('m2_status.ctime')).toBeNull()
    expect(parsePathLineRef('m2_status.ctime:1')).toBeNull()
  })

  it('rejects urls and bare words', () => {
    expect(parsePathLineRef('http://example.com:8080')).toBeNull()
    expect(parsePathLineRef('error:123')).toBeNull()
    expect(parsePathLineRef('README')).toBeNull()
  })
})

describe('toRepoRelativePath', () => {
  it('passes through relative paths', () => {
    expect(toRepoRelativePath('src/a.ts')).toBe('src/a.ts')
    expect(toRepoRelativePath('./src/a.ts')).toBe('src/a.ts')
    expect(toRepoRelativePath('.plan/接入_lcs.md')).toBe('.plan/接入_lcs.md')
  })

	it('strips agent-runtime workspace/repos prefix', () => {
    expect(
      toRepoRelativePath(
        '/var/lib/autoai/.ws-agents/agent-runtime/ecb/projects/1/users/u/workspace/repos/rid1/pkg/a.go',
      ),
    ).toBe('pkg/a.go')
  })

  it('strips agent-runtime repos prefix with userId', () => {
    expect(
      toRepoRelativePath(
        '/var/lib/autoai/.ws-agents/agent-runtime/ecb/projects/6560/users/alice/workspace/repos/rid1/svc/x.go',
        { userId: 'alice' },
      ),
    ).toBe('svc/x.go')
  })

  it('strips worktrees/<sessionId>/ prefix', () => {
    expect(
      toRepoRelativePath(
        '/var/lib/autoai/.ws-agents/agent-runtime/ecb/projects/0/users/u/workspace/worktrees/sid-1/pkg/a.go',
        { userId: 'u' },
      ),
    ).toBe('pkg/a.go')
  })

  it('strips repos/<repoId>/sessions/<sessionId>/ prefix', () => {
    expect(
      toRepoRelativePath(
        '/var/lib/autoai/.ws-agents/agent-runtime/ecb/projects/0/users/u/workspace/repos/rid1/sessions/sid-1/pkg/a.go',
        { userId: 'u' },
      ),
    ).toBe('pkg/a.go')
  })

  it('returns null for unrelated absolute paths', () => {
    expect(toRepoRelativePath('/etc/passwd')).toBeNull()
  })

  it('strips guest workspace root /home/autoai', () => {
    expect(toRepoRelativePath('/home/autoai/src/a.ts')).toBe('src/a.ts')
    expect(toRepoRelativePath('/home/autoai')).toBeNull()
  })

  it('strips session WorkspaceRoot before guest alias', () => {
    expect(
      toRepoRelativePath('/home/dev/src/a.ts', {
        workspaceRoot: '/home/dev',
      }),
    ).toBe('src/a.ts')
    expect(
      toRepoRelativePath('/home/autoai/src/a.ts', {
        workspaceRoot: '/home/dev',
      }),
    ).toBe('src/a.ts')
  })
})

describe('pathFromOperatedTool', () => {
  it('keeps Write/Edit/Delete/CreatePlan and skips Read/Grep', () => {
    expect(pathFromOperatedTool('Read', { file_path: 'src/a.ts' })).toBeNull()
    expect(pathFromOperatedTool('Grep', { path: 'src/a.ts' })).toBeNull()
    expect(
      pathFromOperatedTool('Write', { file_path: '/home/autoai/b.go' }),
    ).toBe('/home/autoai/b.go')
    expect(pathFromOperatedTool('Edit', { file_path: 'c.md' })).toBe('c.md')
    expect(pathFromOperatedTool('Delete', { file_path: 'old.txt' })).toBe(
      'old.txt',
    )
    expect(
      pathFromOperatedTool('CreatePlan', { planFilePath: '.plan/x.md' }),
    ).toBe('.plan/x.md')
  })

})

describe('normalizeOperatedFilePaths / listOperatedOpenPaths', () => {
  it('normalizes server operatedFiles and keeps absolute open paths', () => {
    expect(
      normalizeOperatedFilePaths([
        '/home/autoai/src/a.ts',
        'src/new.ts',
        'src/new.ts',
        '',
        1,
      ]),
    ).toEqual(['/home/autoai/src/a.ts', 'src/new.ts'])
    expect(
      listOperatedOpenPaths(['/home/autoai/src/a.ts', 'src/new.ts']),
    ).toEqual(['/home/autoai/src/a.ts', 'src/new.ts'])
  })
})

describe('buildKnownPathIndex + known linkify', () => {
  it('linkifies known relative path without line', () => {
    const known = buildKnownPathIndex(['src/a.ts'])
    const html = linkifyFileRefsInHtml(
      '<p>see <code>src/a.ts</code> please</p>',
      known,
    )
    expect(html).toContain('class="chat-file-link"')
    expect(html).toContain('data-path="src/a.ts"')
    expect(html).not.toContain('data-line=')
  })

  it('linkifies absolute guest path and opens as absolute', () => {
    const known = buildKnownPathIndex(['/home/autoai/src/a.ts'])
    const html = linkifyFileRefsInHtml(
      '<p><code>/home/autoai/src/a.ts</code></p>',
      known,
    )
    expect(html).toContain('data-path="/home/autoai/src/a.ts"')
  })

  it('linkifies known path with optional line', () => {
    const known = buildKnownPathIndex(['src/a.ts'])
    const html = linkifyFileRefsInHtml('<p>src/a.ts:12</p>', known)
    expect(html).toContain('data-path="src/a.ts"')
    expect(html).toContain('data-line="12"')
  })

  it('does not linkify unoperated bare names', () => {
    const known = buildKnownPathIndex(['src/a.ts'])
    const html = linkifyFileRefsInHtml('<p>main.go and m2_status.c</p>', known)
    expect(html).not.toContain('chat-file-link')
  })

  it('keeps line heuristic for paths not in known set', () => {
    const known = buildKnownPathIndex(['src/a.ts'])
    const html = linkifyFileRefsInHtml('<p>foo/bar.ts:9</p>', known)
    expect(html).toContain('data-path="foo/bar.ts"')
    expect(html).toContain('data-line="9"')
  })
})

describe('looksLikeDirectoryPath', () => {
  it('treats dirs and extension-less paths as directories', () => {
    expect(looksLikeDirectoryPath('src')).toBe(true)
    expect(looksLikeDirectoryPath('src/')).toBe(true)
    expect(looksLikeDirectoryPath('pkg/internal')).toBe(true)
    expect(looksLikeDirectoryPath('.')).toBe(true)
  })

  it('treats files with extensions as files', () => {
    expect(looksLikeDirectoryPath('src/a.go')).toBe(false)
    expect(looksLikeDirectoryPath('csm_pcinfo_service.go')).toBe(false)
    expect(looksLikeDirectoryPath('.plan/接入_lcs.md')).toBe(false)
  })
})

describe('linkifyFileRefsInHtml', () => {
  it('turns code span file refs into pills with data attributes', () => {
    const html = linkifyFileRefsInHtml(
      '<p><code>csm_pcinfo_service.go:1021-1040</code></p>',
    )
    expect(html).toContain('class="chat-file-link"')
    expect(html).toContain('data-path="csm_pcinfo_service.go"')
    expect(html).toContain('data-line="1021"')
    expect(html).toContain('data-end-line="1040"')
    expect(html).toContain('csm_pcinfo_service.go:1021-1040')
  })

  it('skips pre blocks', () => {
    const html = linkifyFileRefsInHtml(
      '<pre><code>csm_pcinfo_service.go:1-2</code></pre>',
    )
    expect(html).not.toContain('chat-file-link')
  })

  it('linkifies plain paragraph text', () => {
    const html = linkifyFileRefsInHtml('<p>see foo/bar.ts:12 for details</p>')
    expect(html).toContain('data-path="foo/bar.ts"')
    expect(html).toContain('data-line="12"')
  })

  it('does not linkify directory-like names without extension', () => {
    const html = linkifyFileRefsInHtml('<p>see <code>src/internal</code></p>')
    expect(html).not.toContain('chat-file-link')
  })

  it('does not linkify bare filenames in status text', () => {
    const html = linkifyFileRefsInHtml(
      '<p>m2_status.c time→mtime 16:10:33 → 17:54:34 (标记 Done)</p>',
    )
    expect(html).not.toContain('chat-file-link')
    expect(html).toContain('m2_status.c')
  })

  it('does not split m2_status.ctime into a .c file link', () => {
    const html = linkifyFileRefsInHtml(
      '<p>m2_status.ctime→mtime 16:10:33 → 17:54:34 (标记 Done)</p>',
    )
    expect(html).not.toContain('chat-file-link')
    expect(html).toContain('m2_status.ctime')
  })
})

describe('buildFileLinkHtml', () => {
  it('escapes path attributes', () => {
    const html = buildFileLinkHtml({
      path: 'a"b.go',
      line: 1,
      raw: 'a"b.go:1',
    })
    expect(html).toContain('data-path="a&quot;b.go"')
  })
})

describe('parseGrepResultLine', () => {
  it('parses rg-style lines', () => {
    expect(parseGrepResultLine('src/a.go:10:hello')).toEqual({
      path: 'src/a.go',
      line: 10,
      rest: 'hello',
    })
  })
})

