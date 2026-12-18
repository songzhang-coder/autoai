import { useCallback, useState } from 'react'
import { readDismissFlag, writeDismissFlag } from './hostDismissFlags'

/**
 * localStorage 里的一次性关闭标记（首次引导、本地登录提示条）。
 * 返回 [已关闭, 关闭函数]；存储不可用时退化为仅本次会话关闭。
 */
export function useDismissibleFlag(key: string): [boolean, () => void] {
  const [dismissed, setDismissed] = useState<boolean>(() =>
    typeof window === 'undefined' ? false : readDismissFlag(window.localStorage, key),
  )
  const dismiss = useCallback(() => {
    setDismissed(true)
    if (typeof window !== 'undefined') writeDismissFlag(window.localStorage, key)
  }, [key])
  return [dismissed, dismiss]
}
