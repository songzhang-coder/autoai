import { memo, useEffect, useRef } from 'react'

type HostColumnResizerProps = {
  /**
   * prev：调整手柄左侧列（向右拖变宽，用于侧栏）；
   * next：调整手柄右侧列（向左拖变宽，用于插件列）。
   */
  target: 'prev' | 'next'
  minWidth: number
  /** 软上限；与 getMaxWidth(container) 取更小者。 */
  maxWidth: number
  defaultWidth: number
  /** 根据父容器当前宽度计算动态上限（已扣其它列最小占用）。 */
  getMaxWidth: (containerWidth: number) => number
  onWidthChange?: (width: number) => void
  ariaLabel: string
}

/**
 * 把目标宽度夹到 [min, min(max, getMaxWidth(container))]，并对齐到整数像素。
 */
function clampTargetWidth(
  width: number,
  containerWidth: number,
  minWidth: number,
  maxWidth: number,
  getMaxWidth: (containerWidth: number) => number,
): number {
  const upper = Math.min(maxWidth, getMaxWidth(containerWidth))
  const floor = Math.min(minWidth, upper)
  return Math.min(upper, Math.max(floor, Math.round(width)))
}

/**
 * 三段式横向分隔条（参考 Codex ResizeHandle）：
 * pointer capture 拖拽、双击恢复默认宽、宽命中区。
 * 拖拽目标为相邻列；结束时回调父组件持久化。
 */
export const HostColumnResizer = memo(function HostColumnResizer({
  target,
  minWidth,
  maxWidth,
  defaultWidth,
  getMaxWidth,
  onWidthChange,
  ariaLabel,
}: HostColumnResizerProps) {
  const handleRef = useRef<HTMLDivElement>(null)
  const getMaxWidthRef = useRef(getMaxWidth)
  getMaxWidthRef.current = getMaxWidth
  const onWidthChangeRef = useRef(onWidthChange)
  onWidthChangeRef.current = onWidthChange

  useEffect(() => {
    const handle = handleRef.current
    if (!handle) return
    const column =
      (target === 'prev'
        ? handle.previousElementSibling
        : handle.nextElementSibling) as HTMLElement | null
    if (!column) return
    const parent = handle.parentElement
    if (!parent) return
    const shell = handle.closest('.autoai-host-shell') as HTMLElement | null

    let startX = 0
    let startWidth = 0
    let didMove = false

    const readContainerWidth = () => parent.getBoundingClientRect().width

    const applyWidth = (raw: number) => {
      const next = clampTargetWidth(
        raw,
        readContainerWidth(),
        minWidth,
        maxWidth,
        getMaxWidthRef.current,
      )
      column.style.width = next + 'px'
      return next
    }

    const onPointerMove = (e: PointerEvent) => {
      const delta = e.clientX - startX
      if (delta !== 0) didMove = true
      const raw = target === 'prev' ? startWidth + delta : startWidth - delta
      applyWidth(raw)
    }

    const endDrag = (e: PointerEvent) => {
      handle.releasePointerCapture(e.pointerId)
      handle.classList.remove('is-dragging')
      shell?.classList.remove('is-column-resizing')
      parent.classList.remove('is-column-resizing')
      document.body.style.removeProperty('cursor')
      document.body.style.removeProperty('user-select')
      handle.removeEventListener('pointermove', onPointerMove)
      handle.removeEventListener('pointerup', endDrag)
      handle.removeEventListener('pointercancel', endDrag)
      if (!didMove) return
      const finalWidth = applyWidth(column.getBoundingClientRect().width)
      onWidthChangeRef.current?.(finalWidth)
    }

    const onPointerDown = (e: PointerEvent) => {
      if (e.button !== 0) return
      e.preventDefault()
      didMove = false
      startX = e.clientX
      startWidth = column.getBoundingClientRect().width
      handle.setPointerCapture(e.pointerId)
      handle.classList.add('is-dragging')
      shell?.classList.add('is-column-resizing')
      parent.classList.add('is-column-resizing')
      document.body.style.cursor = 'col-resize'
      document.body.style.userSelect = 'none'
      handle.addEventListener('pointermove', onPointerMove)
      handle.addEventListener('pointerup', endDrag)
      handle.addEventListener('pointercancel', endDrag)
    }

    /** 双击分隔条：恢复该列默认宽度并持久化（Codex 同款）。 */
    const onDoubleClick = (e: MouseEvent) => {
      e.preventDefault()
      const next = applyWidth(defaultWidth)
      onWidthChangeRef.current?.(next)
    }

    handle.addEventListener('pointerdown', onPointerDown)
    handle.addEventListener('dblclick', onDoubleClick)
    return () => {
      handle.removeEventListener('pointerdown', onPointerDown)
      handle.removeEventListener('dblclick', onDoubleClick)
    }
  }, [target, minWidth, maxWidth, defaultWidth])

  return (
    <div
      ref={handleRef}
      className="host-resizer"
      role="separator"
      aria-orientation="vertical"
      aria-label={ariaLabel}
      title="拖拽调整宽度，双击恢复默认"
    />
  )
})
