/** 与后端 REST 信封及鉴权相关的公共类型。 */

/** 当前登录用户（/api/auth/me 返回的 user） */
export type AuthUser = {
  id?: string
  user?: string
  name?: string
  email?: string
  provider?: string
  avatarUrl?: string
  [key: string]: unknown
}
