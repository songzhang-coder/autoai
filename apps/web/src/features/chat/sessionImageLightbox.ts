/** 会话里的图：铺满视口，再点或按 Esc 关闭。滚轮在 1–5 倍之间缩放。 */

const OPEN_CLASS = 'session-image-lightbox'

let closeOpen: (() => void) | null = null

export function openSessionImageLightbox(src: string, alt: string): void {
  const href = src.trim()
  if (!href || typeof document === 'undefined') return
  closeOpen?.()

  const root = document.createElement('div')
  root.className = OPEN_CLASS
  root.setAttribute('role', 'dialog')
  root.setAttribute('aria-modal', 'true')
  const label = alt.trim() || '图片'
  root.setAttribute('aria-label', label)
  root.tabIndex = -1

  const img = document.createElement('img')
  img.src = href
  img.alt = label
  root.appendChild(img)

  const prevOverflow = document.body.style.overflow
  document.body.style.overflow = 'hidden'

  let scale = 1
  const onWheel = (event: WheelEvent) => {
    event.preventDefault()
    const next = scale * (event.deltaY < 0 ? 1.12 : 1 / 1.12)
    scale = Math.min(5, Math.max(1, next))
    img.style.transform = scale === 1 ? '' : `scale(${scale})`
  }
  const close = () => {
    if (closeOpen !== close) return
    closeOpen = null
    document.body.style.overflow = prevOverflow
    document.removeEventListener('keydown', onKey)
    root.removeEventListener('wheel', onWheel)
    root.remove()
  }
  const onKey = (event: KeyboardEvent) => {
    if (event.key !== 'Escape') return
    event.preventDefault()
    close()
  }

  closeOpen = close
  root.addEventListener('click', close)
  root.addEventListener('wheel', onWheel, { passive: false })
  document.addEventListener('keydown', onKey)
  document.body.appendChild(root)
  root.focus()
}
