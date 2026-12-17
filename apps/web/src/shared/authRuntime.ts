import type { AuthUser } from './types'

let currentUser: AuthUser | null = null
const listeners = new Set<() => void>()

function emit(): void {
  for (const listener of listeners) listener()
}

/** 写入当前已认证用户，工作区所有用户分区请求统一读取该身份。 */
export function setCurrentAuthUser(user: AuthUser): void {
  currentUser = user
  emit()
}

/** 清掉当前身份，随后由登录守卫进入登录页。 */
export function clearCurrentAuthUser(): void {
  currentUser = null
  emit()
}

/** 订阅身份变化，供 Host 与工作台共用同一份登录态。 */
export function subscribeCurrentAuthUser(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** 已登录则返回用户，否则返回 null。 */
export function getCurrentAuthUserOrNull(): AuthUser | null {
  return currentUser
}

/** 读取当前已认证用户；登录守卫完成后再读。 */
export function getCurrentAuthUser(): AuthUser {
  if (!currentUser) throw new Error('当前登录用户尚未初始化')
  return currentUser
}

/** 读取后端工作区分区使用的稳定用户主键。 */
export function getCurrentAuthUserId(): string {
  const user = getCurrentAuthUser()
  const id = String(user.id || user.user || user.name || '').trim()
  if (!id) throw new Error('当前登录账号为空，无法解析用户工作区')
  return id
}
