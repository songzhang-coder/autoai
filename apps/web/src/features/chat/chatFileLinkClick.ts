import { chatRepoFacade } from '@/features/workbench/ChatRepoFacade'
import { emitFromUi } from '@/features/plugin-host/pluginEvents'
import { normalizeOpenUrl } from '@/features/plugin-host/openUrl'
import { openSessionImageLightbox } from './sessionImageLightbox'

/** 会话内图片点开全屏；文件链接 / http(s) 链接点击发对应的打开事件。 */
export function handleChatFileLinkClick(event: {
  target: EventTarget | null
  preventDefault: () => void
  stopPropagation: () => void
}): void {
  const target = event.target
  if (!(target instanceof Element)) return

  const image = target instanceof HTMLImageElement ? target : target.closest('img')
  const src = image instanceof HTMLImageElement ? (image.currentSrc || image.src || '').trim() : ''
  if (src) {
    event.preventDefault()
    event.stopPropagation()
    openSessionImageLightbox(src, image instanceof HTMLImageElement ? image.alt : '')
    return
  }

  const fileLink = target.closest('a.chat-file-link')
  if (fileLink) {
    const path = fileLink.getAttribute('data-path') || ''
    if (!path) return
    event.preventDefault()
    event.stopPropagation()
    const lineRaw = fileLink.getAttribute('data-line')
    const line = lineRaw ? Number(lineRaw) : undefined
    void chatRepoFacade.openFileAt(
      path,
      line != null && Number.isFinite(line) && line > 0 ? line : undefined,
    )
    return
  }

  const anchor = target.closest('a.chat-url-link, a.chat-command-arg-link, a[href]')
  if (!anchor) return
  const href = normalizeOpenUrl(
    anchor.getAttribute('href') || anchor.textContent || '',
  )
  if (!href) return
  event.preventDefault()
  event.stopPropagation()
  emitFromUi('url.open', { url: href })
}
