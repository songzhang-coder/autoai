import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type RefObject,
} from 'react'
import {
  buildHostSlashItems,
  getHostSlashContext,
  replaceTextareaSlashToken,
  type HostSlashItem,
} from './hostSlashMenu'

type UseHostSlashMenuOptions = {
  draft: string
  inputRef: RefObject<HTMLTextAreaElement | null>
  onDraftChange: (text: string) => void
}

export function useHostSlashMenu({
  draft,
  inputRef,
  onDraftChange,
}: UseHostSlashMenuOptions) {
  const [open, setOpen] = useState(false)
  const [highlight, setHighlight] = useState(-1)
  const [items, setItems] = useState<HostSlashItem[]>([])
  const suppressBlurClose = useRef(false)

  const close = useCallback(() => {
    setOpen(false)
    setHighlight(-1)
    setItems([])
  }, [])

  const applyItem = useCallback(
    (item: HostSlashItem) => {
      const el = inputRef.current
      if (!el) return
      const cursor = el.selectionStart ?? draft.length
      const next = replaceTextareaSlashToken(draft, cursor, item.insertText)
      onDraftChange(next.text)
      close()
      requestAnimationFrame(() => {
        el.focus()
        el.setSelectionRange(next.cursor, next.cursor)
      })
    },
    [close, draft, inputRef, onDraftChange],
  )

  const refresh = useCallback(async () => {
    const el = inputRef.current
    if (!el) {
      close()
      return
    }
    const cursor = el.selectionStart ?? draft.length
    const ctx = getHostSlashContext(draft, cursor)
    if (!ctx) {
      close()
      return
    }
    const built = await buildHostSlashItems(ctx.query)
    setItems(built)
    setOpen(built.length > 0)
    setHighlight((prev) => {
      if (!built.length) return -1
      if (prev < 0 || prev >= built.length) return 0
      return prev
    })
  }, [close, draft, inputRef])

  useEffect(() => {
    void refresh()
  }, [draft, refresh])

  const onKeyDown = useCallback(
    (event: KeyboardEvent<HTMLTextAreaElement>): boolean => {
      if (!open || !items.length) return false
      if (event.key === 'ArrowDown') {
        event.preventDefault()
        setHighlight((prev) => {
          if (!items.length) return -1
          if (prev < 0) return 0
          return (prev + 1) % items.length
        })
        return true
      }
      if (event.key === 'ArrowUp') {
        event.preventDefault()
        setHighlight((prev) => {
          if (!items.length) return -1
          if (prev < 0) return items.length - 1
          return (prev - 1 + items.length) % items.length
        })
        return true
      }
      if (event.key === 'Escape') {
        event.preventDefault()
        close()
        return true
      }
      if (event.key === 'Tab' || (event.key === 'Enter' && !event.shiftKey)) {
        event.preventDefault()
        const index = highlight >= 0 ? highlight : 0
        const item = items[index]
        if (item) applyItem(item)
        return true
      }
      return false
    },
    [applyItem, close, highlight, items, open],
  )

  const onBlur = useCallback(() => {
    if (suppressBlurClose.current) return
    close()
  }, [close])

  const selectItem = useCallback(
    (item: HostSlashItem) => {
      suppressBlurClose.current = true
      applyItem(item)
      window.setTimeout(() => {
        suppressBlurClose.current = false
      }, 0)
    },
    [applyItem],
  )

  useEffect(() => {
    if (!open) return
    const onDocumentClick = (event: MouseEvent) => {
      const el = inputRef.current
      const target = event.target as Node | null
      if (!target) return
      if (el && (el === target || el.contains(target))) return
      const menu = document.querySelector('.host-slash-menu')
      if (menu && menu.contains(target)) return
      close()
    }
    document.addEventListener('mousedown', onDocumentClick, true)
    return () => document.removeEventListener('mousedown', onDocumentClick, true)
  }, [close, inputRef, open])

  return {
    open,
    items,
    highlight,
    onKeyDown,
    onBlur,
    selectItem,
    close,
  }
}
