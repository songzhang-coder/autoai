import { describe, expect, it } from 'bun:test'
import { linkifyUrlsInHtml, linkifyUrlsInText } from './chatUrlLink'

describe('chatUrlLink', () => {
  it('linkifies bare urls in text', () => {
    const html = linkifyUrlsInText('见 http://192.0.2.1:36600，核对')
    expect(html).toContain('class="chat-url-link"')
    expect(html).toContain('href="http://192.0.2.1:36600/"')
    expect(html).toContain('，核对')
  })

  it('repairs marked autolinks that swallowed CJK', () => {
    const markedHtml =
      '<p>测环前端在 <a href="http://192.0.2.1:36600%EF%BC%8C%E6%88%91%E7%94%A8%E6%B5%8F%E8%A7%88%E5%99%A8%E6%89%93%E5%BC%80%E8%A1%8C%E4%B8%BA%E6%97%A5%E5%BF%97%E9%A1%B5%E6%A0%B8%E5%AF%B9%E3%80%82">http://192.0.2.1:36600，我用浏览器打开行为日志页核对。</a></p>\n'
    const html = linkifyUrlsInHtml(markedHtml)
    expect(html).toContain('class="chat-url-link"')
    expect(html).toContain('href="http://192.0.2.1:36600/"')
    expect(html).toContain('我用浏览器打开行为日志页核对')
    expect(html).not.toMatch(/href="[^"]*%EF%BC%8C/)
  })
})
