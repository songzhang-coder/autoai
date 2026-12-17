/**
 * 会话内文件引用：解析 `file.ext:line`、已知操作路径链接化、路径相对化（纯函数，便于单测）。
 */

type PathLineRef = {
  path: string
  /** 起始行；已知操作路径可不带行号 */
  line?: number
  endLine?: number
  /** 原始匹配文本 */
  raw: string
}

const SOURCE_EXT =
  'go|ts|tsx|js|jsx|mjs|cjs|py|java|kt|rs|c|cc|cpp|h|hpp|cs|rb|php|swift|m|mm|vue|svelte|json|yaml|yml|toml|md|css|scss|less|html|xml|sql|sh|bash|zsh|proto|gradle|cmake|txt|wasm|ipynb'

/**
 * 仅匹配带行号的引用：path:line / path:start-end / path:line:col。
 * 扩展名后必须非标识符字符，避免把 `m2_status.ctime` 拆成 `m2_status.c`。
 */
const FILE_REF_RE = new RegExp(
  String.raw`(?:[A-Za-z0-9_.@+-]+/)*[A-Za-z0-9_.@+-]+\.(?:${SOURCE_EXT})(?![A-Za-z0-9_]):\d+(?:-\d+)?(?::\d+)?`,
  'g',
)

const FILE_REF_EXACT = new RegExp(
  String.raw`^((?:[A-Za-z0-9_.@+-]+/)*[A-Za-z0-9_.@+-]+\.(?:${SOURCE_EXT}))(?![A-Za-z0-9_]):(\d+)(?:-(\d+))?(?::(\d+))?$`,
)

/** 云桌容器内工作区根；仅作旧路径解码，新绝对路径以会话 WorkspaceRoot 为准。 */
const GUEST_WORKSPACE_ROOT = '/home/autoai'

/** 变更类工具短名（服务端 ACP 归一）；pathFromOperatedTool 单测与兼容读取用。 */
const OPERATED_FILE_TOOL_NAMES = new Set(['Write', 'Edit', 'Delete'])
const CREATE_PLAN_NAMES = new Set(['CreatePlan', 'Create Plan'])

/** 模型操作过的路径索引：按长度降序匹配，打开用归一相对路径。 */
export type KnownPathIndex = {
  matchers: string[]
  openByMatcher: Map<string, string>
}

export function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

/** 解析单条「文件:行号」引用；裸文件名或无法识别时返回 null。 */
export function parsePathLineRef(text: string): PathLineRef | null {
  const raw = String(text || '').trim()
  if (!raw) return null
  const m = raw.match(FILE_REF_EXACT)
  if (!m) return null
  const path = m[1]
  const line = Number(m[2])
  const endLine = m[3] ? Number(m[3]) : undefined
  if (!Number.isFinite(line) || line < 1) return null
  if (endLine != null && (!Number.isFinite(endLine) || endLine < 1)) return null
  return {
    path,
    line,
    endLine,
    raw,
  }
}

type ToRepoRelativeOptions = {
  userId?: string
  /** 会话绑定终端的 WorkspaceRoot；有则优先剥该根。 */
  workspaceRoot?: string
}

/**
 * 将工具/会话中的路径尽量收成 repo 相对路径。
 * 已是相对路径则原样返回；无法剥离的绝对路径返回 null。
 */
