import { useEffect, useState } from 'react'
import { isNativeHost, postNative } from '@/features/plugin-host/native'
import './desktop-window-controls.css'

type WindowChromeState = {
  maximized: boolean
}

declare global {
  interface Window {
    autoaiWindowChrome?: (state: WindowChromeState) => void
  }
}

/** 页面内可点击的控件：在这些元素上按下不触发拖窗。 */
const INTERACTIVE_SELECTOR =
  'button, input, textarea, a, select, [contenteditable], [role="button"], [role="tab"], [role="menuitem"], .ds-editor-tab'

let chromeState: WindowChromeState = { maximized: false }
const listeners = new Set<(state: WindowChromeState) => void>()

/** 平台 class 由桌面端原生桥在文档最早期写到 <html> 上。 */
function isMacPlatform(): boolean {
  return document.documentElement.classList.contains('platform-macos')
}

/**
 * 是否由页面绘制最小化/最大化/关闭按钮。
 * 桌面客户端隐藏了原生标题栏：macOS 保留原生红绿灯，Windows/Linux 由页面绘制。
 */
function hasDesktopWindowControls(): boolean {
  return isNativeHost() && !isMacPlatform()
}

/**
 * 接管窗口头部区域的拖拽：原生标题栏隐藏后，页面顶部各栏头部连成一排充当标题栏。
 * isDragArea 判定按下位置是否属于头部区域；落在可点击控件上时照常交给控件。
 * 在头部空白处按住拖动移动窗口，双击切换最大化。
 * 同时登记原生侧推送窗口最大化状态的回调，并通知原生侧推一次当前状态。
 */
export function installDesktopWindowChrome(isDragArea: (el: HTMLElement, e: MouseEvent) => boolean): void {
  if (!isNativeHost()) return
  window.autoaiWindowChrome = (next) => {
    chromeState = next
    listeners.forEach((listener) => listener(next))
  }
  document.addEventListener('mousedown', (e) => {
    if (e.button !== 0) return
    const el = e.target as HTMLElement | null
    if (!el || el.closest(INTERACTIVE_SELECTOR) || !isDragArea(el, e)) return
    if (e.detail === 2) {
      postNative({ type: 'windowToggleMaximize' })
      return
    }
    postNative({ type: 'windowDrag' })
  })
  postNative({ type: 'windowChromeReady' })
}

/**
 * Windows/Linux 的窗口按钮组：放在最右侧那一栏头部的末尾，高度撑满头部。
 * 最大化按钮按窗口当前状态切换「最大化 / 向下还原」图标；关闭按钮退出进程。
 */
export function DesktopWindowControls() {
  const [state, setState] = useState(chromeState)

  useEffect(() => {
    listeners.add(setState)
    return () => {
      listeners.delete(setState)
    }
  }, [])

  if (!hasDesktopWindowControls()) return null
  const maximizeLabel = state.maximized ? '向下还原' : '最大化'
  return (
    <div className="desktop-window-controls">
      <button
        type="button"
        className="desktop-window-btn"
        aria-label="最小化"
        title="最小化"
        onClick={() => postNative({ type: 'windowMinimize' })}
      >
        <i className="codicon codicon-chrome-minimize" />
      </button>
      <button
        type="button"
        className="desktop-window-btn"
        aria-label={maximizeLabel}
        title={maximizeLabel}
        onClick={() => postNative({ type: 'windowToggleMaximize' })}
      >
        <i
          className={
            'codicon ' + (state.maximized ? 'codicon-chrome-restore' : 'codicon-chrome-maximize')
          }
        />
      </button>
      <button
        type="button"
        className="desktop-window-btn is-close"
        aria-label="关闭"
        title="关闭"
        onClick={() => postNative({ type: 'windowClose' })}
      >
        <i className="codicon codicon-chrome-close" />
      </button>
    </div>
  )
}
