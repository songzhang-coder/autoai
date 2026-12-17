/**
 * 下次醒来入口（composer meta 闹钟图标）+ 输入框上方展开面板（与 Context 同槽交互）。
 * 展开后按块列出助手 / 各插件登记的唤醒词，以及站立 cron。
 */

import { Codicon, DS_ICON_SM, IconButton } from '@/shared/ui'
import {
  formatBotWakeParts,
  type BotWakeBlock,
  type BotWakeCronEntry,
  type BotWakeParts,
  type BotListItem,
} from '../botListApi'

const BLOCK_COLORS = [
  'rgb(59,130,246)',
  'rgb(16,185,129)',
  'rgb(245,158,11)',
  'rgb(168,85,247)',
  'rgb(244,63,94)',
  'rgb(20,184,166)',
  'rgb(99,102,241)',
]

function colorForKey(key: string): string {
  let h = 0
  for (let i = 0; i < key.length; i++) h = (h * 31 + key.charCodeAt(i)) >>> 0
  return BLOCK_COLORS[h % BLOCK_COLORS.length]
}

type HostWakeRingButtonProps = {
  bot: BotListItem | null
  active?: boolean
  onClick: () => void
}

/** composer meta：助手会话常显闹钟图标；无登记时浅色（与 Context 圆环区分）。 */
export function HostWakeRingButton({ bot, active = false, onClick }: HostWakeRingButtonProps) {
  const parts = formatBotWakeParts(bot)
  const empty = !parts
  const label = parts?.when
    ? `下次醒来 ${parts.when}`
    : parts?.cron?.length
      ? `周期唤醒 ${parts.cron.length} 条`
      : empty
        ? '下次醒来（未登记）'
        : '下次醒来'
  return (
    <button
      type="button"
      className={
        'host-operated-files-btn host-wake-btn' +
        (active ? ' is-active' : '') +
        (empty ? ' is-empty' : '')
      }
      aria-label={label}
      aria-pressed={active}
      title={label}
      onClick={onClick}
    >
      <Codicon name="clock" size={DS_ICON_SM} />
    </button>
  )
}

type HostWakePanelProps = {
  parts: BotWakeParts
  cancelling?: boolean
  deletingCronId?: string | null
  onCancel?: () => void
  onDeleteCron?: (id: string) => void
  onClose: () => void
}

/** 输入框上方：下次醒来分块列表 + cron。 */
export function HostWakePanel({
  parts,
  cancelling,
  deletingCronId,
  onCancel,
  onDeleteCron,
  onClose,
}: HostWakePanelProps) {
  const blocks = parts.blocks.length
    ? parts.blocks
    : parts.text
      ? [{ key: 'assistant', label: '助手', text: parts.text }]
      : []
  const cron = parts.cron || []
  const weights = blocks.map((b) => Math.max(1, b.text.length))
  const total = weights.reduce((a, b) => a + b, 0) || 1
  const hasOneShot = !!(parts.when || blocks.length || parts.text)

  return (
    <div className="host-form-slot-frame host-context-panel host-wake-panel" role="region" aria-label="下次醒来">
      <div className="host-context-panel-head">
        <span className="host-operated-files-panel-title">
          <Codicon name="clock" size={DS_ICON_SM} />
          <span className="host-context-panel-title-text">下次醒来</span>
        </span>
        <IconButton type="button" className="host-context-panel-close" label="关闭" hideTooltip onClick={onClose}>
          <Codicon name="close" size={DS_ICON_SM} />
        </IconButton>
      </div>
      <div className="host-context-usage-body">
        <div className="host-context-usage-stats">
          <span>{parts.when || (hasOneShot || cron.length ? '已登记' : '未登记')}</span>
        </div>

        {blocks.length ? (
          <div className="host-context-usage-bar" role="list" aria-label="唤醒词分块">
            {blocks.map((block, i) => {
              const width = Math.max(0.4, (weights[i] / total) * 100)
              return (
                <div
                  key={block.key}
                  role="listitem"
                  className="host-context-usage-seg"
                  style={{ flex: `0 0 ${width}%`, background: colorForKey(block.key) }}
                  title={`${block.label}: ${block.text}`}
                />
              )
            })}
          </div>
        ) : (
          <p className="host-context-usage-hint">
            {parts.when || parts.text
              ? '暂无唤醒词，到点按岗位职责续跑'
              : cron.length
                ? '一次唤醒未登记；下方周期到点会醒'
                : '本轮结束后会登记下次醒来'}
          </p>
        )}

        <ul className="host-context-usage-legend host-wake-legend">
          {blocks.map((block) => (
            <WakeBlockRow key={block.key} block={block} />
          ))}
        </ul>

        {cron.length ? (
          <div className="host-wake-cron" aria-label="周期唤醒">
            <div className="host-context-usage-stats">
              <span>周期</span>
            </div>
            <ul className="host-context-usage-legend host-wake-legend">
              {cron.map((entry) => (
                <WakeCronRow
                  key={entry.id}
                  entry={entry}
                  deleting={deletingCronId === entry.id}
                  onDelete={onDeleteCron ? () => onDeleteCron(entry.id) : undefined}
                />
              ))}
            </ul>
          </div>
        ) : null}

        {onCancel && hasOneShot ? (
          <div className="host-wake-panel-actions">
            <button type="button" className="host-bot-action" disabled={cancelling} onClick={onCancel}>
              删除下次
            </button>
          </div>
        ) : null}
      </div>
    </div>
  )
}

function WakeBlockRow({ block }: { block: BotWakeBlock }) {
  return (
    <li className="host-context-usage-legend-item host-wake-legend-item">
      <div className="host-context-usage-legend-row">
        <span className="host-context-usage-swatch" style={{ background: colorForKey(block.key) }} />
        <span className="host-context-usage-legend-name">{block.label}</span>
      </div>
      <p className="host-wake-block-text">{block.text}</p>
    </li>
  )
}

function WakeCronRow({
  entry,
  deleting,
  onDelete,
}: {
  entry: BotWakeCronEntry
  deleting?: boolean
  onDelete?: () => void
}) {
  const title = entry.text || entry.id
  return (
    <li className="host-context-usage-legend-item host-wake-legend-item">
      <div className="host-context-usage-legend-row">
        <span className="host-context-usage-swatch" style={{ background: colorForKey('cron:' + entry.id) }} />
        <span className="host-context-usage-legend-name">{title}</span>
        {onDelete ? (
          <button
            type="button"
            className="host-bot-action host-wake-cron-delete"
            disabled={deleting}
            onClick={onDelete}
          >
            删除
          </button>
        ) : null}
      </div>
      <p className="host-wake-block-text">
        {entry.expr}
        {entry.tz ? ` · ${entry.tz}` : ''}
      </p>
    </li>
  )
}
