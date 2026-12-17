import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { createPortal } from 'react-dom'

type TooltipPlacement = 'top' | 'bottom' | 'left' | 'right'

type TooltipProps = {
  content: ReactNode
  children: ReactNode
  /** 首选方向；贴边时自动翻到能完整显示的一侧 */
  placement?: TooltipPlacement
  className?: string
  /** 挂到气泡节点上的额外 class（如唤醒详情加宽） */
  bubbleClassName?: string
}

const GAP = 6
const PAD = 8

function clamp(n: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, n))
}

function place(
  trigger: DOMRect,
  bubble: DOMRect,
  preferred: TooltipPlacement,
): { top: number; left: number } {
  const vw = window.innerWidth
  const vh = window.innerHeight
  const order: TooltipPlacement[] =
    preferred === 'top'
      ? ['top', 'bottom', 'left', 'right']
      : preferred === 'bottom'
        ? ['bottom', 'top', 'left', 'right']
        : preferred === 'left'
          ? ['left', 'right', 'top', 'bottom']
          : ['right', 'left', 'top', 'bottom']

  const coords = (p: TooltipPlacement) => {
    if (p === 'top') {
      return {
        top: trigger.top - bubble.height - GAP,
        left: trigger.left + trigger.width / 2 - bubble.width / 2,
      }
    }
    if (p === 'bottom') {
      return {
        top: trigger.bottom + GAP,
        left: trigger.left + trigger.width / 2 - bubble.width / 2,
      }
    }
    if (p === 'left') {
      return {
        top: trigger.top + trigger.height / 2 - bubble.height / 2,
        left: trigger.left - bubble.width - GAP,
      }
    }
    return {
      top: trigger.top + trigger.height / 2 - bubble.height / 2,
      left: trigger.right + GAP,
    }
  }

  for (const p of order) {
    const next = coords(p)
    if (
      next.top >= PAD &&
      next.left >= PAD &&
      next.top + bubble.height <= vh - PAD &&
      next.left + bubble.width <= vw - PAD
    ) {
      return next
    }
  }

  const fallback = coords(preferred)
  return {
    top: clamp(fallback.top, PAD, Math.max(PAD, vh - bubble.height - PAD)),
    left: clamp(fallback.left, PAD, Math.max(PAD, vw - bubble.width - PAD)),
  }
}

/**
 * 轻量 Tooltip：悬停或键盘焦点（:focus-visible）显示。
 * 气泡挂到 body 并按视口翻边，避免被父级 overflow 裁成一半。
 */
export function Tooltip({
  content,
  children,
  placement = 'top',
  className,
  bubbleClassName,
}: TooltipProps) {
  const wrapRef = useRef<HTMLSpanElement | null>(null)
  const bubbleRef = useRef<HTMLSpanElement | null>(null)
  const [open, setOpen] = useState(false)
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null)
  const text =
    typeof content === 'string' || typeof content === 'number'
      ? String(content)
      : undefined

  useLayoutEffect(() => {
    if (!open) {
      setPos(null)
      return
    }
    const trigger = wrapRef.current?.getBoundingClientRect()
    const bubble = bubbleRef.current?.getBoundingClientRect()
    if (!trigger || !bubble || !bubble.width || !bubble.height) return
    setPos(place(trigger, bubble, placement))
  }, [open, placement, content])

  useEffect(() => {
    if (!open) return
    const hide = () => setOpen(false)
    window.addEventListener('scroll', hide, true)
    window.addEventListener('resize', hide)
    // 触发器被父级 display:none / 移出视口时 mouseleave 常丢，气泡会粘在 body 上。
    const node = wrapRef.current
    let io: IntersectionObserver | undefined
    if (node && typeof IntersectionObserver !== 'undefined') {
      io = new IntersectionObserver(
        (entries) => {
          if (entries.some((e) => e.intersectionRatio <= 0)) hide()
        },
        { threshold: 0 },
      )
      io.observe(node)
    }
    return () => {
      window.removeEventListener('scroll', hide, true)
      window.removeEventListener('resize', hide)
      io?.disconnect()
    }
  }, [open])

  return (
    <span
      ref={wrapRef}
      className={['ds-tooltip', className || ''].filter(Boolean).join(' ')}
      onMouseEnter={() => setOpen(true)}
      onMouseLeave={() => setOpen(false)}
      onPointerDown={() => setOpen(false)}
      onFocus={(e) => {
        if ((e.target as HTMLElement).matches(':focus-visible')) setOpen(true)
      }}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node)) setOpen(false)
      }}
    >
      {children}
      {open && typeof document !== 'undefined'
        ? createPortal(
            <span
              ref={bubbleRef}
              className={
                [
                  'ds-tooltip-bubble is-fixed',
                  pos ? 'is-open' : '',
                  bubbleClassName || '',
                ]
                  .filter(Boolean)
                  .join(' ')
              }
              role="tooltip"
              style={
                pos
                  ? { top: pos.top, left: pos.left }
                  : { top: 0, left: 0, visibility: 'hidden' }
              }
            >
              {text == null ? content : text}
            </span>,
            document.body,
          )
        : null}
    </span>
  )
}
