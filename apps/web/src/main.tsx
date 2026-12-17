import { createRoot } from 'react-dom/client'
import '@vscode/codicons/dist/codicon.css'
import { App } from './app/App'
import { installFetchCredentials } from './shared/api'
import './hostAppStyles'
import './styles/shell-host.css'

/** SPA 启动：与 autoai 宿主共用 hostAppStyles，另叠共享组件样式。 */
installFetchCredentials()

const root = document.getElementById('root')
if (!root) {
  throw new Error('缺少 #root 挂载点')
}

createRoot(root).render(<App />)
