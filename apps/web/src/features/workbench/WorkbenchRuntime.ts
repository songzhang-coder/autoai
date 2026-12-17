import { getCurrentAuthUserId } from '@/shared/authRuntime'
/**
 * 工作台身份内存态：焦点 session。
 * - sessionId：当前焦点会话
 * 禁止再通过隐藏 input 或 getElementById 读写这些字段。
 */
type WorkbenchIdentity = {
  sessionId: string
}

const identity: WorkbenchIdentity = {
  sessionId: '',
}

/** 读取当前登录用户主键；repo 等磁盘工作区请求统一用此用户。 */
export function getCurrentWorkspaceUserId(): string {
  return getCurrentAuthUserId()
}

/** 读取当前会话主键，空串表示尚未创建会话。 */
export function getCurrentSessionId(): string {
  return identity.sessionId.trim()
}

/** 写入当前会话主键；WS、回放与任务请求统一读取该值。 */
export function setCurrentSessionId(sessionId: string): void {
  identity.sessionId = sessionId.trim()
}
