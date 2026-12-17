import { notify, type NotifyLevel } from '@/shared/ui'
import { workbenchFacade } from './facade/WorkbenchFacade'
import type { AppNotifyItem, AppNotifyLevel } from './facade/types'

type AppNotifyActions = {
  push: (message: string, level?: AppNotifyLevel) => void
  success: (message: string) => void
  error: (message: string) => void
  warn: (message: string) => void
  info: (message: string) => void
}

/**
 * 应用通知控制器：业务调用入口，实际入队走 shared/ui notify 总线，
 * 并同步发布 facade 快照供遗留订阅方读取。
 */
class AppNotifyController implements AppNotifyActions {
  private items: AppNotifyItem[] = []
  private revision = 0

  constructor() {
    notify.subscribe((list) => {
      this.items = list.map((item) => ({
        id: item.id,
        message: item.message,
        level: item.level as AppNotifyLevel,
      }))
      this.revision += 1
      workbenchFacade.emit({
        kind: 'appNotify',
        state: {
          items: this.items.map((item) => ({ ...item })),
          revision: this.revision,
        },
      })
    })
  }

  /** 将业务通知转发到全站 notify 总线。 */
  push(message: string, level: AppNotifyLevel = 'info'): void {
    notify.push(message, level as NotifyLevel)
  }

  success(message: string): void {
    notify.success(message)
  }

  error(message: string): void {
    notify.error(message)
  }

  warn(message: string): void {
    notify.warn(message)
  }

  info(message: string): void {
    notify.info(message)
  }
}

export const appNotifyController = new AppNotifyController()
