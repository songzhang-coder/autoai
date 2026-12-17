import { useEffect, useState } from 'react'
import { Button } from './Button'
import { Modal } from './Modal'
import {
  setChoiceListener,
  type ChoiceOption,
  type ChoiceRequestOptions,
} from './choiceBus'

type ActiveChoice = ChoiceRequestOptions & {
  resolve: (value: string | null) => void
}

/**
 * 挂在应用根：承接 requestChoice，渲染单选 Modal。
 */
export function ChoiceHost() {
  const [active, setActive] = useState<ActiveChoice | null>(null)
  const [value, setValue] = useState('')

  useEffect(() => {
    setChoiceListener((request) => {
      setActive(request)
      if (request) {
        const def =
          request.defaultValue ||
          request.options.find((o) => o.value)?.value ||
          ''
        setValue(def)
      } else {
        setValue('')
      }
    })
    return () => setChoiceListener(null)
  }, [])

  function finish(next: string | null) {
    active?.resolve(next)
  }

  if (!active) return null

  const options: ChoiceOption[] = active.options || []

  return (
    <Modal
      open
      size="md"
      title={active.title}
      onClose={() => finish(null)}
      closeOnBackdrop
      closeOnEscape
      className="settings-item-modal"
      dialogClassName="settings-item-modal-card"
      bodyClassName="settings-item-modal-body"
      footer={
        <>
          <Button variant="ghost" onClick={() => finish(null)}>
            {active.cancelLabel || '取消'}
          </Button>
          <Button
            variant="primary"
            disabled={!value}
            onClick={() => finish(value || null)}
          >
            {active.confirmLabel || '确定'}
          </Button>
        </>
      }
    >
      {active.message ? (
        <p className="ds-choice-message">{active.message}</p>
      ) : null}
      <div className="ds-choice-list" role="radiogroup" aria-label={active.title}>
        {options.map((opt) => {
          const selected = value === opt.value
          return (
            <button
              key={opt.value}
              type="button"
              role="radio"
              aria-checked={selected}
              className={
                'ds-choice-option' + (selected ? ' is-selected' : '')
              }
              onClick={() => setValue(opt.value)}
            >
              <span className="ds-choice-option-radio" aria-hidden />
              <span className="ds-choice-option-main">
                <span className="ds-choice-option-label">{opt.label}</span>
                {opt.description ? (
                  <span className="ds-choice-option-desc">{opt.description}</span>
                ) : null}
              </span>
            </button>
          )
        })}
      </div>
    </Modal>
  )
}
