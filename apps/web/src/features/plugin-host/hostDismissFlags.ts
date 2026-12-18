/** 首次使用引导 / 本地登录提示条等「一次性关闭」标记的本地存储读写。 */

export type DismissFlagStorage = {
  getItem(key: string): string | null
  setItem(key: string, value: string): void
}

/** 标记值为 `'1'` 时视为已关闭；存储在不可用或抛错时视为未关闭。 */
export function readDismissFlag(
  storage: DismissFlagStorage | null | undefined,
  key: string,
): boolean {
  if (!storage) return false
  try {
    return storage.getItem(key) === '1'
  } catch {
    return false
  }
}

/** 写入已关闭标记；存储不可用时静默忽略（只关闭本次）。 */
export function writeDismissFlag(
  storage: DismissFlagStorage | null | undefined,
  key: string,
): void {
  if (!storage) return
  try {
    storage.setItem(key, '1')
  } catch {
    /* 本地存储不可用时只关闭本次 */
  }
}
