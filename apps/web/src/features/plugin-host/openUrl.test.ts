import { describe, expect, it } from 'bun:test'
import { extractHttpUrl, normalizeOpenUrl } from './openUrl'

describe('openUrl', () => {
  it('keeps http(s) urls', () => {
    expect(normalizeOpenUrl('https://example.com/a?x=1')).toBe('https://example.com/a?x=1')
    expect(normalizeOpenUrl('http://localhost:8080/')).toBe('http://localhost:8080/')
  })

  it('cuts off CJK punctuation swallowed by marked', () => {
    expect(extractHttpUrl('http://192.0.2.1:36600，我用浏览器打开')).toBe(
      'http://192.0.2.1:36600',
    )
    expect(
      normalizeOpenUrl(
        'http://192.0.2.1:36600%EF%BC%8C%E6%88%91%E7%94%A8%E6%B5%8F%E8%A7%88%E5%99%A8',
      ),
    ).toBe('http://192.0.2.1:36600/')
  })

  it('rejects non-http schemes and junk', () => {
    expect(normalizeOpenUrl('javascript:alert(1)')).toBe('')
    expect(normalizeOpenUrl('file:///tmp/x')).toBe('')
    expect(normalizeOpenUrl('not a url')).toBe('')
    expect(normalizeOpenUrl('')).toBe('')
  })
})
