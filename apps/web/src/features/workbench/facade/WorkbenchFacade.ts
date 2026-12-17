import type {
  AppNotifySnapshot,
  WorkbenchFacadeEvent,
  WorkbenchFacadeListener,
  WorkbenchViewState,
} from './types'

const defaultView: WorkbenchViewState = {
  activeKey: 'sessions',
}

const defaultAppNotify: AppNotifySnapshot = {
  items: [],
  revision: 0,
}

/** 工作台主导航 + 通知栈事件总线。 */
class WorkbenchFacade {
  private listeners = new Set<WorkbenchFacadeListener>()
  view: WorkbenchViewState = { ...defaultView }
  appNotify: AppNotifySnapshot = {
    ...defaultAppNotify,
    items: [],
  }

  subscribe(listener: WorkbenchFacadeListener): () => void {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  emit(event: WorkbenchFacadeEvent): void {
    switch (event.kind) {
      case 'view':
        this.view = event.state
        break
      case 'appNotify':
        this.appNotify = {
          items: Array.isArray(event.state?.items)
            ? event.state.items.map((row) => {
                const lvlRaw = String(row.level || 'info').toLowerCase()
                const level =
                  lvlRaw === 'error' ||
                  lvlRaw === 'warn' ||
                  lvlRaw === 'success' ||
                  lvlRaw === 'info'
                    ? lvlRaw
                    : 'info'
                return {
                  id: String(row.id || ''),
                  message: String(row.message || ''),
                  level,
                }
              })
            : [],
          revision: Number(event.state?.revision) || 0,
        }
        break
    }
    for (const listener of this.listeners) {
      try {
        listener(event)
      } catch (err) {
        console.error('[workbenchFacade] listener error', err)
      }
    }
  }
}

export const workbenchFacade = new WorkbenchFacade()
