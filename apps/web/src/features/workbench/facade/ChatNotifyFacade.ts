import { appNotifyController } from '../AppNotifyController'
import type { AppNotifyLevel } from './types'

type ChatNotifyFacade = {
  push: (message: string, level?: AppNotifyLevel) => void
  success: (message: string) => void
  error: (message: string) => void
  warn: (message: string) => void
  info: (message: string) => void
}

/** Chat 业务通知窄接口，隐藏工作台通知控制器实现。 */
export const chatNotifyFacade: ChatNotifyFacade = {
  push: (message, level) => appNotifyController.push(message, level),
  success: (message) => appNotifyController.success(message),
  error: (message) => appNotifyController.error(message),
  warn: (message) => appNotifyController.warn(message),
  info: (message) => appNotifyController.info(message),
}
