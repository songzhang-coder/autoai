/** 工作台视图 facade：设置 / 会话列表切换。 */

export type WorkbenchViewKey =
  | 'sessions'
  | 'repo'
  | 'database'

export type WorkbenchViewState = {
  activeKey: WorkbenchViewKey
}

/** 右上角通知栈单项。 */
export type AppNotifyLevel = 'info' | 'warn' | 'error' | 'success'

export type AppNotifyItem = {
  id: string
  message: string
  level: AppNotifyLevel
}

export type AppNotifySnapshot = {
  items: AppNotifyItem[]
  revision: number
}

export type WorkbenchFacadeEvent =
  | { kind: 'view'; state: WorkbenchViewState }
  | { kind: 'appNotify'; state: AppNotifySnapshot }

export type WorkbenchFacadeListener = (event: WorkbenchFacadeEvent) => void
