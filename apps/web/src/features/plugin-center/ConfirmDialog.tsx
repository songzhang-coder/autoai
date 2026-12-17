import { createContext, useCallback, useContext, useRef, useState, type ReactNode } from 'react'
import { Modal } from './Modal'

export type ConfirmOptions = {
  title: string
  message: string
  confirmLabel: string
  danger?: boolean
}

type ConfirmFn = (options: ConfirmOptions) => Promise<boolean>

const ConfirmContext = createContext<ConfirmFn>(() => Promise.resolve(false))

/** 取得页签内确认弹窗；返回 Promise，用户点确认为 true、取消为 false。 */
export function useConfirm(): ConfirmFn {
  return useContext(ConfirmContext)
}

/** 页签内确认弹窗提供者：同一时间只显示一个确认框。 */
export function ConfirmProvider({ children }: { children: ReactNode }) {
  const [options, setOptions] = useState<ConfirmOptions | null>(null)
  const resolver = useRef<((ok: boolean) => void) | null>(null)

  const confirm = useCallback<ConfirmFn>((next) => {
    resolver.current?.(false)
    setOptions(next)
    return new Promise<boolean>((resolve) => {
      resolver.current = resolve
    })
  }, [])

  /** 关闭弹窗并把结果交给等待方。 */
  const settle = useCallback((ok: boolean) => {
    resolver.current?.(ok)
    resolver.current = null
    setOptions(null)
  }, [])
  const cancel = useCallback(() => settle(false), [settle])

  return (
    <ConfirmContext.Provider value={confirm}>
      {children}
      {options ? (
        <Modal
          size="sm"
          title={options.title}
          onClose={cancel}
          footer={
            <>
              <button type="button" className="pc-btn is-ghost" onClick={cancel}>
                取消
              </button>
              <button
                type="button"
                className={'pc-btn ' + (options.danger ? 'is-danger' : 'is-primary')}
                onClick={() => settle(true)}
              >
                {options.confirmLabel}
              </button>
            </>
          }
        >
          <p className="pc-modal-message">{options.message}</p>
        </Modal>
      ) : null}
    </ConfirmContext.Provider>
  )
}
