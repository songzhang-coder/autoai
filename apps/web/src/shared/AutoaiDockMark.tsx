import { useEffect, useState } from 'react'
import {
  AUTOAI_DOCK_ICON,
  AUTOAI_DOCK_LOOK_GIF,
  AUTOAI_DOCK_LOOK_WEBP,
} from '@/shared/autoaiDockIcon'

type AutoaiDockMarkProps = {
  className?: string
  size?: number
  /** 播用户提供的张望动图；减动效时用静态原图 */
  animate?: boolean
}

/** dock 圆角标：WebP/GIF 张望动图，减动效用静态 PNG。 */
export function AutoaiDockMark({
  className,
  size = 36,
  animate = true,
}: AutoaiDockMarkProps) {
  const [reduceMotion, setReduceMotion] = useState(false)

  useEffect(() => {
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)')
    const sync = () => setReduceMotion(mq.matches)
    sync()
    mq.addEventListener('change', sync)
    return () => mq.removeEventListener('change', sync)
  }, [])

  const cls = 'autoai-dock-mark' + (className ? ' ' + className : '')

  if (!animate || reduceMotion) {
    return (
      <img
        className={cls}
        src={AUTOAI_DOCK_ICON}
        alt=""
        width={size}
        height={size}
        draggable={false}
      />
    )
  }

  return (
    <picture>
      <source srcSet={AUTOAI_DOCK_LOOK_WEBP} type="image/webp" />
      <img
        className={cls}
        src={AUTOAI_DOCK_LOOK_GIF}
        alt=""
        width={size}
        height={size}
        draggable={false}
      />
    </picture>
  )
}
