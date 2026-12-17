import { ListItem } from '@/shared/ui'
import type { HostSlashItem } from '../hostSlashMenu'

type HostSlashMenuProps = {
  open: boolean
  items: HostSlashItem[]
  highlight: number
  onSelect: (item: HostSlashItem) => void
}

/** autoai 宿主 Composer `/` 命令浮层：复用 ListItem 行样式。 */
export function HostSlashMenu({ open, items, highlight, onSelect }: HostSlashMenuProps) {
  if (!open || !items.length) return null
  return (
    <div className="host-slash-menu is-open" role="listbox" aria-label="斜杠命令">
      <div className="host-slash-section-title">Commands</div>
      <div className="host-slash-list">
        {items.map((item, index) => {
          const active = index === highlight
          return (
            <ListItem
              key={item.id}
              density="compact"
              active={active}
              role="option"
              aria-selected={active}
              className="host-slash-item"
              title={'/' + item.label}
              meta={item.description || undefined}
              onMouseDown={(event) => {
                event.preventDefault()
                onSelect(item)
              }}
            />
          )
        })}
      </div>
    </div>
  )
}