export function toRepoRelativePath(
  raw: string,
  opts?: ToRepoRelativeOptions,
): string | null {
  let p = String(raw || '')
    .trim()
    .replace(/\\/g, '/')
  if (!p) return null
  p = p.replace(/^\.\//, '')
  if (!p.startsWith('/')) return p

  const sessionLoose = p.match(
    /\/workspace\/repos\/[^/]+\/sessions\/[^/]+\/(.+)$/,
  )
  if (sessionLoose?.[1]) return sessionLoose[1]
  const mainLoose = p.match(/\/workspace\/repos\/[^/]+\/(.+)$/)
  if (mainLoose?.[1]) return mainLoose[1]
  const wtLoose = p.match(/\/workspace\/worktrees\/[^/]+\/(.+)$/)
  if (wtLoose?.[1]) return wtLoose[1]

  for (const root of [opts?.workspaceRoot, GUEST_WORKSPACE_ROOT]) {
    if (!root) continue
    const r = String(root).trim().replace(/\\/g, '/').replace(/\/+$/, '')
    if (!r) continue
    if (p === r) return null
    if (p.startsWith(r + '/')) {
      const rest = p.slice(r.length + 1)
      return rest || null
    }
  }

  return null
}

/**
 * 启发式判断路径是否像目录（不可点击打开）。
 * 以 `/` 结尾、无扩展名 basename、`.` / `..` 视为目录。
 */
export function looksLikeDirectoryPath(path: string): boolean {
  const raw = String(path || '')
    .trim()
    .replace(/\\/g, '/')
  if (!raw || raw === '.' || raw === './') return true
  if (raw.endsWith('/')) return true
  const base = raw.split('/').filter(Boolean).pop() || ''
  if (!base || base === '.' || base === '..') return true
  // 无扩展名视为目录（Glob/Grep 的 path 多为目录）
  if (!/\.[A-Za-z0-9]+$/.test(base)) return true
  return false
}

function asNonEmptyString(value: unknown): string {
  return typeof value === 'string' && value.trim() ? value.trim() : ''
}

function filePathFromInput(input: Record<string, unknown>): string {
  return asNonEmptyString(input.file_path) || asNonEmptyString(input.path)
}

/**
 * 从单个 tool_use 抽出变更类路径（Write / Edit / Delete / CreatePlan）。
 * 正文链化用；不含 Read / Grep。
 */
export function pathFromOperatedTool(
  name: string,
  input: Record<string, unknown> | null | undefined,
): string | null {
  if (!input) return null
  const toolName = String(name || '')
  if (OPERATED_FILE_TOOL_NAMES.has(toolName)) {
    const p = filePathFromInput(input)
    return p || null
  }
  if (CREATE_PLAN_NAMES.has(toolName)) {
    const p = asNonEmptyString(input.planFilePath)
    return p || null
  }
  return null
}

/** 由操作路径原文构建匹配索引（含相对/绝对变体与唯一 basename）。 */
export function buildKnownPathIndex(rawPaths: string[]): KnownPathIndex {
  const openByMatcher = new Map<string, string>()
  const basenameOwner = new Map<string, string | null>()

  for (let i = 0; i < rawPaths.length; i++) {
    const cleaned = String(rawPaths[i] || '')
      .trim()
      .replace(/\\/g, '/')
      .replace(/^\.\//, '')
    if (!cleaned) continue
    const rel = toRepoRelativePath(cleaned)
    // 绝对路径原样打开（由 file.open / workspace API 解析）；相对路径用仓库相对写法。
    const abs = cleaned.startsWith('/') || /^[A-Za-z]:\//.test(cleaned)
    const openPath = abs ? cleaned : rel || cleaned
    openByMatcher.set(cleaned, openPath)
    if (rel && rel !== cleaned) openByMatcher.set(rel, openPath)

    const base = cleaned.split('/').filter(Boolean).pop() || ''
    if (!base) continue
    if (!basenameOwner.has(base)) basenameOwner.set(base, openPath)
    else if (basenameOwner.get(base) !== openPath) basenameOwner.set(base, null)
  }

  for (const [base, openPath] of basenameOwner) {
    if (openPath && !openByMatcher.has(base)) openByMatcher.set(base, openPath)
  }

  const matchers = Array.from(openByMatcher.keys()).sort(
    (a, b) => b.length - a.length,
  )
  return { matchers, openByMatcher }
}

/** 生成可点击文件 pill HTML。 */
export function buildFileLinkHtml(ref: PathLineRef): string {
  const attrs = [
    'class="chat-file-link"',
    'href="#"',
    `data-path="${escapeHtml(ref.path)}"`,
  ]
  if (ref.line != null && Number.isFinite(ref.line) && ref.line > 0) {
    attrs.push(`data-line="${ref.line}"`)
  }
  if (ref.endLine != null) attrs.push(`data-end-line="${ref.endLine}"`)
  return `<a ${attrs.join(' ')}>${escapeHtml(ref.raw)}</a>`
}

type TextHit = { start: number; end: number; html: string }

/** 在纯文本中把已知路径与带行号引用替换为 pill 链接。 */
function linkifyFileRefsInText(text: string, known?: KnownPathIndex): string {
  if (!text) return ''
  const hits: TextHit[] = []

  if (known && known.matchers.length) {
    const alt = known.matchers.map(escapeRegExp).join('|')
    const knownRe = new RegExp(
      String.raw`(?<![A-Za-z0-9_.@+/-])(${alt})(?::(\d+)(?:-(\d+))?(?::\d+)?)?(?![A-Za-z0-9_.@+/-])`,
      'g',
    )
    let m: RegExpExecArray | null
    while ((m = knownRe.exec(text))) {
      const matchedPath = m[1]
      const openPath = known.openByMatcher.get(matchedPath) || matchedPath
      const line = m[2] ? Number(m[2]) : undefined
      const endLine = m[3] ? Number(m[3]) : undefined
      if (line != null && (!Number.isFinite(line) || line < 1)) continue
      if (endLine != null && (!Number.isFinite(endLine) || endLine < 1)) continue
      hits.push({
        start: m.index,
        end: m.index + m[0].length,
        html: buildFileLinkHtml({
          path: openPath,
          line:
            line != null && Number.isFinite(line) && line > 0 ? line : undefined,
          endLine,
          raw: m[0],
        }),
      })
    }
  }

  FILE_REF_RE.lastIndex = 0
  let refMatch: RegExpExecArray | null
  while ((refMatch = FILE_REF_RE.exec(text))) {
    const ref = parsePathLineRef(refMatch[0])
    if (!ref) continue
    hits.push({
      start: refMatch.index,
      end: refMatch.index + refMatch[0].length,
      html: buildFileLinkHtml(ref),
    })
  }

  if (!hits.length) return escapeHtml(text)

  hits.sort(
    (a, b) => a.start - b.start || b.end - b.start - (a.end - a.start),
  )
  let out = ''
  let last = 0
  for (let i = 0; i < hits.length; i++) {
    const hit = hits[i]
    if (hit.start < last) continue
    if (hit.start > last) out += escapeHtml(text.slice(last, hit.start))
    out += hit.html
    last = hit.end
  }
  if (last < text.length) out += escapeHtml(text.slice(last))
  return out
}

/**
 * 对 marked 产出的 HTML 做文件引用链接化。
 * 跳过 `<pre>` / 已有 `<a>`；处理 `<code>` 与普通文本节点。
 * known 为模型操作过的路径时，无行号也可链。
 */
export function linkifyFileRefsInHtml(
  html: string,
  known?: KnownPathIndex,
): string {
  if (!html) return ''
  const parts = html.split(/(<pre[\s\S]*?<\/pre>|<a\b[\s\S]*?<\/a>)/gi)
  return parts
    .map((part, index) => {
      if (index % 2 === 1) return part
      return linkifyHtmlFragment(part, known)
    })
    .join('')
}

function tryExactKnownRef(
  decoded: string,
  known?: KnownPathIndex,
): PathLineRef | null {
  if (!known || !known.matchers.length) return null
  const trimmed = decoded.trim()
  const m = trimmed.match(/^(.+?)(?::(\d+)(?:-(\d+))?(?::\d+)?)?$/)
  if (!m) return null
  const pathPart = m[1]
  if (!known.openByMatcher.has(pathPart)) return null
  const line = m[2] ? Number(m[2]) : undefined
  const endLine = m[3] ? Number(m[3]) : undefined
  if (line != null && (!Number.isFinite(line) || line < 1)) return null
  if (endLine != null && (!Number.isFinite(endLine) || endLine < 1)) return null
  return {
    path: known.openByMatcher.get(pathPart) || pathPart,
    line: line != null && line > 0 ? line : undefined,
    endLine,
    raw: trimmed,
  }
}

function linkifyHtmlFragment(fragment: string, known?: KnownPathIndex): string {
  // 整段 <code>…</code>：若全文是文件引用则替换为 pill；否则链接化内部文本
  let out = fragment.replace(
    /<code(\b[^>]*)>([^<]*)<\/code>/gi,
    (_m, attrs: string, content: string) => {
      const decoded = decodeBasicEntities(content)
      const exactKnown = tryExactKnownRef(decoded, known)
      if (exactKnown && exactKnown.raw === decoded.trim()) {
        return buildFileLinkHtml(exactKnown)
      }
      const exact = parsePathLineRef(decoded)
      if (exact && exact.raw === decoded.trim()) {
        return buildFileLinkHtml({ ...exact, raw: decoded.trim() })
      }
      const linked = linkifyFileRefsInText(decoded, known)
      if (linked === escapeHtml(decoded)) {
        return `<code${attrs}>${content}</code>`
      }
      return `<code${attrs}>${linked}</code>`
    },
  )

  // 剩余文本节点（不在标签内）
  out = out.replace(
    /(^|>)([^<]+)(<|$)/g,
    (_m, before: string, text: string, after: string) => {
      const decoded = decodeBasicEntities(text)
      const linked = linkifyFileRefsInText(decoded, known)
      if (linked === escapeHtml(decoded)) return before + text + after
      return before + linked + after
    },
  )
  return out
}

function decodeBasicEntities(value: string): string {
  return value
    .replace(/&quot;/g, '"')
    .replace(/&gt;/g, '>')
    .replace(/&lt;/g, '<')
    .replace(/&amp;/g, '&')
}

/** Grep 风格单行：path:line:… 或 path:line */
export function parseGrepResultLine(
  line: string,
): { path: string; line: number; rest: string } | null {
  const m = String(line || '').match(/^(.+?):(\d+)(?::(.*))?$/)
  if (!m) return null
  const path = m[1]
  const lineNo = Number(m[2])
  if (!path || !Number.isFinite(lineNo) || lineNo < 1) return null
  // 要求路径像文件（含扩展名或含 /）
  if (!/\.[A-Za-z0-9]+$/.test(path) && !path.includes('/')) return null
  return { path, line: lineNo, rest: m[3] ?? '' }
}
