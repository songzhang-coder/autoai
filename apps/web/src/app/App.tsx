import { useEffect } from 'react'
import { RouterProvider } from 'react-router-dom'
import { AlertHost, ChoiceHost, DirPickerHost, ToastProvider } from '@/shared/ui'
import { router } from './routes'

/** 应用根：挂载路由、Toast、确认与提示弹窗。 */
export function App() {
  useEffect(() => {
    document.documentElement.classList.add('autoai-host')
    document.body.classList.add('autoai-host')
    return () => {
      document.documentElement.classList.remove('autoai-host')
      document.body.classList.remove('autoai-host')
    }
  }, [])
  return (
    <ToastProvider>
      <ChoiceHost />
      <DirPickerHost />
      <AlertHost />
      <RouterProvider router={router} />
    </ToastProvider>
  )
}
