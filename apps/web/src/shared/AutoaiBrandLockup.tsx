import { AutoaiDockMark } from '@/shared/AutoaiDockMark'
import { PRODUCT_NAME } from '@/shared/productName'

type AutoaiBrandLockupProps = {
  className?: string
  /** 侧栏顶栏用 md；登录等大场景用 lg */
  size?: 'md' | 'lg'
}

/**
 * 横向品牌 lockup：圆角标与字标同视觉重量。
 * 标上机器人会四处张望；折叠侧栏仍用单独圆角标。
 */
export function AutoaiBrandLockup({ className, size = 'md' }: AutoaiBrandLockupProps) {
  const mark = size === 'lg' ? 36 : 28
  return (
    <span
      className={
        'autoai-brand-lockup' +
        (size === 'lg' ? ' is-lg' : '') +
        (className ? ' ' + className : '')
      }
      aria-label={PRODUCT_NAME}
    >
      <AutoaiDockMark className="autoai-brand-lockup-mark" size={mark} />
      <span className="autoai-brand-lockup-word">{PRODUCT_NAME}</span>
    </span>
  )
}
