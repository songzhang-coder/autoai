import { useEffect, useState, useSyncExternalStore, type ReactNode } from 'react'
import type { PluginRow } from './api'
import { apiDataUrl, host, onContext } from './plugin-sdk'
import { ACTION_LABEL, actionsOf, badgeOf, versionLabel, type ListTab, type PluginAction } from './pluginRules'

const subscribeSelfPlugin = (listener: () => void) => onContext(() => listener())
const selfPluginName = () => host().context()?.plugin || ''

/** 插件图标：有 iconUrl 时经宿主代取为 data URL，取不到或没有时显示首字母。 */
function PluginIcon({ row }: { row: PluginRow }) {
  const [src, setSrc] = useState('')
  const initial = (row.displayName || row.name).trim().charAt(0).toUpperCase() || '?'
  useEffect(() => {
    setSrc('')
    if (!row.iconUrl) return
    let cancelled = false
    apiDataUrl(row.iconUrl)
      .then((url) => {
        if (!cancelled) setSrc(url)
      })
      .catch(() => undefined)
    return () => {
      cancelled = true
    }
  }, [row.iconUrl])
  if (src) {
    return (
      <div className="pc-icon has-image" aria-hidden>
        <img src={src} alt="" onError={() => setSrc('')} />
      </div>
    )
  }
  return (
    <div className="pc-icon" aria-hidden>
      {initial}
    </div>
  )
}

type PluginCardProps = {
  row: PluginRow
  tab: ListTab
  busy: boolean
  /** 「我的插件」中已安装且有设置项时显示「设置」入口。 */
  configurable: boolean
  onAction: (action: PluginAction) => void
  /** 打开该插件在「插件设置」页签中的配置。 */
  onOpen: () => void
  /** 追加在安装类操作之后的按钮（本地栏的编辑与提交、商店栏的下架）。 */
  children?: ReactNode
  /** 卡片正文底部的补充信息（本地栏的终端事件最近调用）。 */
  footer?: ReactNode
}

/** 列表中的一张插件卡：图标、名称徽标、版本、说明与操作按钮；可配置插件点击卡片跳到其设置。 */
export function PluginCard({ row, tab, busy, configurable, onAction, onOpen, children, footer }: PluginCardProps) {
  const badge = badgeOf(row, tab)
  const version = versionLabel(row, tab)
  const openable = configurable
  const selfPlugin = useSyncExternalStore(subscribeSelfPlugin, selfPluginName)
  return (
    <article
      className={'pc-card' + (openable ? ' is-openable' : '')}
      onClick={openable ? onOpen : undefined}
    >
      <PluginIcon row={row} />
      <div className="pc-card-body">
        <div className="pc-card-head">
          <h3 className="pc-card-title">{row.displayName || row.name}</h3>
          {badge ? (
            <span className={'pc-badge' + (tab === 'store' ? '' : row.unavailable ? ' is-error' : ' is-draft')} title={row.unavailable || undefined}>
              {badge}
            </span>
          ) : null}
        </div>
        {version ? <p className="pc-card-meta">v{version}</p> : null}
        <p className="pc-card-desc">{row.description || 'autobot 插件'}</p>
        {tab === 'installed' && row.unavailable ? (
          <p className="pc-card-error" title={row.unavailable}>{row.unavailable}</p>
        ) : null}
        {footer}
      </div>
      <div className="pc-card-actions" onClick={(e) => e.stopPropagation()}>
        {configurable ? (
          <button type="button" className="pc-btn is-sm is-ghost" onClick={onOpen}>
            设置
          </button>
        ) : null}
        {actionsOf(row, tab, selfPlugin).map((action) => (
          <button
            key={action}
            type="button"
            className={
              'pc-btn is-sm' +
              (action === 'install' || action === 'update'
                ? ' is-primary'
                : action === 'remove'
                  ? ' is-danger-ghost'
                  : '')
            }
            disabled={busy}
            onClick={() => onAction(action)}
          >
            {ACTION_LABEL[action]}
          </button>
        ))}
        {children}
      </div>
    </article>
  )
}
