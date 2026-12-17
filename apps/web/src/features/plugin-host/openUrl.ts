/** http(s) 链接的提取与规范化，供 url.open@1 与聊天链接使用。 */

function decodeMaybe(raw: string): string {
  try {
    return decodeURIComponent(raw)
  } catch {
    return raw
  }
}

/**
 * 从文本中截取第一个合法 http(s) URL。
 * 在空白、中文标点、全角符号处截断，避免 marked 把「，」等吞进链接。
 */
export function extractHttpUrl(raw: string): string {
  const text = decodeMaybe(String(raw || '').trim())
  if (!text) return ''
  const m = text.match(
    /https?:\/\/[^\s<>"'，。；！？、：""''（）【】《》「」『』\u3000-\u303f\uff00-\uffef]+/i,
  )
  if (!m) return ''
  return m[0].replace(/[.,;:!?)]+}*"']+$/g, '')
}

/** 规范化 http(s) URL；非法则返回空串。 */
export function normalizeOpenUrl(raw: string): string {
  const extracted = extractHttpUrl(raw)
  if (!extracted) return ''
  try {
    const u = new URL(extracted)
    if (u.protocol !== 'http:' && u.protocol !== 'https:') return ''
    return u.toString()
  } catch {
    return ''
  }
}
