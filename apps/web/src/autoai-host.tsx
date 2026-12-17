import { createRoot } from 'react-dom/client'
import {
  AlertHost,
  ChoiceHost,
  DirPickerHost,
  ToastProvider,
} from '@/shared/ui'
import { installFetchCredentials } from '@/shared/api'
import '@/features/plugin-host/webHostRuntime'
import { AutoAIHostApp } from '@/features/plugin-host/AutoAIHostApp'
import { installDesktopWindowChrome } from '@/features/desktop-chrome/DesktopWindowControls'
import '@vscode/codicons/dist/codicon.css'
import './hostAppStyles'

installFetchCredentials()
// 三栏头部（左栏头、聊天列头、插件页签头）与登录页头部连成一排充当窗口标题栏。
installDesktopWindowChrome((el) => !!el.closest('[data-window-drag]'))

const root = document.getElementById('root')
if (!root) {
  throw new Error('缺少 #root 挂载点')
}

createRoot(root).render(
  <ToastProvider>
    <AutoAIHostApp />
    <AlertHost />
    <ChoiceHost />
    <DirPickerHost />
  </ToastProvider>,
)
