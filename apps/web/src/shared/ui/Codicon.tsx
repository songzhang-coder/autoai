import type { CSSProperties } from 'react'

/** Ink Mono 图标尺寸：行内密集 / 壳层默认 / 空态大图 */
export const DS_ICON_SM = 14
export const DS_ICON_MD = 16
type CodiconProps = {
  /** @vscode/codicons 图标名（不含 `codicon-` 前缀） */
  name: string
  className?: string
  /** 字号像素；默认 16（壳层 chrome） */
  size?: number
  /** 旋转动画（loading / sync） */
  spin?: boolean
  style?: CSSProperties
}

/**
 * Cursor / VS Code 官方图标字体封装。
 * 全站装饰性图标统一走此组件，避免手绘 SVG 风格漂移。
 */
export function Codicon({
  name,
  className,
  size = DS_ICON_MD,
  spin = false,
  style,
}: CodiconProps) {
  const icon = String(name || '').trim()
  const cls = [
    'codicon',
    icon ? 'codicon-' + icon : '',
    spin ? 'codicon-modifier-spin' : '',
    className || '',
  ]
    .filter(Boolean)
    .join(' ')
  const mergedStyle: CSSProperties = {
    fontSize: size,
    width: size,
    height: size,
    lineHeight: 1,
    ...style,
  }
  return <span className={cls} style={mergedStyle} aria-hidden="true" />
}
