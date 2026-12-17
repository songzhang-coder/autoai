import { useEffect } from 'react'
import { AutoAIHostApp } from '@/features/plugin-host/AutoAIHostApp'
import { installWebHostRuntime } from '@/features/plugin-host/webHostRuntime'

/** 工作页：与 autoai 客户端共用 AutoAIHostApp。 */
export function WorkPage() {
  useEffect(() => {
    installWebHostRuntime()
  }, [])
  return <AutoAIHostApp />
}
