/**
 * 会话正文 URL 链接化：修正 marked 吞中文标点，并把裸 URL 变成可点链接。
 */
import { extractHttpUrl, normalizeOpenUrl } from '@/features/plugin-host/openUrl'

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

const BARE_URL_RE =
  /https?:\/\/[^\s<>"'，。；！？、：""''（）【】《》「」『』\u3000-\u303f\uff00-\uffef]+/gi

function trimUrlTail(url: string): string {
  return String(url || '').replace(/[.,;:!?)]+}*"']+$/g, '')
}

/** 生成可点击 URL HTML。 */
function buildUrlLinkHtml(url: string, label?: string): string {
  const href = normalizeOpenUrl(url)
  if (!href) return escapeHtml(label || url)
  const text = label != null && label !== '' ? label : href
  return (
    '<a class="chat-url-link" href="' +
    escapeHtml(href) +
    '">' +
    escapeHtml(text) +
    '</a>'
  )
}

/** 纯文本中的裸 URL → chat-url-link。 */
export function linkifyUrlsInText(text: string): string {
  if (!text) return ''
  BARE_URL_RE.lastIndex = 0
  let out = ''
  let last = 0
  let match: RegExpExecArray | null
  while ((match = BARE_URL_RE.exec(text))) {
    const raw = trimUrlTail(match[0])
    const href = normalizeOpenUrl(raw)
    if (!href) continue
    if (match.index > last) out += escapeHtml(text.slice(last, match.index))
    out += buildUrlLinkHtml(href)
    last = match.index + match[0].length
  }
  if (last === 0) return escapeHtml(text)
  if (last < text.length) out += escapeHtml(text.slice(last))
  return out
}

/**
 * 对 marked HTML：修好错误 autolink，并把正文裸 URL 链上。
 * 跳过 `<pre>`；已有 `<a>` 按 href 重写为 chat-url-link。
 */
export function linkifyUrlsInHtml(html: string): string {
  if (!html) return ''
  const parts = html.split(/(<pre[\s\S]*?<\/pre>)/gi)
  return parts
    .map((part, index) => {
      if (index % 2 === 1) return part
      return linkifyHtmlFragment(part)
    })
    .join('')
}

function rewriteAnchor(attrs: string, inner: string): string {
  const hrefMatch = String(attrs).match(
    /\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))/i,
  )
  const hrefRaw = hrefMatch ? hrefMatch[1] || hrefMatch[2] || hrefMatch[3] || '' : ''
  const decodedHref = decodeBasicEntities(hrefRaw)
  const plain = decodeBasicEntities(stripTags(inner)).trim()
  const fromHref = extractHttpUrl(decodedHref)
  const fromText = extractHttpUrl(plain)
  const href = normalizeOpenUrl(fromHref || fromText)
  if (!href) return `<a${attrs}>${inner}</a>`
  if (!/^https?:\/\//i.test(decodedHref) && !fromText) {
    return `<a${attrs}>${inner}</a>`
  }
  // 裸 URL autolink（含吞进中文）：只链 URL，尾巴留在外面
  if (fromText && plain.startsWith(fromText)) {
    return buildUrlLinkHtml(href) + escapeHtml(plain.slice(fromText.length))
  }
  return buildUrlLinkHtml(href, plain || href)
}

function linkifyHtmlFragment(fragment: string): string {
  const rewritten = fragment.replace(
    /<a\b([^>]*)>([\s\S]*?)<\/a>/gi,
    (_m, attrs: string, inner: string) => rewriteAnchor(attrs, inner),
  )
  const parts = rewritten.split(/(<a\b[\s\S]*?<\/a>)/gi)
  return parts
    .map((part, index) => {
      if (index % 2 === 1) return part
      return part.replace(
        /(^|>)([^<]+)(<|$)/g,
        (_m, before: string, text: string, after: string) => {
          BARE_URL_RE.lastIndex = 0
          if (!BARE_URL_RE.test(text)) {
            BARE_URL_RE.lastIndex = 0
            return before + text + after
          }
          BARE_URL_RE.lastIndex = 0
          return before + linkifyUrlsInText(decodeBasicEntities(text)) + after
        },
      )
    })
    .join('')
}

function stripTags(value: string): string {
  return String(value || '').replace(/<[^>]+>/g, '')
}

function decodeBasicEntities(value: string): string {
  return value
    .replace(/&quot;/g, '"')
    .replace(/&gt;/g, '>')
    .replace(/&lt;/g, '<')
    .replace(/&amp;/g, '&')
}
